package cases

import (
	"collie/internal/platform"
	v "collie/internal/verification"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

func (s Store) Read(ctx context.Context, sc platform.Scope, t string) (Resolution, error) {
	var out Resolution
	e := s.with(ctx, sc, func(x session) error {
		if e := x.group(t, ""); e != nil {
			return e
		}
		i, a, e := x.input(t)
		if e != nil {
			return e
		}
		out, _, e = x.resolve(i, a, false)
		return e
	})
	if e != nil {
		return Resolution{}, e
	}
	return out, nil
}

func (x session) resolve(i Input, a Access, invite bool) (Resolution, []v.Clearance, error) {
	r := Resolution{TicketID: i.TicketID, Cases: []CaseView{}, Checks: []Check{}}
	var passed []v.Clearance
	stamp := []any{i, a, x.member}
	cs, e := x.list(`select case_id::text from case_links where ticket_id=$1 and released_at is null order by case_id`, i.TicketID)
	if e != nil {
		return r, nil, e
	}
	for _, c := range cs {
		view := CaseView{CaseID: c}
		rows, e := x.tx.Query(x, `select l.ticket_id::text,l.id::text,c.row_version from case_links l join cases c on c.id=l.case_id where l.case_id=$1 and released_at is null order by ticket_id`, c)
		if e != nil {
			return r, nil, e
		}
		links, e := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
			Ticket, Link string
			Version      int64
		}])
		if e != nil {
			return r, nil, e
		}
		for _, l := range links {
			_, access, e := x.input(l.Ticket)
			if errors.Is(e, Hidden) {
				continue
			}
			if e != nil {
				return r, nil, e
			}
			view.TicketIDs = append(view.TicketIDs, l.Ticket)
			stamp = append(stamp, l, access)
		}
		r.Cases = append(r.Cases, view)
	}
	rows, e := x.tx.Query(x, `select p.id::text,p.digest,e.id::text,e.row_version from repair_plans p
 join workflow_runs w on w.id=p.run_id cross join environments e
 where w.ticket_id=$1 or p.case_id::text=any($2) order by p.id,e.id`, i.TicketID, cs)
	if e != nil {
		return r, nil, e
	}
	candidates, e := pgx.CollectRows(rows, pgx.RowToStructByPos[struct {
		Plan, Digest, Env string
		Version           int64
	}])
	if e != nil {
		return r, nil, e
	}
	for _, p := range candidates {
		b := v.Subject{TicketID: i.TicketID, VersionID: i.VersionID, RunID: i.RunID, SourceRevision: i.SourceRevision, PlanID: p.Plan, PlanDigest: p.Digest, EnvironmentID: p.Env}
		d, e := x.share(b)
		if errors.Is(e, Hidden) || errors.Is(e, Denied) {
			continue
		}
		if e != nil {
			return r, nil, e
		}
		check := Check{PlanID: p.Plan, EnvironmentID: p.Env, State: "blocked"}
		// A new round for the same release can have an identical projection.
		// Bind its receipt and generation too, scoped to this visible pair.
		var revision string
		if e = x.row(`select coalesce((select o.id::text||':'||o.row_version from workflow_events w
 join operation_receipts o on o.id=w.receipt_id where w.run_id=$1 and w.stage='verification'
 and o.action='verification' and o.target_ref=$2 and o.result->>'PlanID'=$3 and o.result->>'EnvironmentID'=$4
 order by w.sequence desc limit 1),'')`, i.RunID, i.TicketID, p.Plan, p.Env).Scan(&revision); e != nil {
			return r, nil, e
		}
		stamp = append(stamp, p)
		// First inspect can mint local proofs for an already stored shared
		// release. Until this ticket records a round, those proofs are not
		// a verification snapshot and must not invalidate its own If-Match.
		if revision != "" {
			stamp = append(stamp, d)
		}
		stamp = append(stamp, revision)
		if x.Gate != nil {
			var clear v.Clearance
			state := "passed"
			if x.Status != nil {
				state, clear, e = x.Status(x, x.tx, x.scope, b, d)
			}
			if x.Status == nil || (invite && e == nil && state == "passed") {
				clear, e = x.Gate.Check(x, x.tx, x.scope, b, d)
			}
			if e == nil && state != "passed" {
				check.State = state
				check.DeploymentDigest = clear.DeploymentDigest
			} else if e == nil && valid(clear, b) {
				check.State = "passed"
				check.DeploymentDigest = clear.DeploymentDigest
				check.EvidenceDigest = clear.EvidenceDigest
				passed = append(passed, clear)
			}
		}
		r.Checks = append(r.Checks, check)
	}
	r.ETag = `"` + digest([]any{r, stamp}) + `"`
	return r, passed, nil
}
func valid(c v.Clearance, b v.Subject) bool {
	return c.Subject == b && !blank(c.EvidenceDigest) && !blank(c.DeploymentDigest) && len(c.VerificationIDs) > 0
}

func (s Store) Link(ctx context.Context, sc platform.Scope, l Link) (v.Receipt, error) {
	return s.write(ctx, sc, l.Write, l, nil)
}
func (s Store) Invite(ctx context.Context, sc platform.Scope, in Invitation) (v.Receipt, error) {
	return s.write(ctx, sc, in.Write, Link{}, &in)
}
func (s Store) write(ctx context.Context, sc platform.Scope, w Write, l Link, in *Invitation) (v.Receipt, error) {
	var out v.Receipt
	e := s.with(ctx, sc, func(x session) error {
		if e := x.group(w.TicketID, l.CaseID); e != nil {
			return e
		}
		i, a, e := x.input(w.TicketID)
		if e != nil {
			return e
		}
		if !a.Operate || in == nil && !a.Manage || in != nil && !a.Send {
			return Denied
		}
		action := "case." + l.Action
		if in != nil {
			action = "case.invite"
		}
		hash := digest([]any{l, in})
		var prior string
		e = x.row(`select id::text,target_ref,state,request_digest from operation_receipts where actor_ref=$1 and operation_key=$2`, sc.UserID.String(), w.IdempotencyKey).Scan(&out.OperationID, &out.ResourceID, &out.State, &prior)
		if e == nil {
			if prior != hash {
				return KeyConflict
			}
			if in != nil {
				return x.recheck(out.OperationID, false)
			}
			if l.Action == "confirm" {
				return x.members(l.CaseID)
			}
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if blank(w.IfMatch) || blank(w.IdempotencyKey) {
			return Required
		}
		if !i.active() {
			return Conflict
		}
		r, passed, e := x.resolve(i, a, in != nil)
		if e != nil {
			return e
		}
		if r.ETag != w.IfMatch {
			return Stale
		}
		out = v.Receipt{OperationID: id(), ResourceID: i.TicketID, State: "recorded"}
		var result any
		if in == nil {
			c, e := x.link(i, l)
			if e != nil {
				return e
			}
			result = map[string]string{"caseId": c, "ticketId": i.TicketID}
		} else {
			clear, e := x.disclosure(i, *in, passed)
			if e != nil {
				return e
			}
			var duplicate bool
			e = x.row(`select exists(select from operation_receipts where action='case.invite' and target_ref=$1 and result->'Clearance'->>'RunID'=$2 and result->'Clearance'->>'EvidenceDigest'=$3)`, i.TicketID, i.RunID, in.EvidenceDigest).Scan(&duplicate)
			if e != nil {
				return e
			}
			if duplicate {
				return Conflict
			}
			out.State = "accepted"
			result = delivery{clear, *in}
			if e = x.enqueue(out.OperationID, action, map[string]string{"operationId": out.OperationID}); e != nil {
				return e
			}
		}
		if e = x.exec(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result,checked_at)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,clock_timestamp())`, out.OperationID, sc.OrganizationID, sc.WorkspaceID, sc.UserID.String(), w.IdempotencyKey, action, i.TicketID, hash, w.IfMatch, out.State, result); e != nil {
			return e
		}
		return x.exec(`insert into ticket_events(id,organization_id,workspace_id,binding_id,event_id,ticket_id,kind,digest,occurred_at,state,version_id)
 select $1,organization_id,workspace_id,binding_id,$2,id,$3,$4,clock_timestamp(),'processed',$5 from tickets where id=$6`, id(), out.OperationID, action, hash, i.VersionID, i.TicketID)
	})
	if e != nil {
		return v.Receipt{}, e
	}
	return out, nil
}
func (x session) enqueue(key, topic string, payload any) error {
	return x.exec(`insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token)
 values($1,$2,$3,$4,$5,$6,clock_timestamp(),0,0)`, id(), x.scope.OrganizationID, x.scope.WorkspaceID, key, topic, payload)
}
func (x session) members(c string) error {
	ids, e := x.list(`select ticket_id::text from case_links l join cases c on c.id=l.case_id where case_id=$1 and released_at is null and c.state='open'`, c)
	if e != nil {
		return e
	}
	if len(ids) == 0 {
		return Hidden
	}
	for _, t := range ids {
		_, a, e := x.input(t)
		if e != nil {
			return e
		}
		if !a.Operate {
			return Denied
		}
	}
	return nil
}
func (x session) link(i Input, l Link) (string, error) {
	c := l.CaseID
	switch l.Action {
	case "create":
		if blank(l.Title) || c != "" {
			return "", Invalid
		}
		c = id()
		if e := x.exec(`insert into cases(id,organization_id,workspace_id,title,state) values($1,$2,$3,$4,'open')`, c, x.scope.OrganizationID, x.scope.WorkspaceID, l.Title); e != nil {
			return "", e
		}
	case "confirm", "release":
		if blank(c) || l.Title != "" {
			return "", Invalid
		}
		if l.Action == "release" {
			return c, missing(x.row(`update case_links set released_at=clock_timestamp() where case_id=$1 and ticket_id=$2 and released_at is null returning id`, c, i.TicketID).Scan(new(any)))
		}
		if e := x.members(c); e != nil {
			return "", e
		}
	default:
		return "", Invalid
	}
	e := x.row(`insert into case_links(id,organization_id,workspace_id,case_id,ticket_id,confirmed_by_id)
 values($1,$2,$3,$4,$5,$6) on conflict do nothing returning id`, id(), x.scope.OrganizationID, x.scope.WorkspaceID, c, i.TicketID, x.member).Scan(new(any))
	if errors.Is(e, pgx.ErrNoRows) {
		return "", Conflict
	}
	return c, e
}

// ResolutionETag uses the caller's locked transaction, including the same
// visibility and verification projection as GET. Status never requests an ETag.
func (s Store) ResolutionETag(ctx context.Context, tx pgx.Tx, sc platform.Scope, t string) (string, error) {
	x := session{s, ctx, tx, sc, ""}
	if err := x.lock(true); err != nil {
		return "", err
	}
	if err := x.group(t, ""); err != nil {
		return "", err
	}
	i, a, err := x.input(t)
	if err != nil {
		return "", err
	}
	r, _, err := x.resolve(i, a, false)
	return r.ETag, err
}
