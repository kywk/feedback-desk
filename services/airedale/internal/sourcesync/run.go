package sourcesync

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"airedale/internal/automation"
	"airedale/internal/platform"
	"airedale/internal/secrets"
	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

type worker struct {
	db      platform.Database
	scope   platform.Scope
	org, ws string
	vault   *secrets.Vault
	tokens  map[string]string
}

func lockWorkspace(ctx context.Context, tx pgx.Tx, org, ws string) error {
	var ok bool
	return tx.QueryRow(ctx, `SELECT true FROM workspaces w JOIN organizations o ON w.organization_id=o.id
 WHERE o.id=$1 AND w.id=$2 AND o.state='active' AND w.state='active' FOR SHARE OF o FOR NO KEY UPDATE OF w`, org, ws).Scan(&ok)
}

type target struct {
	ID, Connection string
	Receiver       bool
}

// Run processes one sweep. Each binding, and each received event, commits
// independently. A failure cannot advance another binding's watermark.
func Run(ctx context.Context, db platform.Database, s platform.Scope, v *secrets.Vault) error {
	w := worker{db: db, scope: s, org: s.OrganizationID.String(), ws: s.WorkspaceID.String(), vault: v}
	var targets []target
	err := platform.WithScope(ctx, db, s, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,connection_id,coalesce(config#>>'{native,ingress}'='receiver',false) AND enabled AND deleted_at IS NULL
 FROM source_bindings WHERE organization_id=$1 AND workspace_id=$2 AND kind IN ('jira','gitlab') ORDER BY id`, w.org, w.ws)
		if err != nil {
			return err
		}
		targets, err = pgx.CollectRows(rows, pgx.RowToStructByPos[target])
		return err
	})
	if err != nil {
		return err
	}

	if slices.ContainsFunc(targets, func(t target) bool { return t.Receiver }) {
		w.tokens = pullTokens(w.org, w.ws)
	}
	for _, t := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		scanErr := w.scan(ctx, t.ID)
		err = errors.Join(err, scanErr)
		if t.Receiver && scanErr == nil {
			err = errors.Join(err, w.pull(ctx, t))
		}
	}

	return errors.Join(err, automation.RunExternalPM(ctx, db, s, w.readPM))
}

func (w worker) authorized(ctx context.Context, tx pgx.Tx, b source.Binding, use func(tracker.Config) error) error {
	var cause error
	err := w.vault.WithVersion(ctx, tx, w.org, b.Grant.SecretRef, b.Grant.SecretVersion, func(raw []byte) error {
		var cfg tracker.Config
		cfg, cause = tracker.NewConfig(w.org, b.Kind, b.Grant.Endpoint, b.ProjectRef, b.Config, raw)
		if cause == nil {
			cause = use(cfg)
		}
		return cause
	})
	if cause != nil {
		return cause
	}
	return err
}

func (w worker) fence(ctx context.Context, tx pgx.Tx, binding, external string) error {
	rows, err := tx.Query(ctx, `SELECT t.id FROM tickets t JOIN source_refs r ON r.id=t.source_ref_id
 WHERE r.binding_id=$1 AND ($2='' OR r.external_id=$2) ORDER BY t.id FOR UPDATE OF t`, binding, external)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, tid := range ids {
		if err := Block(ctx, tx, w.org, w.ws, tid); err != nil {
			return err
		}
	}
	return nil
}

func (w worker) scan(parent context.Context, binding string) error {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	var versionChanged bool
	err := platform.WithScope(ctx, w.db, w.scope, func(tx pgx.Tx) error {
		if err := lockWorkspace(ctx, tx, w.org, w.ws); err != nil {
			return err
		}
		b, err := source.Resolve(ctx, tx, w.org, w.ws, binding)
		if err != nil {
			return err
		}
		var cfg settings
		if err = json.Unmarshal(b.Config, &cfg); err != nil {
			return err
		}
		var start, now time.Time
		var watermark, last *time.Time
		var changed bool
		err = tx.QueryRow(ctx, `SELECT b.created_at,clock_timestamp(),s.watermark,s.last_poll,
 (s.binding_version,s.connection_version,s.grant_version) IS DISTINCT FROM ($2::bigint,$3::bigint,$4::bigint)
 FROM source_bindings b LEFT JOIN source_sync s ON s.binding_id=b.id WHERE b.id=$1`,
			b.ID, b.Version, b.Grant.Version, b.Grant.GrantVersion).Scan(&start, &now, &watermark, &last, &changed)
		if err != nil {
			return err
		}
		if changed && last != nil {
			versionChanged = true
			if err = w.fence(ctx, tx, b.ID, ""); err != nil {
				return err
			}
		}
		if cfg.IntervalSeconds <= 0 {
			cfg.IntervalSeconds = 60
		}
		due := changed || last == nil || now.Sub(*last)/time.Second >= time.Duration(cfg.IntervalSeconds)
		_, err = tx.Exec(ctx, `UPDATE source_imports SET state='failed' WHERE binding_id=$1 AND state='pending' AND
 (binding_version<>$2 OR NOT $3::boolean)`, b.ID, b.Version, cfg.Mode != "webhook" && slices.Contains(b.Grant.Actions, "sync"))
		if err != nil {
			return err
		}
		var job string
		var from, until time.Time
		err = tx.QueryRow(ctx, `SELECT id,from_at,until_at FROM source_imports WHERE binding_id=$1 AND state='pending'
 ORDER BY created_at,id LIMIT 1 FOR UPDATE`, b.ID).Scan(&job, &from, &until)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !due && job == "" {
			return nil
		}
		return w.authorized(ctx, tx, b, func(c tracker.Config) error {
			if job != "" {
				if err := w.batch(ctx, tx, b, c, from, until, true); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, "UPDATE source_imports SET state='completed' WHERE id=$1", job); err != nil {
					return err
				}
			}
			if !due {
				return nil
			}
			if cfg.Mode != "webhook" {
				if err := w.batch(ctx, tx, b, c, boundary(start, watermark, changed), now, false); err != nil {
					return err
				}
				watermark = &now
			} else if err := tracker.Check(ctx, c, ""); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO source_sync(organization_id,workspace_id,binding_id,watermark,last_poll,health,binding_version,connection_version,grant_version)
 VALUES($1,$2,$3,$4,$5,'ready',$6,$7,$8) ON CONFLICT (organization_id,workspace_id,binding_id) DO UPDATE SET
 watermark=excluded.watermark,last_poll=excluded.last_poll,health='ready',binding_version=excluded.binding_version,
 connection_version=excluded.connection_version,grant_version=excluded.grant_version`, w.org, w.ws, b.ID, watermark, now, b.Version, b.Grant.Version, b.Grant.GrantVersion)
			return err
		})
	})
	if err == nil {
		return nil
	}
	denied := errors.Is(err, tracker.ErrDenied) || errors.Is(err, pgx.ErrNoRows)
	recovery := platform.WithScope(parent, w.db, w.scope, func(tx pgx.Tx) error {
		if e := lockWorkspace(parent, tx, w.org, w.ws); e != nil {
			return e
		}
		if denied || versionChanged {
			if e := w.fence(parent, tx, binding, ""); e != nil {
				return e
			}
		}
		_, e := tx.Exec(parent, `INSERT INTO source_sync(organization_id,workspace_id,binding_id,health,binding_version,connection_version,grant_version)
 SELECT b.organization_id,b.workspace_id,b.id,
 CASE WHEN NOT b.enabled OR b.deleted_at IS NOT NULL THEN 'disabled' WHEN $2 THEN 'unavailable' ELSE 'degraded' END,
 b.row_version,c.row_version,g.row_version FROM source_bindings b
 JOIN connection_grants g ON g.id=b.grant_id JOIN connections c ON c.id=g.connection_id
 WHERE b.id=$1 ON CONFLICT (organization_id,workspace_id,binding_id) DO UPDATE SET health=excluded.health`, binding, denied)
		return e
	})
	return errors.Join(err, recovery)
}

func boundary(start time.Time, watermark *time.Time, changed bool) time.Time {
	if watermark != nil && !changed && watermark.Add(-5*time.Minute).After(start) {
		return watermark.Add(-5 * time.Minute)
	}
	return start
}

func (w worker) batch(ctx context.Context, tx pgx.Tx, b source.Binding, c tracker.Config, from, until time.Time, history bool) error {
	issues, err := tracker.Poll(ctx, c, from)
	if err != nil {
		return err
	}
	seen := make([]string, 0, len(issues))
	for _, i := range issues {
		if i.UpdatedAt.Before(from) || i.UpdatedAt.After(until) {
			continue
		}
		seen = append(seen, i.ID)
		match, err := tracker.Matches(ctx, c, i, b.Config)
		if err != nil {
			return err
		}
		if !match {
			if err = w.fence(ctx, tx, b.ID, i.ID); err != nil {
				return err
			}
			continue
		}
		if _, err = apply(ctx, tx, w.org, w.ws, b, i, history); err != nil {
			return err
		}
	}
	if history {
		return nil
	}
	return w.recheck(ctx, tx, b, c, seen)
}

// A moved, confidential or revoked issue can disappear from search. Rotate
// through known IDs not returned by this poll without trusting their absence.
func (w worker) recheck(ctx context.Context, tx pgx.Tx, b source.Binding, c tracker.Config, seen []string) error {
	rows, err := tx.Query(ctx, `SELECT external_id FROM source_refs WHERE binding_id=$1 AND NOT external_deleted
 AND NOT (external_id=ANY($2::text[])) ORDER BY external_snapshot->>'Checked' NULLS FIRST,id LIMIT 16`, b.ID, seen)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, external := range ids {
		i, err := tracker.Read(ctx, c, external)
		var match bool
		if err == nil {
			match, err = tracker.Matches(ctx, c, i, b.Config)
		}
		if err != nil && !errors.Is(err, tracker.ErrDenied) {
			return err
		}
		if !match || err != nil {
			err = w.fence(ctx, tx, b.ID, external)
		} else {
			_, err = apply(ctx, tx, w.org, w.ws, b, i, false)
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE source_refs SET external_snapshot=jsonb_set(external_snapshot,'{Checked}',to_jsonb(clock_timestamp()))
 WHERE binding_id=$1 AND external_id=$2`, b.ID, external); err != nil {
			return err
		}
	}
	return nil
}
