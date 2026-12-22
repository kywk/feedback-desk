package analysisworker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/policy"
	"collie/internal/repository"
	"github.com/jackc/pgx/v5"
)

// Proof is a deployment-pinned read-only inspection, never an agent assertion.
type Proof struct {
	Version, Policy, Repository, Branch, BaseCommit, Risk string
	RuleVersion                                           int64
	Paths                                                 []string
	PermissionChange, Preauthorized                       bool
}

var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func (w *Worker) proof(ctx context.Context, tx pgx.Tx, r analysis.Run, id string) (Proof, bool, error) {
	var p Proof
	if w.cfg.RD == nil {
		return p, false, nil
	}
	pin := w.cfg.RD.Proofs[id]
	if pin == "" {
		return p, false, nil
	}
	var raw string
	err := tx.QueryRow(ctx, `select source_ref from evidence where id::text=$1 and ticket_id=$2 and revision=$3
 and kind='repository_inspection' and digest=$4 and object_id is null and expires_at>clock_timestamp()`, id, r.Job.Ticket, r.InputRevision, pin).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	if fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(raw))) != pin || json.Unmarshal([]byte(raw), &p) != nil || p.Version != r.Job.Version || p.Policy != r.PolicyID || !commitID.MatchString(p.BaseCommit) || strings.Trim(p.BaseCommit, "0") == "" || len(p.Paths) == 0 || !slices.Contains([]string{"R0", "R1", "R2", "R3", "R4"}, p.Risk) {
		return Proof{}, false, nil
	}
	// Require every field, including an explicit PermissionChange=false.
	canonical, err := json.Marshal(p)
	if err != nil || string(canonical) != raw {
		return Proof{}, false, nil
	}
	return p, true, nil
}

func (w *Worker) visible(ctx context.Context, tx pgx.Tx, r analysis.Run, id string) (bool, error) {
	_, ok, err := w.proof(ctx, tx, r, id)
	return ok, err
}

func (w *Worker) evidence(ctx context.Context, tx pgx.Tx, r analysis.Run, repos []string) ([]string, error) {
	refs := []string{}
	for id := range w.cfg.RD.Proofs {
		p, ok, err := w.proof(ctx, tx, r, id)
		if err != nil {
			return nil, err
		}
		if !ok || !slices.Contains(repos, p.Repository) {
			continue
		}
		for _, path := range p.Paths {
			grant, err := repository.Check(ctx, tx, r, p.Repository, w.cfg.RD.Instance, "read", path)
			if err != nil && !errors.Is(err, agent.ErrDenied) {
				return nil, err
			}
			if err != nil || grant.BaseBranch != p.Branch || grant.RuleVersion != p.RuleVersion {
				ok = false
				break
			}
		}
		if ok {
			refs = append(refs, id)
		}
	}
	slices.Sort(refs)
	return refs, nil
}

func (w *Worker) repositories(ctx context.Context, tx pgx.Tx, t agent.Task, references *[]string) (map[string][]string, error) {
	var in struct {
		Repositories []string
		Evidence     []string `json:"evidence_refs"`
	}
	if json.Unmarshal(t.Input, &in) != nil {
		return nil, agent.ErrDenied
	}
	r := analysis.Run{Scope: w.engine.Scope, PolicyID: t.Policy}
	j := &r.Job
	j.ID, j.Owner, j.Version, j.Token, j.Epoch, j.Stage = t.Work, w.owner, t.Version, t.WorkLease, t.WriterEpoch, t.Phase
	err := tx.QueryRow(ctx, `select w.id::text,w.ticket_id::text,v.source_revision,'i'||v.revision,p.version::text
 from work_items j join workflow_runs w on w.id=j.run_id join ticket_versions v on v.id=w.version_id join policies p on p.id=w.policy_id where j.id=$1`, t.Work).Scan(&r.RunID, &j.Ticket, &j.Revision, &r.InputRevision, &r.PolicyRevision)
	if err != nil {
		return nil, err
	}
	tools, err := repository.AnalysisTools(ctx, tx, r, t.Route.Instance, in.Repositories)
	if err != nil {
		return nil, err
	}
	var refs []string
	if t.Route.Pin.Level != "basic" {
		refs, err = w.evidence(ctx, tx, r, in.Repositories)
	}
	if err != nil {
		return nil, err
	}
	if !slices.Equal(refs, in.Evidence) {
		return nil, agent.ErrDenied
	}
	*references = refs
	// Bind every repo into the R6 digest without enabling pathless tool calls.
	for id := range tools {
		tools[id] = nil
	}
	return tools, nil
}

func (w *Worker) inspect(ctx context.Context, tx pgx.Tx, r analysis.Run, t agent.Task, repo string, version int64) (policy.Scope, error) {
	var in, out struct {
		Refs []string `json:"evidence_refs"`
	}
	var scope policy.Scope
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(t.Result, &out) != nil {
		return scope, agent.ErrDenied
	}
	// An omitted citation cannot downgrade the trusted risk or grant a target.
	for _, id := range in.Refs {
		p, ok, err := w.proof(ctx, tx, r, id)
		if err != nil {
			return scope, err
		}
		if !ok || p.Repository != repo || p.RuleVersion != version {
			continue
		}
		if scope.BaseCommit != "" {
			return policy.Scope{}, agent.ErrDenied
		}
		scope = policy.Scope{BaseCommit: p.BaseCommit, Paths: p.Paths, Risk: p.Risk, PermissionChange: p.PermissionChange, Preauthorized: p.Preauthorized, CanModify: slices.Contains(out.Refs, id)}
		for _, path := range p.Paths {
			grant, err := repository.Check(ctx, tx, r, repo, t.Route.Instance, "modify", path)
			if errors.Is(err, agent.ErrDenied) {
				scope.CanModify = false
				continue
			}
			if err != nil {
				return policy.Scope{}, err
			}
			if grant.RuleVersion != version || grant.BaseBranch != p.Branch {
				return policy.Scope{}, agent.ErrDenied
			}
			scope.Risk = max(scope.Risk, fmt.Sprintf("R%d", grant.RiskFloor))
		}
	}
	return scope, nil
}
