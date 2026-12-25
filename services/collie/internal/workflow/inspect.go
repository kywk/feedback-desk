package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"collie/internal/analysis"
	"collie/internal/analysisworker"
	"collie/internal/policy"
	"collie/internal/repository"
	"collie/internal/ticket"
	"github.com/jackc/pgx/v5"
)

// Pins is a deployment-owned snapshot of RD.Proofs. Evidence rows are
// append-only in V1. Lock the mutable task, attempt and authority rows.
type Pins map[string]string

var commitID = regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$")

func (pins Pins) Reviews() Reviews {
	return Reviews{Inspect: func(ctx context.Context, tx pgx.Tx, r analysis.Run, t analysis.Target) (string, bool, error) {
		return pins.inspect(ctx, tx, r, t, nil)
	}, Visible: pins.visible}
}

func (pins Pins) inspect(ctx context.Context, tx pgx.Tx, r analysis.Run, t analysis.Target, decidedAt *time.Time) (string, bool, error) {
	var task string
	var refs, cited []string
	err := tx.QueryRow(ctx, `select q.id::text,array(select jsonb_array_elements_text(q.input->'evidence_refs')),
 array(select jsonb_array_elements_text((select output->'evidence_refs' from agent_attempts
 where task_id=q.id and state='completed' order by number desc limit 1)))
 from analyses a join agent_tasks q on q.id=a.task_id
 where a.id=(select id from analyses where run_id=$1 and route='analysis' order by created_at desc,id desc limit 1)
 and a.route='analysis' and q.role='rd' and q.state='completed' and q.cancelled_at is null
 and not exists(select from assessments f join assessment_evidence l on l.assessment_id=f.id
 join evidence e on e.id=l.evidence_id where f.analysis_id=a.id and not coalesce(q.input->'evidence_refs' ? e.id::text,false))
 for share of q`, r.RunID).Scan(&task, &refs, &cited)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	// Even the secondary, read-only proofs of an execution must be active.
	paths := func(target analysis.Target, branch string, write bool) (bool, error) {
		if decidedAt != nil {
			return repository.HistoryPaths(ctx, tx, r.RunID, task, target, branch)
		}
		return repository.ReviewPaths(ctx, tx, r.RunID, task, target, branch, write)
	}
	var proof analysisworker.Proof
	for _, id := range refs {
		pin := pins[id]
		if pin == "" {
			return "", false, nil
		}
		var raw string
		err = tx.QueryRow(ctx, `select source_ref from evidence where id::text=$1 and ticket_id=$2 and revision=$3
 and kind='repository_inspection' and digest=$4 and object_id is null
 and ($5::timestamptz is null or created_at <= $5)
 and expires_at > coalesce($5, clock_timestamp())`, id, r.Job.Ticket, r.InputRevision, pin, decidedAt).Scan(&raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		var p analysisworker.Proof
		if fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw))) != pin || json.Unmarshal([]byte(raw), &p) != nil {
			return "", false, nil
		}
		canonical, _ := json.Marshal(p)
		if string(canonical) != raw || p.Version != r.Job.Version || p.Policy != r.PolicyID || !commitID.MatchString(p.BaseCommit) || strings.Trim(p.BaseCommit, "0") == "" || !slices.Contains([]string{"R0", "R1", "R2", "R3", "R4"}, p.Risk) {
			return "", false, nil
		}
		if p.Repository != t.RepositoryID {
			other := analysis.Target{RepositoryID: p.Repository, AllowedPaths: p.Paths, RuleVersion: p.RuleVersion}
			if ok, err := paths(other, p.Branch, false); err != nil || !ok {
				return "", false, err
			}
			continue
		}
		if !slices.Contains(cited, id) || proof.BaseCommit != "" || p.RuleVersion != t.RuleVersion || !slices.Equal(p.Paths, t.AllowedPaths) {
			return "", false, nil
		}
		proof = p
	}
	if proof.BaseCommit == "" {
		return "", false, nil
	}
	ok, err := paths(t, proof.Branch, true)
	return proof.BaseCommit, ok, err
}

func (pins Pins) visible(ctx context.Context, a ticket.AnalysisAccess, h analysis.Approval, repos []string) (bool, error) {
	if !a.Builtin || len(repos) == 0 {
		return false, nil
	}
	// Only persisted decisions may use the original proof lifetime.
	// Approval and execution pass nil and always use the database clock.
	decidedAt, err := time.Parse(time.RFC3339Nano, h.DecidedAt)
	if err != nil {
		return false, nil
	}
	// AnalysisHandler has locked the current reader and source. Rebuild the
	// exact reviewed plan here, never the latest plan for a newer input.
	r := analysis.Run{InputRevision: h.InputRevision, PolicyRevision: h.Review.PolicyRevision}
	r.Job.Ticket = a.Ticket
	p := analysis.Plan{PlanID: h.Review.PlanID, PlanRevision: h.Review.PlanRevision}
	var risk string
	rows, err := a.Tx.Query(ctx, `select w.id::text,w.version_id::text,w.policy_id::text,'R'||p.risk,p.scope,p.strategy,p.verification,p.acceptance,
 x.repo_id::text,x.base_commit,x.allowed_paths,x.rule_version,x.deploy_order
 from repair_plans p join workflow_runs w on w.id=p.run_id join repair_targets x on x.plan_id=p.id
 where p.id=$1 and w.ticket_id=$2 order by x.deploy_order`, p.PlanID, a.Ticket)
	if err != nil {
		return false, err
	}
	p.Targets, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (analysis.Target, error) {
		var t analysis.Target
		err := row.Scan(&r.RunID, &r.Job.Version, &r.PolicyID, &risk, &p.Scope, &p.Strategy, &p.Verification, &p.Acceptance,
			&t.RepositoryID, &t.BaseCommit, &t.AllowedPaths, &t.RuleVersion, &t.DeployOrder)
		return t, err
	})
	if err != nil || len(p.Targets) != len(repos) {
		return false, err
	}
	digest, err := policy.Digest(r, risk, p)
	if err != nil || digest != h.PlanDigest {
		return false, err
	}
	for i, t := range p.Targets {
		if t.RepositoryID != repos[i] {
			return false, nil
		}
		if base, ok, err := pins.inspect(ctx, a.Tx, r, t, &decidedAt); err != nil || !ok || base != t.BaseCommit {
			return false, err
		}
	}
	return true, nil
}
