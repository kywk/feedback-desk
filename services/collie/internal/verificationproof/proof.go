// Package verificationproof binds live release observations and completed R6
// tasks to ticket-scoped V1 evidence. Use a collie_app pool with RLS enabled.
package verificationproof

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrBlocked = errors.New("verification proof unavailable")

// Check is mandatory and transaction-local. Recheck sharing, source, operator,
// policy, all repositories and evidence access. For QA also authenticate the
// R6 proof, check current published runs/attempts and return the required criteria.
// No provider calls here. Target identifies deployment, Runs identifies QA.
// First check access before reading, then recheck with ProofID and, for QA,
// the completed Task. Reject any untrusted source or unauthorized artifact.
type Check func(context.Context, pgx.Tx, platform.Scope, v.Subject, Access) ([]string, error)
type Access struct {
	Target  v.Target
	Runs    []v.Run
	Task    agent.Task
	ProofID string
}

type Store struct {
	DB       platform.Beginner
	Check    Check
	ProofTTL time.Duration // Maximum lifetime of new evidence, set by policy.
	// Sources maps exact deployment_source values to trusted local read-only
	// mounts controlled exclusively by deployment observers. Never use CI output,
	// repository contents, user uploads or a network filesystem.
	Sources map[string]fs.FS
}

var _ v.DeploymentSource = Store{}
var _ v.QA = Store{}

func nonempty(ss ...string) bool {
	for _, s := range ss {
		if strings.TrimSpace(s) == "" {
			return false
		}
	}
	return true
}
func digest(x any) string {
	b, err := json.Marshal(x)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

type environment struct {
	source, grant, project, plan string
	version                      int64
	now                          time.Time
}

func (s Store) scoped(ctx context.Context, scope platform.Scope, q v.Subject, access Access, fn func(pgx.Tx, environment) error) error {
	if s.DB == nil || s.Check == nil || s.ProofTTL <= 0 {
		return ErrBlocked
	}
	return platform.WithScope(ctx, s.DB, scope, func(tx pgx.Tx) error {
		var env environment
		// Serialize proof creation and replay per workspace.
		var active bool
		if err := tx.QueryRow(ctx, "select true from workspaces where organization_id=$1 and id=$2 and state='active' for update", scope.OrganizationID, scope.WorkspaceID).Scan(&active); err != nil {
			return err
		}
		if _, err := s.Check(ctx, tx, scope, q, access); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `select e.deployment_source,e.row_version,coalesce(e.whippet_grant_id::text,''),coalesce(e.project_ref,''),coalesce(e.test_plan_ref,''),clock_timestamp()
 from tickets t join ticket_versions i on i.ticket_id=t.id and i.revision=t.current_revision
 join workflow_runs f on f.ticket_id=t.id and f.version_id=i.id
 join policies p on p.id=f.policy_id and p.enabled
 join source_bindings b on b.id=t.binding_id and b.enabled_at is not null and 'read'=any(b.allowed_actions)
 join environments e on e.workspace_id=t.workspace_id
 where t.id=$1 and i.id=$2 and f.id=$3 and i.source_revision=$4 and e.id=$5
 and t.workspace_id=$6 and t.organization_id=$7 and t.control='active' and t.closed_at is null and t.deleted_at is null
 and t.status not in ('closed','cancelled','resolved') and t.phase in ('deployment','verification','acceptance')
 and f.state='running' and f.stopped_at is null
 and exists(select from repair_plans where id=$8 and digest=$9)
 for share of t,f,p,b,e`, q.TicketID, q.VersionID, q.RunID, q.SourceRevision, q.EnvironmentID, scope.WorkspaceID, scope.OrganizationID, q.PlanID, q.PlanDigest).Scan(&env.source, &env.version, &env.grant, &env.project, &env.plan, &env.now)
		if err != nil {
			return err
		}
		return fn(tx, env)
	})
}

// Reuse only identical, still-live evidence. Never refresh revoked/expired proof.
func record(ctx context.Context, tx pgx.Tx, scope platform.Scope, q v.Subject, kind, ref, revision, pin string, expires time.Time) (string, error) {
	var id string
	var valid bool
	err := tx.QueryRow(ctx, `select id::text,digest=$5 and visibility='internal' and expires_at>clock_timestamp()
 from evidence where ticket_id=$1 and kind=$2 and source_ref=$3 and revision=$4
 order by created_at desc,id desc limit 1`, q.TicketID, kind, ref, revision, pin).Scan(&id, &valid)
	if err == nil && valid {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) || pin == "" {
		return "", ErrBlocked
	}
	key, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at)
 select $1,$2,$3,$4,$5,$6,$7,$8,'internal',$9 where $9::timestamptz>clock_timestamp() returning id::text`, key.String(), scope.OrganizationID, scope.WorkspaceID, q.TicketID, kind, ref, revision, pin, expires).Scan(&id)
	return id, err
}
