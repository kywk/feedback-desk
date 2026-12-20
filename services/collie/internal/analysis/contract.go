// Package analysis defines the internal R7 ports and staff API projections.
package analysis

import (
	"context"

	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/queue"
	"github.com/jackc/pgx/v5"
)

// Run stays inside Collie. Never serialize it to an executor or HTTP client.
type Run struct {
	Job                                            queue.Job
	Scope                                          platform.Scope
	RunID, PolicyID, InputRevision, PolicyRevision string
	Policy                                         Policy
}

// Orchestrator owns queue leases, dispatch and the final guarded transaction.
type Orchestrator interface {
	Process(context.Context, queue.Job) error
}

// Conversation and Decision run inside queue.Store.Complete after CheckWrite.
// Implementations use the supplied transaction and never perform external I/O.
type Conversation interface {
	RecordPM(context.Context, pgx.Tx, Run, agent.Task) (PM, *PublicMessage, error)
	// RecordDelivery reconciles the ticket ID and operation in a separate scoped transaction.
	RecordDelivery(context.Context, pgx.Tx, string, Delivery) error
}
type Decision interface {
	RecordRD(context.Context, pgx.Tx, Run, agent.Task) (RD, *Plan, error)
}

// Reviewer uses the authenticated ticket action transaction, including its
// existing If-Match and idempotency checks. The string is the ticket ID.
type Reviewer interface {
	ReviewPlan(context.Context, pgx.Tx, platform.Scope, string, Review) error
}

type ID = string
type Text = string
type Tag = string
type List = []Text
type Mode = string
type Risk = string

type Analysis struct {
	TicketID        ID         `json:"ticketId"`
	InputRevision   Text       `json:"inputRevision"`
	SourceRevision  Text       `json:"sourceRevision"`
	PolicyRevision  Text       `json:"policyRevision,omitempty"`
	Mode            Mode       `json:"mode"`
	Capabilities    List       `json:"capabilities"`
	Gaps            List       `json:"gaps"`
	DeliveredRounds int64      `json:"deliveredRounds"`
	Pm              *PM        `json:"pm,omitempty"`
	Rd              *RD        `json:"rd,omitempty"`
	Plan            *Plan      `json:"plan,omitempty"`
	History         []Approval `json:"history"`
}

type PM struct {
	Classification        string    `json:"classification"`
	Summary               Text      `json:"summary"`
	Title                 Text      `json:"title,omitempty"`
	Steps                 List      `json:"steps,omitempty"`
	Actual                Text      `json:"actual,omitempty"`
	Expected              Text      `json:"expected,omitempty"`
	Impact                Text      `json:"impact,omitempty"`
	Urgency               Text      `json:"urgency,omitempty"`
	Missing               List      `json:"missing,omitempty"`
	SuggestedRepositories List      `json:"suggestedRepositories,omitempty"`
	EvidenceRefs          List      `json:"evidenceRefs"`
	NextAction            string    `json:"nextAction"`
	Questions             List      `json:"questions"`
	ReplyDraft            Text      `json:"replyDraft,omitempty"`
	Delivery              *Delivery `json:"delivery,omitempty"`
}

type Delivery struct {
	OperationID ID     `json:"operationId"`
	State       string `json:"state"`
	ReceiptRef  Text   `json:"receiptRef,omitempty"`
}

type PublicMessage struct {
	Body Text `json:"body"`
}

type Factor struct {
	Score        int64 `json:"score"`
	Reason       Text  `json:"reason"`
	EvidenceRefs List  `json:"evidence_refs"`
}

type Assessment struct {
	CauseOrRequirement Factor `json:"cause_or_requirement"`
	Implementation     Factor `json:"implementation"`
	Impact             Factor `json:"impact"`
	ScopeAndChecks     Factor `json:"scope_and_checks"`
	Verification       Factor `json:"verification"`
}

type RD struct {
	Summary            Text       `json:"summary"`
	Assessment         Assessment `json:"assessment"`
	Total              int64      `json:"total"`
	Risk               Risk       `json:"risk"`
	Repositories       []ID       `json:"repositories"`
	ProposedChanges    List       `json:"proposedChanges"`
	VerificationPlan   List       `json:"verificationPlan"`
	AcceptanceCriteria List       `json:"acceptanceCriteria"`
	Gaps               List       `json:"gaps"`
	Decision           string     `json:"decision"`
	IndependentReview  bool       `json:"independentReview"`
}

type Plan struct {
	PlanID       ID       `json:"planId"`
	PlanRevision Text     `json:"planRevision"`
	Digest       Text     `json:"digest"`
	Scope        Text     `json:"scope"`
	Strategy     Text     `json:"strategy"`
	Verification Text     `json:"verification"`
	Acceptance   Text     `json:"acceptance"`
	Targets      []Target `json:"targets"`
}

type Target struct {
	RepositoryID ID    `json:"repositoryId"`
	BaseCommit   Text  `json:"baseCommit"`
	AllowedPaths List  `json:"allowedPaths"`
	RuleVersion  int64 `json:"ruleVersion"`
	DeployOrder  int64 `json:"deployOrder"`
}

type Review struct {
	Action         string `json:"action"`
	PlanID         ID     `json:"planId"`
	PlanRevision   Text   `json:"planRevision"`
	PolicyRevision Text   `json:"policyRevision"`
	Reason         Text   `json:"reason"`
}

type Approval struct {
	Review        Review `json:"review"`
	ReviewerID    ID     `json:"reviewerId"`
	InputRevision Text   `json:"inputRevision"`
	PlanDigest    Text   `json:"planDigest"`
	DecidedAt     string `json:"decidedAt"`
	Effective     bool   `json:"effective"`
}

type Receipt struct {
	OperationID ID     `json:"operationId"`
	ResourceID  ID     `json:"resourceId"`
	State       string `json:"state"`
}

type Error struct {
	Code      string `json:"code"`
	Message   Text   `json:"message"`
	RequestID Text   `json:"requestId"`
}

type PolicyView struct {
	PolicyRevision Text   `json:"policyRevision"`
	Policy         Policy `json:"policy"`
}

type RoleRoute struct {
	Role         string `json:"role"`
	Priority     int64  `json:"priority"`
	DefinitionID ID     `json:"definitionId"`
	Enabled      bool   `json:"enabled"`
}

type Policy struct {
	Routes            []RoleRoute `json:"routes"`
	Enabled           bool        `json:"enabled"`
	Mode              Mode        `json:"mode"`
	MaxRounds         int64       `json:"maxRounds"`
	QuestionsPerRound int64       `json:"questionsPerRound"`
	AutoScore         int64       `json:"autoScore"`
	MaxRisk           int64       `json:"maxRisk"`
	MaxAttempts       int64       `json:"maxAttempts"`
	Minutes           int64       `json:"minutes"`
	MaxParallel       int64       `json:"maxParallel"`
	TokenBudget       int64       `json:"tokenBudget"`
	CostLimit         string      `json:"costLimit"`
}

type Repository struct {
	RepositoryID ID              `json:"repositoryId"`
	RuleVersion  int64           `json:"ruleVersion"`
	Config       RepositoryInput `json:"config"`
}

type RepositoryInput struct {
	Name         Text   `json:"name"`
	Mode         string `json:"mode"`
	Locator      Text   `json:"locator"`
	GrantID      ID     `json:"grantId,omitempty"`
	InstanceID   ID     `json:"instanceId,omitempty"`
	BaseBranch   Text   `json:"baseBranch"`
	Purpose      Text   `json:"purpose"`
	Stack        List   `json:"stack"`
	Dependencies []ID   `json:"dependencies"`
	Rules        []Rule `json:"rules"`
}

type Rule struct {
	Action      string `json:"action"`
	Effect      string `json:"effect"`
	PathPattern string `json:"pathPattern"`
	RiskFloor   int64  `json:"riskFloor"`
	Sources     []ID   `json:"sources"`
	Modules     List   `json:"modules"`
	Keywords    List   `json:"keywords"`
}
