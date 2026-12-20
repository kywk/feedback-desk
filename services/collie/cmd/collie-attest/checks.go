package main

// Mirror resolution's private authorization and release checks. The verification
// seal must match the management API byte for byte. Only coverage issuance
// may omit the prior coverage row (the evidence being issued).

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"collie/internal/platform"
	"collie/internal/resolution"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
)

// Acceptance is immutable plan text. A plain criterion is one item, even
// when it contains punctuation. Shared plans require recipient approval.
type checks struct {
	resolution.Config
	issuingCoverage bool
}

func (c checks) criteria(ctx context.Context, tx pgx.Tx, u v.Subject) ([]string, error) {
	var text string
	err := tx.QueryRow(ctx, `select p.acceptance from repair_plans p join workflow_runs owner on owner.id=p.run_id
 join workflow_runs w on w.id=$2 join policies l on l.id=w.policy_id and l.enabled
 where p.id=$1 and p.digest=$3 and w.version_id=$4 and w.state='running' and w.stopped_at is null
 and l.mode in ('controlled_repair','autonomous_repair') and p.risk<=l.max_risk
 and not exists(select from policies where version>l.version)
 and ($6 or owner.id=w.id or exists(select from evidence where ticket_id=w.ticket_id and revision=w.version_id::text
 and kind='verification.coverage' and visibility='internal' and source_ref=p.id::text and digest=$5 and expires_at>clock_timestamp()))
 for share of l`, u.PlanID, u.RunID, u.PlanDigest, u.VersionID, pin(u), c.issuingCoverage).Scan(&text)
	if err != nil {
		return nil, v.ErrDenied
	}
	var list []string
	if json.Unmarshal([]byte(text), &list) != nil {
		list = []string{text}
	}
	if len(list) == 0 {
		return nil, v.ErrDenied
	}
	return list, nil
}

func rights(ctx context.Context, tx pgx.Tx, u v.Subject) (string, error) {
	rows, err := tx.Query(ctx, `select x.allowed_paths,
 array(select path_pattern from repository_rules where repo_id=r.id and version=x.rule_version and action='read' and effect='allow' and match_rules='{}'),
 r.id::text,r.row_version,g.id::text,g.row_version,c.row_version
 from repair_targets x join repositories r on r.id=x.repo_id
 join connection_grants g on g.id=r.grant_id join connections c on c.id=g.connection_id
 where x.plan_id=$1 and r.mode='remote' and c.kind in ('git','gitlab') and c.enabled and g.revoked_at is null and 'read'=any(g.actions)
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and x.rule_version=(select max(version) from repository_rules where repo_id=r.id)
 and not exists(select from repository_rules where repo_id=r.id and version=x.rule_version and action='read' and effect='deny')
 and exists(select from repair_approvals a join repair_plans p on p.id=x.plan_id join workflow_runs w on w.id=p.run_id
 where a.target_id=x.id and a.ticket_version_id=w.version_id and a.policy_id=w.policy_id and a.plan_digest=p.digest and a.decision='approve')
 order by x.id for share of r,g,c`, u.PlanID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var grants []any
	for rows.Next() {
		var files, patterns []string
		var repo, grant string
		var rv, gv, cv int64
		if err := rows.Scan(&files, &patterns, &repo, &rv, &grant, &gv, &cv); err != nil {
			return "", err
		}
		if len(files) == 0 {
			return "", v.ErrDenied
		}
		for _, file := range files {
			if !covered(patterns, file) {
				return "", v.ErrDenied
			}
		}
		grants = append(grants, []any{repo, rv, grant, gv, cv})
	}
	if rows.Err() != nil {
		return "", rows.Err()
	}
	var n int
	if err := tx.QueryRow(ctx, "select count(*) from repair_targets where plan_id=$1", u.PlanID).Scan(&n); err != nil {
		return "", err
	}
	if n == 0 || n != len(grants) {
		return "", v.ErrDenied
	}
	return pin(grants), nil
}

func (c checks) authorize(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, _ []v.Target) (a v.Access, err error) {
	a.Conditions, err = c.criteria(ctx, tx, u)
	if err != nil {
		return
	}
	grants, err := rights(ctx, tx, u)
	if err != nil {
		return a, err
	}
	var binding string
	var configured bool
	err = tx.QueryRow(ctx, `select jsonb_build_array(b.id,b.row_version,l.row_version,ob.id,ob.row_version,ol.row_version,
 (select jsonb_agg(id order by id) from case_links where case_id=p.case_id and ticket_id in (w.ticket_id,o.ticket_id) and released_at is null))::text,
 e.whippet_grant_id is not null
 from repair_plans p join workflow_runs o on o.id=p.run_id join tickets ot on ot.id=o.ticket_id join source_bindings ob on ob.id=ot.binding_id
 join policies ol on ol.id=o.policy_id and ol.enabled
 join workflow_runs w on w.id=$2 join tickets t on t.id=w.ticket_id join source_bindings b on b.id=t.binding_id join policies l on l.id=w.policy_id
 join environments e on e.id=$3 where p.id=$1 for share of ol,l,b,ob,e`, u.PlanID, u.RunID, u.EnvironmentID).Scan(&binding, &configured)
	if err != nil {
		return
	}
	a.Binding = pin(binding, grants)
	if configured && !c.issuingCoverage {
		return a, v.ErrDenied
	}
	return
}

func covered(patterns []string, file string) bool {
	if !fs.ValidPath(file) || file == "." || strings.ContainsAny(file, "*?[]\\:\x00") {
		return false
	}
	parts := strings.Split(file, "/")
	for _, pattern := range patterns {
		if !fs.ValidPath(pattern) || strings.ContainsAny(pattern, "?[]\\:") {
			continue
		}
		reachable := make([]bool, len(parts)+1)
		reachable[0] = true
		for segment := range strings.SplitSeq(pattern, "/") {
			if segment == "**" {
				for i := range parts {
					reachable[i+1] = reachable[i+1] || reachable[i]
				}
				continue
			}
			for i := len(parts) - 1; i >= 0; i-- {
				match, _ := path.Match(segment, parts[i])
				reachable[i+1] = reachable[i] && match
			}
			reachable[0] = false
		}
		if reachable[len(parts)] {
			return true
		}
	}
	return false
}

// Re-read only a trusted local observer mount. GET never mints evidence.
// An unavailable or changed release yields blocked, not a cached success.
func (c checks) current(ctx context.Context, tx pgx.Tx, u v.Subject) []v.Deployment {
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
func (c checks) validate(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, ds []v.Deployment, runs []v.Run, a v.Attestation) error {
	if len(ds) == 0 || !slices.Equal(ds, c.current(ctx, tx, u)) {
		return v.ErrBlocked
	}
	if len(runs) > 0 {
		return v.ErrDenied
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
