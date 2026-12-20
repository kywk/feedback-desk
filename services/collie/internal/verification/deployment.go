package verification

import (
	"collie/internal/platform"
	"context"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

func (e *Engine) observe(ctx context.Context, s platform.Scope, a snapshot) ([]Deployment, error) {
	src := e.Sources[a.Source]
	if src == nil {
		return nil, ErrBlocked
	}
	var ds []Deployment
	for _, t := range a.Targets {
		err := e.guard(ctx, s, a, func(tx pgx.Tx) error { return nil })
		if err != nil {
			return nil, err
		}
		d, err := src.Current(ctx, s, a.Subject, t)
		if err != nil {
			return nil, err
		}
		ds = append(ds, d)
	}
	return ds, nil
}

func proof(ctx context.Context, tx pgx.Tx, ticket, p string) error {
	var ok bool
	err := tx.QueryRow(ctx, `select exists(select from evidence e left join objects o on o.id=e.object_id
 where e.id=$1 and e.ticket_id=$2 and (e.expires_at is null or e.expires_at>clock_timestamp())
 and (e.object_id is null or (o.state='available' and o.deleted_at is null and (o.expires_at is null or o.expires_at>clock_timestamp()))))`, p, ticket).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrBlocked
	}
	return nil
}

func (e *Engine) deploy(ctx context.Context, tx pgx.Tx, s platform.Scope, a snapshot, ds []Deployment, write bool) (string, []string, error) {
	if len(ds) != len(a.Targets) {
		return "", nil, ErrBlocked
	}
	last := a.Delivered
	var ids []string
	for i, d := range ds {
		if d.Target != a.Targets[i] || !oid.MatchString(d.CommitRef) || strings.TrimSpace(d.ReleaseRef) == "" || d.DeployedAt.Before(last) || d.DeployedAt.After(time.Now()) || d.ProofID == "" {
			return "", nil, ErrBlocked
		}
		if d.CommitRef != d.Commit && (e.Contains == nil || e.Contains(ctx, tx, s, a.Subject, d) != nil) {
			return "", nil, ErrBlocked
		}
		ds[i].DeployedAt = d.DeployedAt.UTC().Truncate(time.Microsecond)
		last = d.DeployedAt
		if err := proof(ctx, tx, a.TicketID, d.ProofID); err != nil {
			return "", nil, err
		}
		if write {
			_, err := tx.Exec(ctx, `insert into deployments(id,organization_id,workspace_id,repair_id,environment_id,commit_ref,release_ref,deployed_at,proof_id)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9) on conflict do nothing`, id(), s.OrganizationID, s.WorkspaceID, d.RepairID, a.EnvironmentID, d.CommitRef, d.ReleaseRef, d.DeployedAt, d.ProofID)
			if err != nil {
				return "", nil, err
			}
		}
		// V1 stores one immutable release per repair/environment. Its first
		// proof is not authority for another ticket. The recipient's proof
		// was checked above and remains part of Validate and the digest.
		var key string
		err := tx.QueryRow(ctx, `select id::text from deployments where repair_id=$1 and environment_id=$2 and release_ref=$3 and commit_ref=$4 and deployed_at=$5
 and (proof_id=$6 or not exists(select from evidence where id=deployments.proof_id and ticket_id=$7))
 and not exists(select from deployments where repair_id=$1 and environment_id=$2 and deployed_at>=$5 and release_ref<>$3)`, d.RepairID, a.EnvironmentID, d.ReleaseRef, d.CommitRef, d.DeployedAt, d.ProofID, a.TicketID).Scan(&key)
		if err != nil {
			return "", nil, ErrBlocked
		}
		ids = append(ids, key)
	}
	if err := e.Validate(ctx, tx, s, a.Subject, ds, nil, Attestation{}); err != nil {
		return "", nil, err
	}
	return digest([]any{a.PlanID, a.PlanDigest, a.EnvironmentID, a.Config, a.Source, ds}), ids, nil
}

// Observe obtains fresh data before the caller locks its resolution or invitation transaction.
func (e *Engine) Observe(ctx context.Context, s platform.Scope, u Subject) ([]Deployment, error) {
	var a snapshot
	err := platform.WithScope(ctx, e.DB, s, func(tx pgx.Tx) error {
		var err error
		a, err = e.load(ctx, tx, s, Command{TicketID: u.TicketID, PlanID: u.PlanID, EnvironmentID: u.EnvironmentID})
		return err
	})
	if err != nil {
		return nil, err
	}
	if a.Subject != u {
		return nil, ErrStale
	}
	return e.observe(ctx, s, a)
}
