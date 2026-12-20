package verification

import (
	"collie/internal/platform"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"slices"
	"strings"
	"time"
)

var (
	ErrKeyConflict = fmt.Errorf("operation key reused: %w", ErrConflict)
	ErrBlocked     = errors.New("verification blocked")
	ErrConflict    = errors.New("operation conflict")
	ErrRequired    = errors.New("precondition required")
	ErrStale       = errors.New("stale resolution")
	ErrInvalid     = errors.New("invalid verification")
	ErrDenied      = errors.New("verification denied")
)

func id() string { return uuid.Must(uuid.NewV7()).String() }
func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}
func unique(a []string) bool {
	seen := map[string]bool{}
	for _, v := range a {
		if strings.TrimSpace(v) == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return len(a) > 0
}
func same(a, b []string) bool {
	return unique(a) && len(a) == len(b) && unique(b) && slices.Equal(sorted(a), sorted(b))
}
func sorted(a []string) []string { b := slices.Clone(a); slices.Sort(b); return b }

type Attestation struct {
	Evidence
	Actor      string
	ExecutedAt time.Time
}

type Access struct {
	ETag, Binding string
	Conditions    []string
	Published     []Test
}
type Engine struct {
	DB             platform.Beginner
	ResolutionETag func(context.Context, pgx.Tx, platform.Scope, string) (string, error)
	Sharing        Sharing
	Sources        map[string]DeploymentSource
	Whippet        Whippet
	QA             QA
	// Authorize and Validate run inside the locked transaction. See README.
	Authorize func(context.Context, pgx.Tx, platform.Scope, Subject, []Target) (Access, error)
	Validate  func(context.Context, pgx.Tx, platform.Scope, Subject, []Deployment, []Run, Attestation) error
	Contains  func(context.Context, pgx.Tx, platform.Scope, Subject, Deployment) error
	RecoverQA func(context.Context, platform.Scope, Subject, string) (Assessment, error)
	Reclaim   func(context.Context, pgx.Tx, platform.Scope, Subject, string) error
}

var _ Service = (*Engine)(nil)
var _ Gate = (*Engine)(nil)

type snapshot struct {
	Subject
	Access
	Source, Policy, Grant, Project, Plan, Phase string
	Epoch, Config                               int64
	Targets                                     []Target
	Delivered                                   time.Time
}

func (a snapshot) seal() string { a.ETag = ""; a.Phase = ""; return digest(a) }
func (e *Engine) load(ctx context.Context, tx pgx.Tx, s platform.Scope, c Command) (snapshot, error) {
	a := snapshot{Subject: Subject{TicketID: c.TicketID, PlanID: c.PlanID, EnvironmentID: c.EnvironmentID}}
	if e.Sharing == nil || e.Authorize == nil || e.Validate == nil {
		return a, ErrDenied
	}
	var ok bool
	err := tx.QueryRow(ctx, `select true from workspaces w join organizations o on o.id=w.organization_id
 join workspace_members m on m.workspace_id=w.id join organization_members om on om.id=m.member_id
 join users u on u.id=om.user_id
 where w.id=$1 and o.id=$2 and u.id=$3 and u.kind='human' and u.disabled_at is null
 and w.state='active' and o.state='active' and m.state='active' and om.state='active'
 and exists(select from member_roles where member_id=m.id and role in ('admin','developer'))
 for update of w for share of m,om,u,o`, s.WorkspaceID, s.OrganizationID, s.UserID).Scan(&ok)
	if err != nil {
		return a, errors.Join(ErrDenied, err)
	}
	// Acquire both owner and recipient locks in deterministic order.
	for _, q := range []string{
		`select id from tickets where id=$1 or id=(select f.ticket_id from repair_plans p join workflow_runs f on f.id=p.run_id where p.id=$2) order by id for update`,
		`select id from workflow_runs where ticket_id=$1 or id=(select run_id from repair_plans where id=$2) order by id for update`,
	} {
		if _, err = tx.Exec(ctx, q, c.TicketID, c.PlanID); err != nil {
			return a, err
		}
	}
	err = tx.QueryRow(ctx, `select v.id::text,v.source_revision,f.id::text,p.digest,l.id::text,b.writer_epoch,t.phase
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join workflow_runs f on f.ticket_id=t.id and f.version_id=v.id join policies l on l.id=f.policy_id
 join source_bindings b on b.id=t.binding_id cross join repair_plans p
 where t.id=$1 and p.id=$2 and t.phase in ('deployment','verification','acceptance','analysis')
 and t.control='active' and t.status not in ('cancelled','closed') and t.closed_at is null and t.deleted_at is null
 and f.state='running' and f.stopped_at is null and l.enabled and b.enabled_at is not null
 and f.round=(select max(round) from workflow_runs where ticket_id=t.id) for share of l,b`, c.TicketID, c.PlanID).Scan(&a.VersionID, &a.SourceRevision, &a.RunID, &a.PlanDigest, &a.Policy, &a.Epoch, &a.Phase)
	if err != nil {
		return a, errors.Join(ErrBlocked, err)
	}
	if err = e.Sharing.CheckShare(ctx, tx, s, a.Subject); err != nil {
		return a, err
	}
	err = tx.QueryRow(ctx, `select deployment_source,row_version,coalesce(whippet_grant_id::text,''),coalesce(project_ref,''),coalesce(test_plan_ref,'') from environments where id=$1 for share`, c.EnvironmentID).Scan(&a.Source, &a.Config, &a.Grant, &a.Project, &a.Plan)
	if err != nil {
		return a, err
	}
	if a.Grant+a.Project+a.Plan != "" {
		if a.Grant == "" || a.Project == "" || a.Plan == "" {
			return a, ErrBlocked
		}
		if err = tx.QueryRow(ctx, `select true from connection_grants g join connections c on c.id=g.connection_id where g.id=$1 and g.revoked_at is null and c.enabled and c.kind='whippet' and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id) for share of g,c`, a.Grant).Scan(&ok); err != nil {
			return a, errors.Join(ErrBlocked, err)
		}
	}
	a.Targets, a.Delivered, err = deliveries(ctx, tx, s, a.Subject)
	if err != nil {
		return a, err
	}
	a.Access, err = e.Authorize(ctx, tx, s, a.Subject, slices.Clone(a.Targets))
	if err != nil {
		return a, err
	}
	if a.Binding == "" || !unique(a.Conditions) || (a.Grant == "") != (len(a.Published) == 0) {
		return a, ErrDenied
	}
	var refs []string
	for _, t := range a.Published {
		if strings.TrimSpace(t.TestVersion) == "" {
			return a, ErrBlocked
		}
		refs = append(refs, t.TestRef)
	}
	if len(refs) > 0 && !unique(refs) {
		return a, ErrBlocked
	}
	return a, nil
}
