package cases

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	KeyConflict = fmt.Errorf("operation key reused: %w", Conflict)
	Hidden      = errors.New("case resource invisible")
	Denied      = errors.New("case operation denied")
	Conflict    = errors.New("case state conflict")
	Required    = errors.New("missing condition")
	Stale       = errors.New("resolution changed")
	Invalid     = errors.New("invalid case request")
)

// All callbacks inspect trusted, request-local observations or local SQL only.
type Access struct {
	Read, Operate, Manage, Send bool
	Revision                    string
}
type Input struct {
	TicketID, VersionID, SourceRevision, RunID, Reporter, Kind, Status, Phase, Control, State, Policy string
	Revision, Row, RunRow, PolicyRow                                                                  int64
}
type Store struct {
	DB      platform.Beginner
	Recheck func(context.Context, pgx.Tx, platform.Scope, string) error
	Status  func(context.Context, pgx.Tx, platform.Scope, v.Subject, []v.Deployment) (string, v.Clearance, error)
	Access  func(context.Context, pgx.Tx, platform.Scope, Input) Access
	// Observe checks repository, environment and recipient-specific coverage rights.
	Observe  func(context.Context, pgx.Tx, platform.Scope, v.Subject) ([]v.Deployment, bool)
	Gate     v.Gate
	Approved func(context.Context, pgx.Tx, platform.Scope, v.Clearance, Invitation) bool
	// Current checks continued authorization of delivered evidence for the reporter.
	Current func(context.Context, pgx.Tx, platform.Scope, v.Clearance) bool
	Analyze func(context.Context, pgx.Tx, platform.Scope, Comparison) bool
}

var _ Service = Store{}
var _ Lifecycle = Store{}
var _ v.Sharing = Store{}

func id() string { return uuid.Must(uuid.NewV7()).String() }
func digest(x any) string {
	b, err := json.Marshal(x)
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}
func blank(s string) bool { return strings.TrimSpace(s) == "" }
func missing(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return Hidden
	}
	return e
}

type session struct {
	Store
	context.Context
	tx     pgx.Tx
	scope  platform.Scope
	member string
}

func (x session) row(q string, args ...any) pgx.Row { return x.tx.QueryRow(x, q, args...) }
func (x session) exec(q string, args ...any) error  { _, e := x.tx.Exec(x, q, args...); return e }
func (x session) list(q string, args ...any) ([]string, error) {
	rows, e := x.tx.Query(x, q, args...)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (x *session) lock(engineer bool) error {
	s := x.scope
	e := x.row(`select w.id from workspaces w join organizations o on o.id=w.organization_id
 where w.id=$1 and o.id=$2 and w.state='active' and o.state='active'
 and scope_id('app.user_id')=$3 for update of w for share of o`, s.WorkspaceID, s.OrganizationID, s.UserID).Scan(new(any))
	if e != nil || !engineer {
		return missing(e)
	}
	e = x.row(`select m.id::text from workspace_members m join organization_members a on a.id=m.member_id
 join users u on u.id=a.user_id join member_roles r on r.member_id=m.id
 where m.workspace_id=$1 and a.user_id=$2 and u.disabled_at is null and u.kind='human'
 and m.state='active' and a.state='active' and r.role in ('developer','admin') for share of m,a,u`, s.WorkspaceID, s.UserID).Scan(&x.member)
	if errors.Is(e, pgx.ErrNoRows) {
		return Denied
	}
	return e
}
func (s Store) with(ctx context.Context, sc platform.Scope, fn func(session) error) error {
	return platform.WithScope(ctx, s.DB, sc, func(tx pgx.Tx) error {
		x := session{s, ctx, tx, sc, ""}
		if e := x.lock(true); e != nil {
			return e
		}
		return fn(x)
	})
}

func (x session) input(t string) (Input, Access, error) {
	var i Input
	e := x.row(`select t.id::text,v.id::text,v.source_revision,t.reporter_ref,b.kind,t.status,t.phase,t.control,t.current_revision,t.row_version,
 coalesce(r.id::text,''),case when r.stopped_at is not null and r.state<>'completed' then 'cancelled' else coalesce(r.state,'') end,coalesce(r.row_version,0),coalesce(p.id::text,''),coalesce(p.row_version,0)
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join source_bindings b on b.id=t.binding_id and b.enabled_at is not null
 left join lateral(select * from workflow_runs where ticket_id=t.id order by round desc limit 1) r on r.version_id=v.id
 left join policies p on p.id=r.policy_id and p.enabled
 where t.id=$1 and t.deleted_at is null`, t).Scan(&i.TicketID, &i.VersionID, &i.SourceRevision, &i.Reporter, &i.Kind, &i.Status, &i.Phase, &i.Control, &i.Revision, &i.Row, &i.RunID, &i.State, &i.RunRow, &i.Policy, &i.PolicyRow)
	if e != nil {
		return i, Access{}, missing(e)
	}
	if x.Access == nil {
		return i, Access{}, Hidden
	}
	a := x.Access(x, x.tx, x.scope, i)
	if !a.Read || blank(a.Revision) {
		return i, a, Hidden
	}
	return i, a, nil
}

// Lock only the current case neighbourhood. Immutable plans are read under
// the workspace lock. The caller of CheckShare follows the same lock order.
func (x session) group(t, c string) error {
	ids, e := x.list(`select id::text from tickets where id=$1 or id in
 (select ticket_id from case_links where released_at is null and
 (case_id::text=$2 or case_id in(select case_id from case_links where ticket_id=$1 and released_at is null))) order by id for update`, t, c)
	if e != nil {
		return e
	}
	for _, q := range []string{
		`select id from workflow_runs where ticket_id::text=any($1) order by id for update`,
		`select id from cases where id in(select case_id from case_links where ticket_id::text=any($1) and released_at is null) order by id for update`,
		`select id from case_links where ticket_id::text=any($1) and released_at is null order by id for update`,
	} {
		if e = x.exec(q, ids); e != nil {
			return e
		}
	}
	if x.Recheck != nil {
		return x.Recheck(x, x.tx, x.scope, t)
	}
	return nil
}
func (i Input) active() bool {
	return i.Control == "active" && i.Status != "closed" && i.Status != "resolved" && i.Status != "cancelled"
}
func (i Input) live() bool {
	return i.active() && i.Policy != "" && (i.State == "running" || i.State == "waiting_input")
}

func (s Store) CheckShare(ctx context.Context, tx pgx.Tx, sc platform.Scope, b v.Subject) error {
	x := session{s, ctx, tx, sc, ""}
	if e := x.lock(true); e != nil {
		return e
	}
	if e := x.group(b.TicketID, ""); e != nil {
		return e
	}
	_, e := x.share(b)
	return e
}
func (x session) share(b v.Subject) ([]v.Deployment, error) {
	i, a, e := x.input(b.TicketID)
	if e != nil {
		return nil, e
	}
	if !a.Operate || !i.live() || i.RunID != b.RunID || i.VersionID != b.VersionID || i.SourceRevision != b.SourceRevision {
		return nil, Denied
	}
	owner, run, e := x.owner(b)
	if e != nil {
		return nil, e
	}
	o, oa, e := x.input(owner)
	if e != nil {
		return nil, e
	}
	closed := o.Status == "closed" || o.Status == "resolved"
	if !oa.Operate || o.RunID != run || o.Policy == "" || (!o.live() && !(closed && o.State == "completed" && o.Control == "active")) || x.Observe == nil {
		return nil, Denied
	}
	d, ok := x.Observe(x, x.tx, x.scope, b)
	if !ok {
		return nil, Denied
	}
	return d, nil
}

func (x session) owner(b v.Subject) (string, string, error) {
	var owner, run string
	e := x.row(`select r.ticket_id::text,r.id::text from repair_plans p join workflow_runs r on r.id=p.run_id
 join environments env on env.id=$3
 where p.id=$1 and p.digest=$2 and not exists(select from repair_plans n where n.run_id=p.run_id and n.version>p.version)
 and (r.ticket_id=$4 or exists(select from cases c join case_links l on l.case_id=c.id join case_links m on m.case_id=c.id
 where c.id=p.case_id and c.state='open' and l.ticket_id=r.ticket_id and m.ticket_id=$4 and l.released_at is null and m.released_at is null))
 for share of env`, b.PlanID, b.PlanDigest, b.EnvironmentID, b.TicketID).Scan(&owner, &run)
	if e != nil {
		return "", "", missing(e)
	}

	return owner, run, nil
}
