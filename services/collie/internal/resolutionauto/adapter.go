// Package resolutionauto connects the management API to Whippet and R6.
package resolutionauto

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"time"

	w "collie/internal/integration/whippet"
	"collie/internal/platform"
	"collie/internal/resolution"
	v "collie/internal/verification"
	qa "collie/internal/verificationagent"
	"github.com/jackc/pgx/v5"
)

// Check is a mandatory, transaction-local policy and observation provider.
// It authorizes the exact action (including artifacts or reclamation) and
// returns an immutable snapshot. See README for the trust boundary.
type Check func(context.Context, pgx.Tx, platform.Scope, v.Subject, Request) (Observation, error)
type Request struct {
	Action  w.Action
	Run     v.Run
	Reclaim bool
}
type Observation struct {
	Scope                                              platform.Scope
	Subject                                            v.Subject
	ObservedAt, ExpiresAt                              time.Time
	Session                                            w.Session
	GrantID, ProjectRef, TestPlanRef, DeploymentDigest string
	Tests                                              []v.Test // ordered TestRef and TestVersion only
	Runs                                               []v.Run  // current authorized attempts with ordered artifact references
}
type Options struct {
	DB           platform.Beginner
	Endpoint     string
	HTTP         *http.Client
	Check        Check
	RecoveryUser string // R6 recovery only. Never replaces the engineer for evidence access.
	Worker       func(context.Context, platform.Scope, v.Subject, []v.Run) (qa.Worker, error)
}
type Adapter struct {
	opts   Options
	client *w.Client
}

func Bind(c *resolution.Config, o Options) (*Adapter, error) {
	if c == nil || o.DB == nil || o.Check == nil || o.Worker == nil || o.HTTP == nil || o.HTTP.Transport == nil {
		return nil, v.ErrDenied
	}
	a := &Adapter{opts: o}
	client, err := w.New(o.Endpoint, o.HTTP, a.authorize)
	if err != nil {
		return nil, err
	}
	a.client = client
	c.Whippet, c.QA, c.Published, c.ValidateRuns, c.RecoverQA = a, a, a.Published, a.ValidateRuns, a.RecoverQA
	return a, nil
}

var id = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.:-]{0,255}$`)
var digest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func (o Observation) valid(now time.Time, s platform.Scope, u v.Subject, endpoint string) bool {
	return o.Scope == s && o.Subject == u && !now.Before(o.ObservedAt) && now.Sub(o.ObservedAt) <= time.Minute && now.Before(o.ExpiresAt) &&
		o.Session.Endpoint == endpoint && id.MatchString(o.Session.Workspace) && id.MatchString(o.Session.Environment) &&
		id.MatchString(o.GrantID) && id.MatchString(o.ProjectRef) && id.MatchString(o.TestPlanRef)
}

func (o Observation) published() bool {
	seen := map[string]bool{}
	for _, t := range o.Tests {
		if t != (v.Test{TestRef: t.TestRef, TestVersion: t.TestVersion}) || !id.MatchString(t.TestRef) || !id.MatchString(t.TestVersion) || seen[t.TestRef] {
			return false
		}
		seen[t.TestRef] = true
	}
	return o.Session.Published && len(seen) > 0
}
func (o Observation) matches(t v.Test) bool {
	return o.GrantID == t.GrantID && o.ProjectRef == t.ProjectRef && o.TestPlanRef == t.TestPlanRef && digest.MatchString(o.DeploymentDigest) && o.DeploymentDigest == t.DeploymentDigest && id.MatchString(t.OperationID)
}

func (a *Adapter) observe(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, q Request) (Observation, error) {
	o, err := a.opts.Check(ctx, tx, s, u, q)
	if err != nil {
		return Observation{}, v.ErrDenied
	}
	var now time.Time
	if q.Reclaim {
		err = tx.QueryRow(ctx, "select clock_timestamp()").Scan(&now)
	} else {
		err = tx.QueryRow(ctx, `select clock_timestamp() from environments e
 join connection_grants g on g.id=e.whippet_grant_id and g.workspace_id=e.workspace_id
 join connections c on c.id=g.connection_id and c.organization_id=g.organization_id
 where e.id=$1 and e.workspace_id=$2 and g.organization_id=$3 and g.id=$4
 and e.project_ref=$5 and e.test_plan_ref=$6 and g.revoked_at is null
 and g.resource_ref=e.project_ref and g.actions @> array['read','run']::text[]
 and c.enabled and c.kind='whippet' and c.endpoint=$7
 and (c.private_workspace_id is null or c.private_workspace_id=e.workspace_id)
 and exists(select from tickets t join ticket_versions i on i.ticket_id=t.id and i.revision=t.current_revision
 join workflow_runs f on f.version_id=i.id and f.ticket_id=t.id
 join policies p on p.id=f.policy_id and p.enabled
 join source_bindings b on b.id=t.binding_id and b.enabled_at is not null and 'read'=any(b.allowed_actions)
 where t.id=$8 and i.id=$9 and i.source_revision=$10 and f.id=$11 and t.workspace_id=e.workspace_id
 and t.control='active' and t.closed_at is null and t.deleted_at is null and t.status not in ('cancelled','closed','resolved')
 and f.state='running' and f.stopped_at is null and f.round=(select max(round) from workflow_runs where ticket_id=t.id)
 for share of t,f,p,b)
 for share of e,g,c`, u.EnvironmentID, s.WorkspaceID, s.OrganizationID, o.GrantID, o.ProjectRef, o.TestPlanRef, a.opts.Endpoint, u.TicketID, u.VersionID, u.SourceRevision, u.RunID).Scan(&now)
	}
	if err != nil || ctx.Err() != nil || !o.valid(now, s, u, a.opts.Endpoint) || !q.Reclaim && !o.published() {
		return Observation{}, v.ErrDenied
	}
	return o, nil
}

func (a *Adapter) Published(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject) ([]v.Test, error) {
	o, err := a.observe(ctx, tx, s, u, Request{Action: "published"})
	return slices.Clone(o.Tests), err
}

// Read the last round only. Filtering by key before ordering could revive
// an older successful round after a new inspection.
type round struct {
	v.Subject
	Actor, State, DeploymentDigest, QAIntent string
	Runs                                     []v.Run
}

func latest(ctx context.Context, tx pgx.Tx, u v.Subject) (round, error) {
	var r round
	// Serialize with management mutations before locking a receipt.
	var active bool
	if tx.QueryRow(ctx, "select true from workspaces where id=scope_id('app.workspace_id') and state='active' for share").Scan(&active) != nil || !active {
		return r, v.ErrDenied
	}
	err := tx.QueryRow(ctx, `select case when o.result->>'ID'=o.id::text and o.result->>'Actor'=o.actor_ref
 and o.result->>'Mode'='whippet' and o.expected_revision=$5 and o.checked_at is not null
 and (o.state='reconciling' and o.result->>'State' in ('verifying','cancelling')
 or o.state='recorded' and o.result->>'State'='passed') then o.result end from workflow_events w join operation_receipts o on o.id=w.receipt_id
 where w.run_id=$1 and w.stage='verification' and o.action='verification' and o.target_ref=$2
 and o.result->>'PlanID'=$3 and o.result->>'EnvironmentID'=$4
 order by w.sequence desc limit 1 for share of o`, u.RunID, u.TicketID, u.PlanID, u.EnvironmentID, u.VersionID).Scan(&r)
	if err != nil || r.Subject != u || len(r.Runs) == 0 || !digest.MatchString(r.DeploymentDigest) {
		return round{}, v.ErrStale
	}
	return r, nil
}
