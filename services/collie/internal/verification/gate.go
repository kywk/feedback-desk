package verification

import (
	"collie/internal/platform"
	"context"
	"github.com/jackc/pgx/v5"
)

func (e *Engine) persist(ctx context.Context, tx pgx.Tx, s platform.Scope, a snapshot, r round, ds []Deployment, ids []string) error {
	if err := proof(ctx, tx, a.TicketID, r.ProofID); err != nil {
		return err
	}
	if err := e.Validate(ctx, tx, s, a.Subject, ds, r.Runs, Attestation{r.Evidence, r.Actor, r.ExecutedAt}); err != nil {
		return err
	}
	refs, who := r.refs()
	for _, key := range ids {
		for _, ref := range refs {
			_, err := tx.Exec(ctx, `insert into verifications(id,organization_id,workspace_id,deployment_id,kind,external_run_ref,verifier_ref,result,coverage,proof_id)
 values($1,$2,$3,$4,$5,nullif($6,''),$7,$8,$9,$10)`, id(), s.OrganizationID, s.WorkspaceID, key, r.Mode, ref, who, r.State, r, r.ProofID)
			if err != nil {
				return err
			}
		}
	}
	return nil
}
func (r round) refs() ([]string, string) {
	if r.Mode == "manual" {
		return []string{""}, r.Actor
	}
	var refs []string
	for _, run := range r.Runs {
		refs = append(refs, run.RunRef)
	}
	return refs, r.TaskID
}

// Status is also the read path for resolution. Call with freshly observed deployments.
func (e *Engine) Status(ctx context.Context, tx pgx.Tx, s platform.Scope, u Subject, ds []Deployment) (string, Clearance, error) {
	var empty Clearance
	a, err := e.load(ctx, tx, s, Command{TicketID: u.TicketID, PlanID: u.PlanID, EnvironmentID: u.EnvironmentID})
	if err != nil {
		return "blocked", empty, err
	}
	if u != a.Subject {
		return "blocked", empty, ErrStale
	}
	d, ids, err := e.deploy(ctx, tx, s, a, ds, false)
	if err != nil {
		return "blocked", empty, err
	}
	r, state, err := latest(ctx, tx, a)
	if err != nil {
		return "blocked", empty, err
	}
	if r.Subject != u || r.Seal != a.seal() || r.DeploymentDigest != d {
		return "blocked", empty, ErrBlocked
	}
	v := Clearance{Subject: u, DeploymentDigest: d}
	if state != "recorded" {
		return "verifying", v, nil
	}
	if r.State != "passed" {
		return r.State, v, nil
	}
	if (a.Phase != "verification" && a.Phase != "acceptance") || r.Result != "passed" || !same(r.Coverage, a.Conditions) || proof(ctx, tx, u.TicketID, r.ProofID) != nil {
		return "blocked", empty, ErrBlocked
	}
	if err = e.Validate(ctx, tx, s, u, ds, r.Runs, Attestation{r.Evidence, r.Actor, r.ExecutedAt}); err != nil {
		return "blocked", empty, err
	}
	if a.Grant != "" {
		if r.Mode != "whippet" || checkQA(ctx, tx, a, r) != nil {
			return "blocked", empty, ErrBlocked
		}
	} else if r.Mode != "manual" || len(r.Runs) != 0 || r.TaskID != "" || r.ExecutedAt.Before(ds[len(ds)-1].DeployedAt) {
		return "blocked", empty, ErrBlocked
	}
	refs, who := r.refs()
	for _, key := range ids {
		for _, ref := range refs {
			var vid string
			err = tx.QueryRow(ctx, `select id::text from verifications where deployment_id=$1 and kind=$2 and coalesce(external_run_ref,'')=$3
 and verifier_ref=$4 and result='passed' and coverage=$5 and proof_id=$6`, key, r.Mode, ref, who, r, r.ProofID).Scan(&vid)
			if err != nil {
				return "blocked", empty, err
			}
			v.VerificationIDs = append(v.VerificationIDs, vid)
		}
	}
	v.EvidenceDigest = digest([]any{r, v.VerificationIDs})
	return "passed", v, nil
}
func (e *Engine) Check(ctx context.Context, tx pgx.Tx, s platform.Scope, u Subject, ds []Deployment) (Clearance, error) {
	state, v, err := e.Status(ctx, tx, s, u, ds)
	if err != nil {
		return Clearance{}, err
	}
	if state != "passed" || v.EvidenceDigest == "" {
		return Clearance{}, ErrBlocked
	}
	return v, nil
}
