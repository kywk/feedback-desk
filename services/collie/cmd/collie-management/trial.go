package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/agentadmin"
	"collie/internal/integration/mcp"
	"collie/internal/platform"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// One listener serves one private workspace. The HTTP client never selects
// the tenant, service principal, source or allowed data level.
type trialPull struct {
	Organization, Workspace, ServiceUser, Binding string
	AllowDeep                                     bool
}

func loadTrialPull(path string) (trialPull, error) {
	var cfg trialPull
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return cfg, agent.ErrDenied
	}
	f, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	d := json.NewDecoder(f)
	d.DisallowUnknownFields()
	if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF {
		return cfg, agent.ErrInvalid
	}
	for _, v := range []string{cfg.Organization, cfg.Workspace, cfg.ServiceUser, cfg.Binding} {
		id, err := uuid.Parse(v)
		if err != nil || id.String() != v || id.Version() != 7 || id.Variant() != uuid.RFC4122 {
			return cfg, agent.ErrInvalid
		}
	}
	return cfg, nil
}

func (cfg trialPull) check(ctx context.Context, tx pgx.Tx, scope platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
	var deny authority.Decision
	r := t.Route
	if cfg.Organization != scope.OrganizationID.String() || cfg.Workspace != scope.WorkspaceID.String() || cfg.ServiceUser != scope.UserID.String() ||
		!r.Claim() || r.Pin.Reason != "confirmed_sample" || r.Instance == "" || e.Instance != r.Instance || e.Attempt != t.Attempt || e.Lease != t.Lease ||
		(r.Pin.Level != "basic" && !(cfg.AllowDeep && r.Pin.Level == "deep")) || len(t.Required) != 1 || t.Required[0] != "text" || len(r.Tools)+len(r.Commands)+len(r.Knowledge) != 0 || t.MaxCost != 0 {
		return deny, agent.ErrDenied
	}
	switch e.Action {
	case "started", "heartbeat", "completed":
	default:
		return deny, agent.ErrDenied
	}
	var external string
	err := tx.QueryRow(ctx, `select x.external_id from agent_tasks t
 join ticket_versions v on v.id=t.input_version_id join tickets x on x.id=v.ticket_id
 where t.id=$1 and x.binding_id=$2 and x.instance_key='agent-trial' and x.deleted_at is not null`, t.Task, cfg.Binding).Scan(&external)
	if err != nil {
		return deny, err
	}
	b, err := (source.Scope{Org: cfg.Organization, Workspace: cfg.Workspace, User: cfg.ServiceUser}).Access(ctx, tx, cfg.Binding, external, "read")
	if err != nil || b.Kind != "builtin" || b.Epoch != t.WriterEpoch {
		return deny, agent.ErrDenied
	}
	// AuthorizePullTrial already locked and verified the paired credential,
	// service membership, initiating session and deployment pins in this tx.
	return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Revision: t.Authorization}, nil
}

func registerTrialPull(mux *http.ServeMux, pool *pgxpool.Pool, h *agentadmin.Integration, path string) error {
	cfg, err := loadTrialPull(path)
	if err != nil {
		return err
	}
	var scope platform.Scope
	if pool == nil || h == nil || scope.OrganizationID.Scan(cfg.Organization) != nil || scope.WorkspaceID.Scan(cfg.Workspace) != nil || scope.UserID.Scan(cfg.ServiceUser) != nil {
		return agent.ErrInvalid
	}
	// Use MCP's authenticated receipt verifier. Grant no formal Store actions.
	auth, err := mcp.NewAuthority(func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (authority.Decision, error) {
		return authority.Decision{}, agent.ErrDenied
	}, nil)
	if err != nil {
		return err
	}
	server := mcp.Server{Scope: scope, Store: agent.Store{DB: pool, Auth: auth}}
	handler := mcp.TrialsOnly(server.WithTrials(h, cfg.check))
	for _, route := range []string{"/mcp", "/bridge", "/bridge/report"} {
		mux.Handle(route, handler)
	}
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := server.SweepTrials(ctx)
			cancel()
			if err != nil {
				log.Print("trial reconciliation pending")
			}
		}
	}()
	return nil
}
