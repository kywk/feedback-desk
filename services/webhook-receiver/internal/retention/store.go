package retention

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
)

var conflict = errors.New("conflict")
var missing = errors.New("not_found")
var denied = errors.New("forbidden")

type request struct {
	action, route, actor, key string
	Days                      int
	Enabled                   *bool
	CaseID                    string
	Held                      *bool
	PreviewID                 string
}

type session struct {
	context.Context
	pgx.Tx
	request
}

func (s session) row(sql string, args ...any) pgx.Row { return s.QueryRow(s.Context, sql, args...) }
func hash(value string) []byte                        { sum := sha256.Sum256([]byte(value)); return sum[:] }

// Serialize with relay claims and control revisions. Recheck authorization after waiting.
func run(ctx context.Context, pool *pgxpool.Pool, q request, authorized func() bool) (any, error) {
	var route pgtype.UUID
	if route.Scan(q.route) != nil || route.String() != q.route || route.Bytes[6]>>4 != 7 || route.Bytes[8]>>6 != 2 {
		return nil, missing
	}
	var out any
	err := platform.WithRoute(ctx, pool, route, func(tx pgx.Tx) error {
		s := session{ctx, tx, q}
		var binding string
		err := s.row("select connection_ref from routes where id=$1 and enabled", route).Scan(&binding)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing
		}
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", binding); err != nil {
			return err
		}
		var version int64
		err = s.row("select row_version from routes where id=$1 and enabled and connection_ref=$2", route, binding).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return missing
		}
		if err != nil {
			return err
		}
		if !authorized() {
			return denied
		}
		if q.action == "read" {
			var data json.RawMessage
			err = s.row(overview).Scan(&data)
			out = data
			return err
		}
		if q.action == "scheduled" {
			var enabled bool
			if err = s.row("select exists(select from retention_policy where enabled)").Scan(&enabled); err != nil || !enabled {
				return err
			}
		}
		target := q.route
		action := q.action
		if action == "hold" {
			target = q.CaseID
			if !*q.Held {
				action = "release"
			}
		}
		var key []byte
		if q.key != "" {
			key = hash(q.key)
		}
		tag, err := tx.Exec(ctx, `insert into retention_audit(route_id,actor_id,action,target,key_hash)
 values($1,$2,$3,$4,$5) on conflict do nothing`, route, q.actor, "retention."+action, target, key)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict
		}
		switch q.action {
		case "policy", "hold":
			out = map[string]bool{"ok": true}
			err = s.configure()
		default:
			out, err = s.clean(version)
		}
		if err != nil {
			return err
		}
		// A long sweep must roll back if route configuration or grants changed.
		var current bool
		if err = s.row("select exists(select from routes where id=$1 and enabled and row_version=$2)", route, version).Scan(&current); err != nil {
			return err
		}
		if !current || !authorized() {
			return denied
		}
		return nil
	})
	return out, err
}

const overview = `select jsonb_build_object(
 'categories',jsonb_build_array(jsonb_build_object('category','webhook',
 'days',coalesce((select days from retention_policy),7),
 'enabled',exists(select from retention_policy where enabled),
 'count',count(*),'bytes',coalesce(sum(octet_length(envelope::text)),0),'cleanable',true)),
 'holds',coalesce((select jsonb_agg(delivery_id order by delivery_id) from retention_holds),'[]'),
 'audit',coalesce((select jsonb_agg(jsonb_build_object('action',action,'actorId',actor_id,
 'target',target,'at',to_char(at at time zone 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"')) order by seq desc)
 from retention_audit),'[]'))
 from deliveries where available_at<>'infinity' and envelope<>'{}'`

func (s session) configure() error {
	if s.action == "policy" {
		_, err := s.Exec(s.Context, `insert into retention_policy(route_id,days,enabled) values($1,$2,$3)
 on conflict(route_id) do update set days=excluded.days,enabled=excluded.enabled,revision=retention_policy.revision+1`, s.route, s.Days, *s.Enabled)
		return err
	}
	var found bool
	if err := s.row("select exists(select from deliveries where id=$1 and available_at<>'infinity' and envelope<>'{}')", s.CaseID).Scan(&found); err != nil {
		return err
	}
	if !found {
		return missing
	}
	sql := "delete from retention_holds where route_id=$1 and delivery_id=$2"
	if *s.Held {
		sql = "insert into retention_holds values($1,$2) on conflict do nothing"
	}
	if _, err := s.Exec(s.Context, sql, s.route, s.CaseID); err != nil {
		return err
	}
	// Increment even for a hold followed by release between preview and confirmation.
	_, err := s.Exec(s.Context, `insert into retention_policy(route_id) values($1)
 on conflict(route_id) do update set revision=retention_policy.revision+1`, s.route)
	return err
}

type item struct {
	Category string `json:"category"`
	ID       string `json:"id"`
	CaseID   string `json:"caseId"`
	Bytes    int64  `json:"bytes"`
}

func (s session) clean(routeVersion int64) (any, error) {
	var revision int64
	if err := s.row("select coalesce((select revision from retention_policy),0)").Scan(&revision); err != nil {
		return nil, err
	}
	rows, err := s.Query(s.Context, "select id::text,row_version,bytes from retention_candidates order by id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []item{}
	versions := []int64{}
	for rows.Next() {
		var id string
		var version, size int64
		if err = rows.Scan(&id, &version, &size); err != nil {
			return nil, err
		}
		items = append(items, item{"webhook", id, id, size})
		versions = append(versions, version)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	data, err := json.Marshal([]any{routeVersion, revision, items, versions})
	if err != nil {
		return nil, err
	}
	snapshot := sha256.Sum256(data)
	result := map[string]any{"items": items}
	switch s.action {
	case "preview":
		if _, err = s.Exec(s.Context, "delete from retention_previews where expires_at<=clock_timestamp()"); err != nil {
			return nil, err
		}
		token := rand.Text()
		var expires time.Time
		err = s.row(`insert into retention_previews(route_id,actor_id,token_hash,snapshot)
 values($1,$2,$3,$4) returning expires_at`, s.route, s.actor, hash(token), snapshot[:]).Scan(&expires)
		result["previewId"] = token
		result["expiresAt"] = expires.UTC()
		return result, err
	case "execute":
		tag, err := s.Exec(s.Context, `delete from retention_previews where actor_id=$1 and token_hash=$2
 and snapshot=$3 and expires_at>clock_timestamp()`, s.actor, hash(s.PreviewID), snapshot[:])
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, conflict
		}
	case "scheduled":
	default:
		return nil, denied
	}
	for i, v := range items {
		var erased bool
		if err = s.row("select erase_delivery($1,$2,$3)", v.ID, versions[i], s.actor).Scan(&erased); err != nil {
			return nil, err
		}
		if !erased {
			return nil, conflict
		}
	}
	return result, nil
}
