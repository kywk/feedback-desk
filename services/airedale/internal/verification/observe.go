package verification

import (
	"context"
	"errors"

	"airedale/internal/delivery"
	"airedale/internal/git"
	"github.com/jackc/pgx/v5"
)

func observe(ctx context.Context, tx pgx.Tx, s Scope) ([]Target, error) {
	inputs, err := delivery.Load(ctx, tx, s.PlanID)
	if err != nil || len(inputs) != len(s.RepositoryIDs) {
		return nil, ErrBlocked
	}
	gate := func(ctx context.Context, action string) error {
		if action != "read" {
			return ErrDenied
		}
		return s.authorize(ctx)
	}
	targets := make([]Target, len(inputs))
	for i, in := range inputs {
		if in.PlanID != s.PlanID || in.Scope.OrganizationID != s.OrganizationID || in.Scope.WorkspaceID != s.WorkspaceID ||
			in.Scope.TicketID != s.TicketID || in.Scope.InputRevision != s.InputRevision ||
			in.Target.RepositoryID != s.RepositoryIDs[i] || in.Target.DeployOrder != i+1 {
			return nil, ErrStale
		}
		var intent git.Intent
		var mr string
		err = tx.QueryRow(ctx, `SELECT branch,head_commit,request_digest,mr_ref FROM repair_deliveries
 WHERE organization_id=$1 AND workspace_id=$2 AND ticket_id=$3 AND plan_id=$4
 AND repository_id=$5 AND id=$6 AND deploy_order=$7 AND base_commit=$8 AND state='open' FOR SHARE`,
			s.OrganizationID, s.WorkspaceID, s.TicketID, s.PlanID, in.Target.RepositoryID, in.OperationID, i+1, in.Target.BaseCommit).
			Scan(&intent.Branch, &intent.HeadCommit, &intent.RequestDigest, &mr)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrBlocked
		}
		if err != nil {
			return nil, err
		}
		d, err := git.Resume(ctx, in, intent, gate)
		if err != nil {
			return nil, ErrBlocked
		}
		o, err := d.Observe(ctx, mr)
		if err != nil {
			return nil, ErrBlocked
		}
		targets[i] = Target{RepositoryID: in.Target.RepositoryID, EnvironmentID: o.EnvironmentID, HeadCommit: intent.HeadCommit,
			MergedCommit: o.MergedCommit, DeployedCommit: o.DeployedCommit, DeployedAt: o.DeployedAt.UTC()}
	}
	return targets, nil
}
