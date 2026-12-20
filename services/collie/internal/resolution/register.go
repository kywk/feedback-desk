// Package resolution composes the authenticated R9 management endpoints.
package resolution

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"collie/internal/cases"
	"collie/internal/platform"
	"collie/internal/resolutionapi"
	"collie/internal/source"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	Analyze      func(context.Context, pgx.Tx, platform.Scope, cases.Comparison) bool
	Reader       func(platform.Scope) source.Reader
	Sources      map[string]fs.FS
	Whippet      v.Whippet
	QA           v.QA
	Published    func(context.Context, pgx.Tx, platform.Scope, v.Subject) ([]v.Test, error)
	ValidateRuns func(context.Context, pgx.Tx, platform.Scope, v.Subject, []v.Run, v.Attestation) error
	RecoverQA    func(context.Context, platform.Scope, v.Subject, string) (v.Assessment, error)
}

func ConfigFromEnv(reader source.Reader) Config {
	var paths map[string]string
	c := Config{Sources: map[string]fs.FS{}}
	if json.Unmarshal([]byte(os.Getenv("COLLIE_DEPLOYMENT_SOURCES")), &paths) == nil {
		for name, path := range paths {
			if name != "" && filepath.IsAbs(path) {
				c.Sources[name] = os.DirFS(path)
			}
		}
	}
	// The configured native reader routes by the verified Reference.Actor.
	// Rebuilding it with the engineer as the service account rejects delegates.
	org, ws := os.Getenv("COLLIE_ORG_ID"), os.Getenv("COLLIE_WORKSPACE_ID")
	native := os.Getenv("COLLIE_NATIVE_CONFIG") != ""
	c.Reader = func(s platform.Scope) source.Reader {
		if native && (s.OrganizationID.String() != org || s.WorkspaceID.String() != ws) {
			return nil
		}
		return reader
	}
	return c
}

func Register(m *http.ServeMux, pool *pgxpool.Pool, c Config) cases.Lifecycle {
	store, engine := compose(pool, c, access)
	store.Recheck = resolutionapi.Recheck
	engine.ResolutionETag = store.ResolutionETag
	resolutionapi.Register(m, resolutionapi.Config{Pool: pool, Reader: c.Reader, Cases: store, Verification: engine, Classify: classify})
	return c.lifecycle(pool)
}

func compose(pool *pgxpool.Pool, c Config, check func(context.Context, pgx.Tx, platform.Scope, cases.Input) cases.Access) (*cases.Store, *v.Engine) {
	store := &cases.Store{DB: pool, Access: check, Observe: c.observe, Approved: approved}
	engine := &v.Engine{DB: pool, Sharing: store, Authorize: c.authorize, Validate: c.validate, Sources: map[string]v.DeploymentSource{}, Whippet: c.Whippet, QA: c.QA, RecoverQA: c.RecoverQA}
	p := proof.Store{DB: pool, Sources: c.Sources, ProofTTL: 24 * time.Hour, Check: func(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, a proof.Access) ([]string, error) {
		if err := store.CheckShare(ctx, tx, s, u); err != nil {
			return nil, err
		}
		if len(a.Runs) > 0 {
			return nil, v.ErrDenied
		}
		return criteria(ctx, tx, u)
	}}
	for k := range c.Sources {
		engine.Sources[k] = p
	}
	store.Status = engine.Status
	store.Gate = engine
	return store, engine
}

func classify(err error) string {
	switch {
	case errors.Is(err, cases.KeyConflict), errors.Is(err, v.ErrKeyConflict):
		return "idempotency_conflict"
	case errors.Is(err, cases.Hidden):
		return "not_found"
	case errors.Is(err, cases.Denied), errors.Is(err, v.ErrDenied):
		return "forbidden"
	case errors.Is(err, cases.Stale), errors.Is(err, v.ErrStale):
		return "stale_version"
	case errors.Is(err, cases.Required), errors.Is(err, v.ErrRequired):
		return "precondition_required"
	case errors.Is(err, cases.Invalid), errors.Is(err, v.ErrInvalid):
		return "invalid_input"
	case errors.Is(err, cases.Conflict), errors.Is(err, v.ErrConflict), errors.Is(err, v.ErrBlocked), errors.Is(err, proof.ErrBlocked):
		return "conflict"
	}
	return "unavailable"
}

func pin(a ...any) string {
	b, err := json.Marshal(a)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

func access(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
	// Only the primary external ticket has a fresh operator-scoped observation.
	if i.Kind != "builtin" && resolutionapi.Recheck(ctx, tx, s, i.TicketID) != nil {
		return cases.Access{}
	}
	return staffAccess(ctx, tx, s, i)
}
func staffAccess(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
	var binding, external, instance string
	var send bool
	var row int64
	if tx.QueryRow(ctx, `select b.id::text,t.external_id,t.instance_key,'comment'=any(b.allowed_actions),b.row_version from tickets t join source_bindings b on b.id=t.binding_id where t.id=$1 for share of b`, i.TicketID).Scan(&binding, &external, &instance, &send, &row) != nil {
		return cases.Access{}
	}
	actor := source.Scope{Org: s.OrganizationID.String(), Workspace: s.WorkspaceID.String(), User: s.UserID.String()}
	b, err := actor.Access(ctx, tx, binding, external, "read")
	if err != nil || !b.Staff || b.Instance != instance {
		return cases.Access{}
	}
	return cases.Access{Read: true, Operate: true, Manage: true, Send: send, Revision: pin(binding, row, b.Epoch, b.Actor, i.VersionID, i.SourceRevision, i.Policy, i.PolicyRow)}
}
