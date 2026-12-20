package verification

import (
	"collie/internal/platform"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

type round struct {
	Subject
	ID, Actor, Mode, Seal, DeploymentDigest, State string
	Conditions                                     []string
	ExecutedAt                                     time.Time
	Assessment
	Runs       []Run
	Generation int64
	QAIntent   string
}

func (a snapshot) command() Command {
	return Command{TicketID: a.TicketID, PlanID: a.PlanID, EnvironmentID: a.EnvironmentID}
}
func (e *Engine) guard(ctx context.Context, s platform.Scope, a snapshot, fn func(pgx.Tx) error) error {
	return platform.WithScope(ctx, e.DB, s, func(tx pgx.Tx) error {
		b, err := e.load(ctx, tx, s, a.command())
		if err != nil {
			return err
		}
		if a.Phase != b.Phase || a.seal() != b.seal() {
			return ErrStale
		}
		return fn(tx)
	})
}
func latest(ctx context.Context, tx pgx.Tx, a snapshot) (round, string, error) {
	var r round
	var state string
	var bound bool
	err := tx.QueryRow(ctx, `select o.result,o.state,coalesce(o.result->>'ID'=o.id::text and o.result->>'Actor'=o.actor_ref and o.expected_revision=$5 and o.checked_at is not null,false) from workflow_events w join operation_receipts o on o.id=w.receipt_id
 where w.run_id=$1 and w.stage='verification' and o.action='verification' and o.target_ref=$2
 and o.result->>'PlanID'=$3 and o.result->>'EnvironmentID'=$4 order by w.sequence desc limit 1 for update of o`, a.RunID, a.TicketID, a.PlanID, a.EnvironmentID, a.VersionID).Scan(&r, &state, &bound)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, "", nil
	}
	if err == nil && !bound {
		return round{}, "", ErrBlocked
	}
	return r, state, err
}
func replay(ctx context.Context, tx pgx.Tx, s platform.Scope, c Command) (Receipt, error) {
	var v Receipt
	var d, action string
	err := tx.QueryRow(ctx, `select id::text,target_ref,state,request_digest,action from operation_receipts where actor_ref=$1 and operation_key=$2`, s.UserID.String(), c.IdempotencyKey).Scan(&v.OperationID, &v.ResourceID, &v.State, &d, &action)
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, nil
	}
	if err != nil {
		return Receipt{}, err
	}
	if d != digest(c) || action != "verification" {
		return Receipt{}, ErrKeyConflict
	}
	return v, nil
}

func (e *Engine) Verify(ctx context.Context, s platform.Scope, c Command) (Receipt, error) {
	var a snapshot
	var v Receipt
	if c.Manual != nil && (c.Manual.ExecutedAt.Year() < 1 || c.Manual.ExecutedAt.Year() > 9999 || c.Manual.ExecutedAt.Location() != time.UTC) {
		return v, ErrInvalid
	}
	if strings.TrimSpace(c.IdempotencyKey) == "" || (c.Mode == "manual") != (c.Manual != nil) || c.Mode != "inspect" && c.Mode != "manual" && c.Mode != "whippet" {
		return v, ErrInvalid
	}
	prepare := func(tx pgx.Tx) error {
		var err error
		a, err = e.load(ctx, tx, s, c)
		if err != nil {
			return err
		}
		v, err = replay(ctx, tx, s, c)
		if err != nil || v.OperationID != "" {
			return err
		}
		if a.Phase != "deployment" && a.Phase != "verification" {
			return ErrConflict
		}
		if c.IfMatch == "" {
			return ErrRequired
		}
		if e.ResolutionETag != nil {
			a.ETag, err = e.ResolutionETag(ctx, tx, s, c.TicketID)
			if err != nil {
				return err
			}
		}
		if c.IfMatch != a.ETag {
			return ErrStale
		}
		if c.Mode == "manual" && a.Grant != "" || c.Mode == "whippet" && (a.Grant == "" || e.Whippet == nil || e.QA == nil) {
			return ErrBlocked
		}
		return nil
	}
	if err := platform.WithScope(ctx, e.DB, s, prepare); err != nil || v.OperationID != "" {
		return v, err
	}
	ds, err := e.observe(ctx, s, a)
	if err != nil {
		return Receipt{}, err
	}
	seal := a.seal()
	r := round{Subject: a.Subject, ID: id(), Actor: s.UserID.String(), Mode: c.Mode, Seal: seal, Conditions: a.Conditions, State: "deployed"}
	err = platform.WithScope(ctx, e.DB, s, func(tx pgx.Tx) error {
		if err := prepare(tx); err != nil || v.OperationID != "" {
			return err
		}
		if seal != a.seal() {
			return ErrStale
		}
		_, state, err := latest(ctx, tx, a)
		if err != nil {
			return err
		}
		if state == "accepted" || state == "reconciling" {
			return ErrConflict
		}
		d, ids, err := e.deploy(ctx, tx, s, a, ds, true)
		if err != nil {
			return err
		}
		r.DeploymentDigest = d
		state = "recorded"
		if m := c.Manual; m != nil {
			if m.DeploymentDigest != d || m.ExecutedAt.Location() != time.UTC || m.ExecutedAt.Before(ds[len(ds)-1].DeployedAt) || m.ExecutedAt.After(time.Now()) || !same(a.Conditions, m.Coverage) || !validResult(m.Result) {
				return ErrInvalid
			}
			r.ExecutedAt = m.ExecutedAt
			r.Evidence = m.Evidence
			r.State = m.Result
			if err = e.persist(ctx, tx, s, a, r, ds, ids); err != nil {
				return err
			}
		}
		if c.Mode == "whippet" {
			state = "accepted"
			r.State = "verifying"
			for _, p := range a.Published {
				t := Test{OperationID: id(), GrantID: a.Grant, ProjectRef: a.Project, TestPlanRef: a.Plan, TestRef: p.TestRef, TestVersion: p.TestVersion, DeploymentDigest: d}
				r.Runs = append(r.Runs, Run{Test: t})
				_, err = tx.Exec(ctx, `insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token)
 values($1,$2,$3,$4,'verification.whippet',$5,now(),0,0)`, id(), s.OrganizationID, s.WorkspaceID, t.OperationID, t)
				if err != nil {
					return err
				}
			}
		}
		if c.Mode != "inspect" {
			phase := "verification"
			if r.State == "failed" {
				phase = "analysis"
			}
			if _, err = tx.Exec(ctx, "update tickets set phase=$2 where id=$1", a.TicketID, phase); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result,checked_at)
 values($1,$2,$3,$4,$5,'verification',$6,$7,$8,$9,$10,clock_timestamp())`, r.ID, s.OrganizationID, s.WorkspaceID, r.Actor, c.IdempotencyKey, c.TicketID, digest(c), a.VersionID, state, r)
		if err != nil {
			return err
		}
		if err = event(ctx, tx, r); err != nil {
			return err
		}
		v = Receipt{r.ID, c.TicketID, state}
		return nil
	})
	if err != nil {
		return Receipt{}, err
	}
	if v.OperationID != r.ID || c.Mode != "whippet" {
		return v, nil
	}
	return e.Resume(ctx, s, r.Subject, r.ID)
}
func event(ctx context.Context, tx pgx.Tx, r round) error {
	_, err := tx.Exec(ctx, `insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id)
 select $1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,coalesce(max(sequence),0)+1,'verification',$3,$4,$5 from workflow_events where run_id=$2`, id(), r.RunID, r.Actor, r.State, r.ID)
	return err
}
func validResult(v string) bool { return v == "passed" || v == "failed" || v == "inconclusive" }
