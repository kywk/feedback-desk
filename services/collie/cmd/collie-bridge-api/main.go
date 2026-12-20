// Loopback entry for a pinned, preapproved builtin task. Production deployments
// embed mcp.Server with R7's policy and trusted recovery implementation.
package main

import (
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/mcp"
	"collie/internal/platform"
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"log"
	"net/http"
	"os"
	"time"
)

func required(k string) string {
	v := os.Getenv("COLLIE_" + k)
	if v == "" {
		log.Fatal("missing COLLIE_" + k)
	}
	return v
}
func main() {
	var scope platform.Scope
	if scope.OrganizationID.Scan(required("ORG")) != nil || scope.WorkspaceID.Scan(required("WORKSPACE")) != nil || scope.UserID.Scan(required("SERVICE_USER")) != nil {
		log.Fatal("invalid scope")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, required("DSN"))
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	var ok bool
	if db.QueryRow(ctx, "select current_user='collie_app'").Scan(&ok) != nil || !ok {
		log.Fatal("requires collie_app")
	}
	binding, definition, instance, worker, task := required("BINDING"), required("DEFINITION"), required("INSTANCE"), required("WORKER"), required("TASK")
	check := func(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
		if s != scope || t.Task != task || t.Route.Instance != instance || t.Route.Definition != definition || t.Route.Source != "external" || e.Action == "tool" {
			return authority.Decision{}, agent.ErrDenied
		}
		var allowed bool
		err := tx.QueryRow(ctx, `select true from work_items w join workflow_runs f on f.id=w.run_id join tickets x on x.id=f.ticket_id join source_bindings b on b.id=x.binding_id
 where w.id=$1 and w.lease_owner=$2 and b.kind='builtin' and b.id=$3 and b.enabled_at is not null and 'read'=any(b.allowed_actions) for share`, t.Work, worker, binding).Scan(&allowed)
		return authority.Decision{Caller: allowed, Credential: allowed, Source: allowed, Egress: allowed, Recovery: allowed, Revision: "pinned-v1"}, err
	}
	auth, err := mcp.NewAuthority(check, nil)
	if err != nil {
		log.Fatal("invalid policy")
	}
	server := mcp.Server{Store: agent.Store{DB: db, Auth: auth}, Scope: scope}
	go func() {
		for range time.Tick(15 * time.Second) {
			if server.Sweep(ctx) != nil {
				log.Print("reconciliation pending")
			}
		}
	}()
	h := http.Server{Addr: "127.0.0.1:8087", Handler: server, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	if h.ListenAndServe() != nil {
		log.Fatal("listener stopped")
	}
}
