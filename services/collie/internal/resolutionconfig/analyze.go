package resolutionconfig

import (
	"context"
	"os"
	"time"

	"collie/internal/cases"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// ComparisonFromEnv loads only the local verifier. The analysis process
// needs neither Whippet credentials nor a deployment observation client.
func ComparisonFromEnv() (func(context.Context, pgx.Tx, platform.Scope, cases.Comparison) bool, error) {
	if os.Getenv("COLLIE_RESOLUTION_DIR") == "" && os.Getenv("COLLIE_RESOLUTION_VERIFY_KEY") == "" {
		return nil, nil
	}
	p, err := fromPolicy(nil, nil)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx pgx.Tx, s platform.Scope, c cases.Comparison) bool {
		return p.service(ctx, tx, s) && p.analyze(ctx, tx, s, c)
	}, nil
}

type analysisGrant struct {
	Source, Policy, Definition, Provider, Target, Endpoint string
	PolicyVersion, ProviderVersion                         int64
}

func (p policy) analyze(ctx context.Context, tx pgx.Tx, s platform.Scope, c cases.Comparison) bool {
	if c.NewInput == "" || c.NewInput == c.PreviousInput || c.PlanDigest == "" || c.DeploymentDigest == "" || c.PublicVersion == "" || c.EvidenceDigest == "" || len(c.VerificationIDs) == 0 || c.Decision != "unresolved" && c.Decision != "resolved" {
		return false
	}
	// NewVersionID is minted inside the caller's transaction. Sign the input
	// digest and source revision, then verify the generated ID under lock.
	signed := c
	signed.NewVersionID = ""
	a, err := read[analysisGrant](p, time.Now(), "analyze", s, signed)
	if err != nil || a.Source == "" || a.Source != sourcePin(ctx, tx, s, c.TicketID) {
		return false
	}
	var ok bool
	err = tx.QueryRow(ctx, `select true from tickets t join ticket_versions n on n.ticket_id=t.id and n.revision=t.current_revision
 join workflow_runs f on f.ticket_id=t.id join ticket_versions b on b.id=f.version_id
 join policies l on l.enabled and l.mode<>'observe'
 join role_routes r on r.enabled and r.role='pm'
 join agent_definitions d on d.id=r.definition_id and d.role='pm'
 join ai_providers p on p.id=d.provider_id and p.enabled
 join connection_grants g on g.id=p.grant_id and g.revoked_at is null and 'invoke'=any(g.actions)
 join connections x on x.id=g.connection_id and x.enabled
 where t.id=$1 and t.control='active' and t.closed_at is null and n.id=$2 and n.input_digest=$3
 and f.id=$4 and b.input_digest=$5 and b.revision<n.revision
 and l.id=$6 and l.row_version=$7 and not exists(select from policies where version>l.version)
 and d.id=$8 and p.id=$9 and p.row_version=$10 and d.target=$11 and g.resource_ref=d.target and x.endpoint=$12
 and (x.private_workspace_id is null or x.private_workspace_id=t.workspace_id)
 and ((p.kind='external' and x.kind in ('mcp','bridge') and p.endpoint_mode=x.kind and exists(select from agent_instances where definition_id=d.id and revoked_at is null and credential_hash is not null))
 or (p.kind='managed' and p.endpoint_mode in ('responses','chat_completions') and x.kind='llm' or p.kind='corgi' and p.endpoint_mode='a2a_1.0' and x.kind='corgi') and x.secret_id is not null)
 and not exists(select from role_routes where enabled and role='pm' and priority<r.priority)
 and (select count(*) from verifications v join evidence e on e.id=v.proof_id
 where v.id::text=any($13::text[]) and v.result='passed' and e.ticket_id=t.id and e.revision=b.id::text
 and e.visibility='internal' and e.expires_at>clock_timestamp() and v.coverage->>'RunID'=f.id::text
 and v.coverage->>'PlanDigest'=$14 and v.coverage->>'DeploymentDigest'=$15)=cardinality($13::text[])
 for share of t,f,l,r,p,g,x`, c.TicketID, c.NewVersionID, c.NewInput, c.PreviousRunID, c.PreviousInput, a.Policy, a.PolicyVersion, a.Definition, a.Provider, a.ProviderVersion, a.Target, a.Endpoint, c.VerificationIDs, c.PlanDigest, c.DeploymentDigest).Scan(&ok)
	return err == nil && ok
}
