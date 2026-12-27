// Package review records human decisions. Approval never dispatches work.
package review

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Base struct {
	RepositoryID string `json:"repositoryId"`
	Revision     string `json:"revision"`
}

type Evidence struct {
	Refs           []string `json:"refs"`
	Impact         string   `json:"impact"`
	IndependentRef string   `json:"independentRef,omitempty"`
}

// Plan is one immutable proposal. A revised scope, base, risk or independent
// assessment requires a new ID. Refs must identify the reviewed artifacts.
type Plan struct {
	ID, TicketID, Revision, Scope, Risk           string
	Round                                         int
	SourceRevision, InputRevision                 string
	ControlVersion, BindingVersion, PolicyVersion int64
	Bases                                         []Base
	Evidence                                      Evidence
	IndependentReview                             bool
}

const uuidPattern = "^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$"

var uuid = regexp.MustCompile(uuidPattern)

func ValidBases(bases []Base) bool {
	seen := map[string]bool{}
	for _, b := range bases {
		if !uuid.MatchString(b.RepositoryID) || seen[b.RepositoryID] || strings.TrimSpace(b.Revision) == "" {
			return false
		}
		seen[b.RepositoryID] = true
	}
	return len(bases) > 0
}

func (p Plan) valid() bool {
	if !ValidBases(p.Bases) || len(p.Evidence.Refs) == 0 || strings.TrimSpace(p.Evidence.Impact) == "" ||
		strings.TrimSpace(p.Scope) == "" || strings.TrimSpace(p.Revision) == "" {
		return false
	}
	for _, ref := range p.Evidence.Refs {
		if strings.TrimSpace(ref) == "" {
			return false
		}
	}
	return !p.IndependentReview || strings.TrimSpace(p.Evidence.IndependentRef) != ""
}

const live = ` FROM tickets t JOIN reports r ON r.id=t.id
 JOIN source_refs s ON s.id=t.source_ref_id AND s.report_id=r.id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 LEFT JOIN analysis_policies a ON a.workspace_id=t.workspace_id `

const open = ` t.control='active' AND NOT t.write_blocked AND NOT r.takeover
 AND (SELECT count(*) FROM source_bindings WHERE kind='native')=1
 AND EXISTS(SELECT FROM workspaces w JOIN organizations o ON o.id=w.organization_id
 WHERE w.id=t.workspace_id AND w.state='active' AND o.state='active')
 AND r.deleted_at IS NULL
 AND r.completed_at IS NULL AND r.status IN ('open','in_progress','waiting','reopened')
 AND r.revision::text=t.source_revision `

// Propose runs in the caller's workspace-scoped transaction after checking
// the producer lease, repository grants and evidence provenance.
func Propose(ctx context.Context, tx pgx.Tx, p Plan) error {
	if !p.valid() {
		return errors.New("invalid repair proposal")
	}
	var id string
	return tx.QueryRow(ctx, `WITH proposed AS (INSERT INTO repair_plans
 (organization_id,workspace_id,id,ticket_id,round,source_revision,input_revision,control_version,
 binding_version,policy_version,plan_revision,scope,bases,evidence,risk,independent_review)
 SELECT t.organization_id,t.workspace_id,$1,t.id,t.round,t.source_revision,t.input_revision,t.control_version,
 b.row_version,coalesce(a.revision,0),$9,$10,$11,$12,$13,$14`+live+`
 WHERE t.id=$2 AND (t.round,t.source_revision,t.input_revision,t.control_version,b.row_version,coalesce(a.revision,0))
 =($3,$4,$5,$6,$7,$8) AND `+open+` FOR UPDATE OF r,t FOR SHARE OF b RETURNING ticket_id)
 UPDATE tickets SET progress='waiting_review' WHERE id IN (SELECT ticket_id FROM proposed) RETURNING id`,
		p.ID, p.TicketID, p.Round, p.SourceRevision, p.InputRevision, p.ControlVersion, p.BindingVersion, p.PolicyVersion,
		p.Revision, p.Scope, p.Bases, p.Evidence, p.Risk, p.IndependentReview).Scan(&id)
}

// Filter after LIMIT so superseded decisions never become current again.
// Outer aliases t and r are the visible ticket and its native report.
const latest = `SELECT p.*,ap.policy FROM (
 SELECT * FROM repair_plans WHERE ticket_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1
 ) p JOIN source_refs sr ON sr.id=t.source_ref_id AND sr.report_id=r.id
 JOIN source_bindings sb ON sb.id=sr.binding_id AND sb.enabled AND sb.kind='native'
 LEFT JOIN analysis_policies ap ON ap.workspace_id=t.workspace_id
 WHERE ` + open + ` AND (p.round,p.source_revision,p.input_revision,p.control_version,p.binding_version,p.policy_version)
 =(t.round,t.source_revision,t.input_revision,t.control_version,sb.row_version,coalesce(ap.revision,0))
 AND jsonb_typeof(p.evidence->'impact')='string' AND p.evidence->>'impact' ~ '[^[:space:]]'
 AND CASE WHEN jsonb_typeof(p.evidence->'refs')='array' THEN
 jsonb_array_length(p.evidence->'refs')>0 AND NOT EXISTS(
 SELECT FROM jsonb_array_elements(p.evidence->'refs') x
 WHERE jsonb_typeof(x)<>'string' OR x#>>'{}' !~ '[^[:space:]]') ELSE false END
 AND (NOT p.independent_review OR (jsonb_typeof(p.evidence->'independentRef')='string'
 AND p.evidence->>'independentRef' ~ '[^[:space:]]'))
 AND jsonb_array_length(p.bases)=(SELECT count(DISTINCT x->>'repositoryId')
 FROM jsonb_array_elements(p.bases) x WHERE x->>'repositoryId' ~ '` + uuidPattern + `'
 AND jsonb_typeof(x->'revision')='string' AND x->>'revision' ~ '[^[:space:]]')`

// Once a repair intent is committed the same proposal cannot be decided
// again, including after failure, cancellation, or grant expiry.
const UnclaimedSQL = ` NOT EXISTS (SELECT FROM engineering_steps claimed
 WHERE claimed.ticket_id=p.ticket_id AND claimed.plan_id=p.id AND claimed.stage='repair')`

const PendingSQL = latest + " AND p.state='pending' AND " + UnclaimedSQL

type policy struct {
	Enabled bool
	Mode    string
	MaxRisk int
}

func (p Plan) approvable(a policy) bool {
	if !a.Enabled || (a.Mode != "controlled_repair" && a.Mode != "autonomous_repair") {
		return false
	}
	switch p.Risk {
	case "R1":
		return a.MaxRisk >= 1
	case "R2":
		return a.MaxRisk >= 2 && p.IndependentReview
	case "R3":
		return a.MaxRisk >= 3 && p.IndependentReview
	}
	return false
}

func load(ctx context.Context, tx pgx.Tx, tid, state string, humanQueue bool) (Plan, bool, error) {
	p := Plan{TicketID: tid}
	var a policy
	err := tx.QueryRow(ctx, `SELECT p.id,p.plan_revision,p.scope,p.risk,p.round,p.source_revision,p.input_revision,
 p.control_version,p.binding_version,p.policy_version,p.bases,p.evidence,p.independent_review,coalesce(p.policy,'{}')
 FROM tickets t JOIN reports r ON r.id=t.id CROSS JOIN LATERAL (`+latest+`) p
 WHERE t.id=$1 AND p.state=$2 AND (NOT $3::boolean OR `+UnclaimedSQL+`) AND (p.state='pending' OR EXISTS(
 SELECT FROM workspace_members w JOIN member_roles m ON m.member_id=w.id
 JOIN operation_receipts c ON c.id=p.receipt_id AND c.actor_ref=w.id::text AND c.action='controlTicket'
 AND c.state='recorded' AND c.target_ref=t.id::text AND c.result->>'resourceId'=p.id::text
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE w.id=p.reviewer_id AND w.state='active' AND o.state='active' AND m.role='reviewer'
 AND w.updated_at<=p.decided_at AND m.created_at<=p.decided_at AND u.kind='human' AND u.disabled_at IS NULL))`, tid, state, humanQueue).Scan(
		&p.ID, &p.Revision, &p.Scope, &p.Risk,
		&p.Round, &p.SourceRevision, &p.InputRevision, &p.ControlVersion, &p.BindingVersion, &p.PolicyVersion, &p.Bases, &p.Evidence, &p.IndependentReview, &a)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !p.valid() {
		return Plan{}, false, nil
	}
	return p, p.approvable(a), err
}

// Pending returns the current plan and whether approval is allowed. An empty ID means no review.
func Pending(ctx context.Context, tx pgx.Tx, tid string) (Plan, bool, error) {
	return load(ctx, tx, tid, "pending", true)
}

// Undecided is for execution revalidation only. An undecided plan, including
// one already claimed, grants no authority without the live operator grant.
func Undecided(ctx context.Context, tx pgx.Tx, tid string) (Plan, bool, error) {
	return load(ctx, tx, tid, "pending", false)
}

// Approved compares the complete independently refreshed plan, including
// actual repository bases. Call under workspace and ticket locks immediately
// before use. The executor must still check repository, agent and tool grants.
func Approved(ctx context.Context, tx pgx.Tx, want Plan) (bool, error) {
	p, ok, err := load(ctx, tx, want.TicketID, "approved", false)
	return err == nil && ok && reflect.DeepEqual(p, want), err
}
