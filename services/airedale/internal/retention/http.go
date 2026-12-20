// Package retention manages Airedale's unclaimed upload lifecycle.
package retention

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object = map[string]any
type job struct {
	ctx                            context.Context
	tx                             pgx.Tx
	ws, org, actor, trace, op, key string
	input                          object
}

func id() string             { return platform.NewID().String() }
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

var uuid = regexp.MustCompile("^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$")
var validKey = regexp.MustCompile("^[!-~]{1,128}$")

func Register(m *http.ServeMux, p *pgxpool.Pool) {
	const root = "/api/v1/workspaces/{workspaceId}/retention"
	for op, method := range map[string]string{"": "GET", "policy": "PUT", "hold": "PUT", "preview": "POST", "execute": "POST"} {
		path := root
		if op != "" {
			path += "/" + op
		}
		m.HandleFunc(method+" "+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			out, status := handle(p, r, op)
			if status != 200 {
				out = object{"code": fmt.Sprint(status)}
			}
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(out)
		})
	}
}

func handle(p *pgxpool.Pool, r *http.Request, op string) (object, int) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(r.Header.Values("Authorization")) != 1 || len(token) != 64 {
		return nil, 401
	}
	j := job{ws: strings.ToLower(r.PathValue("workspaceId")), op: op, key: r.Header.Get("Idempotency-Key")}
	if op != "" {
		typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		b, e := io.ReadAll(io.LimitReader(r.Body, 4097))
		if err != nil || typ != "application/json" || len(r.Header.Values("Idempotency-Key")) != 1 || !validKey.MatchString(j.key) || e != nil || len(b) > 4096 || json.Unmarshal(b, &j.input) != nil || j.input == nil {
			return nil, 400
		}
	}
	return j.run(r.Context(), p, token)
}

// Only explicitly configured installations run a timer. Read the rotating
// session afresh on each tick. Startup never triggers a sweep.
func Schedule(ctx context.Context, p *pgxpool.Pool) {
	ws, file := os.Getenv("AIREDALE_RETENTION_WORKSPACE_ID"), os.Getenv("AIREDALE_RETENTION_SESSION_FILE")
	if !uuid.MatchString(ws) || file == "" {
		return
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			b, err := os.ReadFile(file)
			if err != nil {
				log.Print("retention session unavailable")
				continue
			}
			j := job{op: "schedule", ws: strings.ToLower(ws), key: id()}
			if _, status := j.run(ctx, p, strings.TrimSpace(string(b))); status != 200 {
				log.Printf("retention sweep refused (%d)", status)
			}
		}
	}
}

type refusal int

func require(ok bool, status int) {
	if !ok {
		panic(refusal(status))
	}
}
func check(err error) {
	if err != nil {
		panic(err)
	}
}
func (j *job) row(sql string, args ...any) pgx.Row { return j.tx.QueryRow(j.ctx, sql, args...) }
func (j *job) exec(sql string, args ...any) int64 {
	tag, err := j.tx.Exec(j.ctx, sql, args...)
	check(err)
	return tag.RowsAffected()
}

func (j *job) run(ctx context.Context, p *pgxpool.Pool, token string) (out object, status int) {
	defer func() {
		if v := recover(); v != nil {
			out, status = nil, 503
			switch e := v.(type) {
			case refusal:
				status = int(e)
			case error:
				log.Printf("retention unavailable (%T)", e)
			default:
				panic(v)
			}
		}
	}()
	require(uuid.MatchString(j.ws), 400)
	require(len(token) == 64, 401)
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	tx, err := p.Begin(ctx)
	check(err)
	defer tx.Rollback(context.Background())
	j.ctx, j.tx, j.trace = ctx, tx, id()
	j.authorize(digest(token))
	out, status = j.apply()
	check(tx.Commit(ctx))
	return
}

func (j *job) authorize(secret string) {
	err := j.row(`SELECT u.id FROM credentials c JOIN users u ON u.id=c.user_id
 WHERE current_user='airedale_app' AND c.digest=$1 AND c.kind='session' AND c.revoked_at IS NULL
 AND c.expires_at>clock_timestamp() AND u.kind='human' AND u.disabled_at IS NULL FOR SHARE OF c,u`, secret).Scan(&j.actor)
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
	rows, err := j.tx.Query(j.ctx, "SELECT id::text FROM organizations WHERE state='active' ORDER BY id FOR SHARE")
	check(err)
	orgs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	check(err)
	for _, j.org = range orgs {
		j.exec(`SELECT set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),
 set_config('app.user_id',$3,true),set_config('app.route_id','',true),set_config('TimeZone','UTC',true)`, j.org, j.ws, j.actor)
		var ok bool
		err = j.row("SELECT true FROM workspaces WHERE id=$1 AND state='active' FOR UPDATE", j.ws).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		check(err)
		err = j.row(`SELECT true FROM workspace_members w JOIN organization_members o ON o.id=w.member_id
 JOIN member_roles r ON r.member_id=w.id WHERE o.user_id=$1 AND o.state='active' AND w.state='active'
 AND r.role='workspace_admin' FOR SHARE OF o,w`, j.actor).Scan(&ok)
		require(!errors.Is(err, pgx.ErrNoRows), 403)
		check(err)
		check(j.row("SELECT expires_at>clock_timestamp() FROM credentials WHERE digest=$1", secret).Scan(&ok))
		require(ok, 401)
		return
	}
	require(false, 404)
}
