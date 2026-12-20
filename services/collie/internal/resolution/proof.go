package resolution

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"time"

	"collie/internal/cases"
	"collie/internal/platform"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
)

// Re-read only a trusted local observer mount. GET never mints evidence.
// An unavailable or changed release yields blocked, not a cached success.
func (c Config) current(ctx context.Context, tx pgx.Tx, u v.Subject) []v.Deployment {
	var source string
	var version int64
	var now time.Time
	if tx.QueryRow(ctx, "select deployment_source,row_version,clock_timestamp() from environments where id=$1 for share", u.EnvironmentID).Scan(&source, &version, &now) != nil || c.Sources[source] == nil {
		return nil
	}
	f, err := c.Sources[source].Open(u.EnvironmentID + ".json")
	if err != nil {
		return nil
	}
	defer f.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	var r proof.Release
	if err != nil || len(data) > limit || json.Unmarshal(data, &r) != nil {
		return nil
	}
	b, err := json.Marshal(r)
	if err != nil || !bytes.Equal(bytes.TrimSpace(data), b) || r.Kind != "deployed" || r.EnvironmentID != u.EnvironmentID || r.EnvironmentVersion != version || r.Source != source || r.ObservedAt.After(now) || now.Sub(r.ObservedAt) > time.Minute {
		return nil
	}
	observed := r.ObservedAt
	r.ObservedAt = time.Time{}
	// Match verificationproof.Current's per-recipient source reference.
	// Select the latest record before checking expiry so an invalid
	// replacement cannot expose an earlier approval.
	refs := make(map[string]string, len(r.Components))
	for _, item := range r.Components {
		refs[item.RepositoryID] = pin(u, source, version, item.RepositoryID, r.ReleaseRef)
	}
	rows, err := tx.Query(ctx, `select x.repo_id::text,h.id::text,h.receipt_id::text,h.commit_ref,h.mr_ref,p.id::text,p.digest,d.deployed_at
 from repair_targets x join repair_tasks h on h.target_id=x.id and h.state='completed'
 join deployments d on d.repair_id=h.id and d.environment_id=$2 and d.release_ref=$3 and d.commit_ref=h.commit_ref
 join lateral (select id,digest,visibility,expires_at from evidence
 where ticket_id=$4 and kind='deployment' and revision=$5 and source_ref=($6::jsonb ->> x.repo_id::text)
 order by created_at desc,id desc limit 1) p on p.visibility='internal' and p.expires_at>clock_timestamp()
 where x.plan_id=$1 order by x.deploy_order,x.id`, u.PlanID, u.EnvironmentID, r.ReleaseRef, u.TicketID, u.VersionID, refs)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ds []v.Deployment
	for rows.Next() {
		var d v.Deployment
		var digest string
		if rows.Scan(&d.RepositoryID, &d.RepairID, &d.ReceiptID, &d.Commit, &d.MRRef, &d.ProofID, &digest, &d.DeployedAt) != nil || len(ds) >= len(r.Components) {
			return nil
		}
		item := r.Components[len(ds)]
		if item.RepositoryID != d.RepositoryID || item.CommitRef != d.Commit || !item.DeployedAt.Equal(d.DeployedAt) || item.DeployedAt.After(observed) || digest != pin(u, d.Target, r) {
			return nil
		}
		d.CommitRef = d.Commit
		d.ReleaseRef = r.ReleaseRef
		d.DeployedAt = d.DeployedAt.UTC()
		ds = append(ds, d)
	}
	if rows.Err() != nil || len(ds) != len(r.Components) {
		return nil
	}
	return ds
}
func (c Config) observe(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject) ([]v.Deployment, bool) {
	if _, err := c.authorize(ctx, tx, s, u, nil); err != nil {
		return nil, false
	}
	return c.current(ctx, tx, u), true
}

func (c Config) validate(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, ds []v.Deployment, runs []v.Run, a v.Attestation) error {
	if len(ds) == 0 || !slices.Equal(ds, c.current(ctx, tx, u)) {
		return v.ErrBlocked
	}
	if len(runs) > 0 {
		if c.ValidateRuns == nil {
			return v.ErrDenied
		}
		return c.ValidateRuns(ctx, tx, s, u, runs, a)
	}
	if a.ProofID == "" {
		return nil
	}
	var ok bool
	if tx.QueryRow(ctx, `select true from evidence where id=$1 and ticket_id=$2 and revision=$3 and kind='verification.manual' and source_ref=$4 and digest=$5 and visibility='internal' and expires_at>clock_timestamp()`, a.ProofID, u.TicketID, u.VersionID, a.Actor, pin(u, ds, a.Actor, a.ExecutedAt, a.Result, a.Coverage)).Scan(&ok) != nil {
		return v.ErrDenied
	}
	return nil
}
func approved(ctx context.Context, tx pgx.Tx, s platform.Scope, b v.Clearance, in cases.Invitation) bool {
	var ok bool
	return tx.QueryRow(ctx, `select true from evidence where ticket_id=$1 and revision=$2 and kind='case.invitation' and source_ref=$3 and digest=$4 and visibility='public' and expires_at>clock_timestamp()`, b.TicketID, b.VersionID, b.EvidenceDigest, pin(b.Subject, b.EvidenceDigest, in.Summary, in.Version, in.Steps)).Scan(&ok) == nil
}
