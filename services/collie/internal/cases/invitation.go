package cases

import (
	"collie/internal/platform"
	v "collie/internal/verification"
	"context"
)

type delivery struct {
	Clearance  v.Clearance
	Invitation Invitation
}

func (x session) disclosure(i Input, in Invitation, passed []v.Clearance) (v.Clearance, error) {
	if blank(in.Summary) || blank(in.Version) || len(in.Steps) == 0 {
		return v.Clearance{}, Invalid
	}
	seen := map[string]bool{}
	for _, step := range in.Steps {
		if seen[step] {
			return v.Clearance{}, Invalid
		}
		seen[step] = true
		if blank(step) {
			return v.Clearance{}, Invalid
		}
	}
	if i.Phase != "verification" {
		return v.Clearance{}, Conflict
	}
	for _, c := range passed {
		if c.PlanID == in.PlanID && c.EnvironmentID == in.EnvironmentID && c.EvidenceDigest == in.EvidenceDigest {
			if x.Approved == nil || !x.Approved(x, x.tx, x.scope, c, in) {
				return v.Clearance{}, Denied
			}
			return c, nil
		}
	}
	return v.Clearance{}, Stale
}
func (x session) load(op string) (delivery, string, error) {
	var d delivery
	var state string
	e := x.row(`select result,state from operation_receipts where id=$1 and actor_ref=$2 and action='case.invite' for update`, op, x.scope.UserID.String()).Scan(&d, &state)
	return d, state, missing(e)
}
func (x session) recheck(op string, sending bool) error {
	d, _, e := x.load(op)
	if e != nil {
		return e
	}
	b := d.Clearance.Subject
	observations, e := x.share(b)
	if e != nil {
		return e
	}
	if !sending {
		return nil
	}
	i, a, e := x.input(b.TicketID)
	if e != nil {
		return e
	}
	if !a.Send || x.Gate == nil {
		return Denied
	}
	c, e := x.Gate.Check(x, x.tx, x.scope, b, observations)
	if e != nil || !valid(c, b) || digest(c) != digest(d.Clearance) {
		return Stale
	}
	_, e = x.disclosure(i, d.Invitation, []v.Clearance{c})
	return e
}

// Claim returns only public fields once. A lost result requires source lookup
// by operation ID. Confirm consumes an authenticated source acknowledgement.
type Public struct {
	Summary, Version string
	Steps            []string
}

func (s Store) Claim(ctx context.Context, sc platform.Scope, op string) (Public, error) {
	var p Public
	e := s.delivery(ctx, sc, op, "", &p)
	if e != nil {
		return Public{}, e
	}
	return p, nil
}
func (s Store) Confirm(ctx context.Context, sc platform.Scope, op, ref string) error {
	if blank(ref) {
		return Invalid
	}
	return s.delivery(ctx, sc, op, ref, nil)
}
func (s Store) delivery(ctx context.Context, sc platform.Scope, op, ref string, p *Public) error {
	return s.with(ctx, sc, func(x session) error {
		d, state, e := x.load(op)
		if e != nil {
			return e
		}
		b := d.Clearance.Subject
		if e = x.group(b.TicketID, ""); e != nil {
			return e
		}
		if e = x.recheck(op, true); e != nil {
			return e
		}
		if p != nil {
			if state != "accepted" {
				return Conflict
			}
			*p = Public{d.Invitation.Summary, d.Invitation.Version, d.Invitation.Steps}
			if e = x.exec(`update operation_receipts set state='reconciling' where id=$1`, op); e != nil {
				return e
			}
			return x.exec(`update outbox_events set attempts=attempts+1,lease_token=lease_token+1 where event_key=$1`, op)
		}
		if state != "reconciling" {
			return Conflict
		}
		if e = x.exec(`update operation_receipts set state='recorded',external_ref=$2,checked_at=clock_timestamp() where id=$1`, op, ref); e != nil {
			return e
		}
		if e = x.exec(`update outbox_events set delivered_at=clock_timestamp() where event_key=$1`, op); e != nil {
			return e
		}
		if e = x.exec(`update tickets set phase='acceptance' where id=$1`, b.TicketID); e != nil {
			return e
		}
		return x.event(b.RunID, "acceptance", b.TicketID, op)
	})
}
func (x session) event(run, stage, reason, op string) error {
	return x.exec(`insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id)
 select $1,$2,$3,$4,coalesce(max(sequence),0)+1,$5,$6,$7,nullif($8,'')::uuid from workflow_events where run_id=$4`, id(), x.scope.OrganizationID, x.scope.WorkspaceID, run, stage, x.scope.UserID.String(), reason, op)
}
