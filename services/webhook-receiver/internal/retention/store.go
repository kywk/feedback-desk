package retention

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
)

var stale = errors.New("stale")
var conflict = errors.New("conflict")
var missing = errors.New("not_found")
var denied = errors.New("forbidden")

type request struct {
	action, route, actor, key string
	Days                      int
	Enabled                   bool
	Before                    time.Time
	Match                     string
	ResourceID                string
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
		var revision int64
		if err = s.row("select coalesce((select revision from retention_policy),0)").Scan(&revision); err != nil {
			return err
		}
		etag := fmt.Sprintf(`"%s-%d-%d"`, q.route, version, revision)
		switch q.action {
		case "read":
			var data json.RawMessage
			err = s.row(overview).Scan(&data)
			out = state{etag, data}
			return err
		case "scheduled":
			var enabled bool
			if err = s.row("select exists(select from retention_policy where enabled)").Scan(&enabled); err != nil || !enabled {
				return err
			}
			if _, err = s.clean(version, revision, ""); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `insert into retention_audit(route_id,actor_id,action,target) values($1,$2,'retention.scheduled',$1)`, route, q.actor)
		default:
			out, err = s.write(etag, version, revision)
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

type state struct {
	tag  string
	body json.RawMessage
}

const overview = `select jsonb_build_object(
 'days',coalesce((select days from retention_policy),7),
 'enabled',exists(select from retention_policy where enabled),
 'holds',coalesce((select jsonb_agg(delivery_id order by delivery_id) from retention_holds),'[]'))`

type receipt struct {
	Operation string `json:"operationId"`
	Receipt   string `json:"receiptId"`
	Target    string `json:"resourceId"`
	Count     *int   `json:"-"`
}

func (r receipt) response() any {
	if r.Count != nil {
		return map[string]any{"previewId": r.Operation, "count": *r.Count}
	}
	return r
}

// Under the route lock, replay the committed receipt before comparing the
// current version. A successful policy change invalidates its own If-Match.
func (s session) write(etag string, version, revision int64) (any, error) {
	data, err := json.Marshal([]any{s.actor, s.action, s.request})
	if err != nil {
		return nil, err
	}
	digest, key := hash(string(data)), hash(s.key)
	var r receipt
	var prior []byte
	err = s.row(`select request_hash,operation_id::text,receipt_id::text,target::text,preview_count
        from retention_audit where route_id=$1 and key_hash=$2`, s.route, key).Scan(&prior, &r.Operation, &r.Receipt, &r.Target, &r.Count)
	if err == nil {
		if !bytes.Equal(prior, digest) {
			return nil, conflict
		}
		return r.response(), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if s.Match != etag {
		return nil, stale
	}
	r.Operation, r.Receipt, r.Target = platform.NewID().String(), platform.NewID().String(), s.route
	action := s.action
	if action == "hold" {
		r.Target = s.ResourceID
		if !*s.Held {
			action = "release"
		}
	}
	switch s.action {
	case "policy", "hold":
		err = s.configure()
	case "preview", "execute":
		var count int
		count, err = s.clean(version, revision, r.Operation)
		if s.action == "preview" {
			r.Count = &count
		}
	default:
		return nil, denied
	}
	if err != nil {
		return nil, err
	}
	_, err = s.Exec(s.Context, `insert into retention_audit(route_id,actor_id,action,target,key_hash,request_hash,operation_id,receipt_id,preview_count)
        values($1,$2,$3,$4,$5,$6,$7,$8,$9)`, s.route, s.actor, "retention."+action, r.Target, key, digest, r.Operation, r.Receipt, r.Count)
	return r.response(), err
}

func (s session) configure() error {
	if s.action == "policy" {
		_, err := s.Exec(s.Context, `insert into retention_policy(route_id,days,enabled) values($1,$2,$3)
 on conflict(route_id) do update set days=excluded.days,enabled=excluded.enabled,revision=retention_policy.revision+1`, s.route, s.Days, s.Enabled)
		return err
	}
	var found bool
	if err := s.row("select exists(select from deliveries where id=$1 and available_at<>'infinity' and envelope<>'{}')", s.ResourceID).Scan(&found); err != nil {
		return err
	}
	if !found {
		return missing
	}
	sql := "delete from retention_holds where route_id=$1 and delivery_id=$2"
	if *s.Held {
		sql = "insert into retention_holds values($1,$2) on conflict do nothing"
	}
	if _, err := s.Exec(s.Context, sql, s.route, s.ResourceID); err != nil {
		return err
	}
	// Increment even for a hold followed by release between preview and confirmation.
	_, err := s.Exec(s.Context, `insert into retention_policy(route_id) values($1)
 on conflict(route_id) do update set revision=retention_policy.revision+1`, s.route)
	return err
}

type item struct {
	ID      string
	Version int64
}

func (s session) clean(routeVersion, revision int64, token string) (int, error) {
	var before *time.Time
	switch s.action {
	case "preview":
		before = &s.Before
	case "execute":
		err := s.row(`select before_at from retention_previews where actor_id=$1 and token_hash=$2 and expires_at>clock_timestamp()`, s.actor, hash(s.PreviewID)).Scan(&before)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, conflict
		}
		if err != nil {
			return 0, err
		}
	case "scheduled":
	default:
		return 0, denied
	}
	rows, err := s.Query(s.Context, `select c.id::text,c.row_version from retention_candidates c
        join deliveries d using(route_id,id)
        where $1::timestamptz is null or d.received_at<$1 order by c.id`, before)
	if err != nil {
		return 0, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[item])
	if err != nil {
		return 0, err
	}
	data, err := json.Marshal([]any{routeVersion, revision, items})
	if err != nil {
		return 0, err
	}
	snapshot := sha256.Sum256(data)
	switch s.action {
	case "preview":
		if _, err = s.Exec(s.Context, "delete from retention_previews where expires_at<=clock_timestamp()"); err != nil {
			return 0, err
		}
		_, err = s.Exec(s.Context, `insert into retention_previews(route_id,actor_id,token_hash,snapshot,before_at)
            values($1,$2,$3,$4,$5)`, s.route, s.actor, hash(token), snapshot[:], before)
		return len(items), err
	case "execute":
		tag, err := s.Exec(s.Context, `delete from retention_previews where actor_id=$1 and token_hash=$2
 and snapshot=$3 and expires_at>clock_timestamp()`, s.actor, hash(s.PreviewID), snapshot[:])
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() != 1 {
			return 0, conflict
		}
	case "scheduled":
	default:
		return 0, denied
	}
	for _, v := range items {
		var erased bool
		if err = s.row("select erase_delivery($1,$2,$3)", v.ID, v.Version, s.actor).Scan(&erased); err != nil {
			return 0, err
		}
		if !erased {
			return 0, conflict
		}
	}
	return len(items), nil
}
