// Package verification records observed deployments and independently attested tests.
// Callers hold the ticket lock and persist their operation receipt in the same transaction.
package verification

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

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalid = errors.New("invalid verification")
	ErrBlocked = errors.New("verification unavailable")
	ErrStale   = errors.New("verification changed")
	ErrDenied  = errors.New("verification denied")
	uuid       = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	digest     = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	commit     = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")
)

type Scope struct {
	OrganizationID, WorkspaceID, TicketID string
	PlanID, EnvironmentID, ActorID        string
	InputRevision                         string
	RepositoryIDs                         []string
	Authorize                             func(context.Context) error
}

type Request struct {
	Mode   string  `json:"mode"`
	Manual *Manual `json:"manual,omitempty"`
}

type Manual struct {
	DeploymentDigest string   `json:"deploymentDigest"`
	ExecutedAt       string   `json:"executedAt"`
	ProofID          string   `json:"proofId"`
	Result           string   `json:"result"`
	Coverage         []string `json:"coverage"`
}

type Check struct {
	PlanID           string `json:"planId"`
	EnvironmentID    string `json:"environmentId"`
	State            string `json:"state"`
	DeploymentDigest string `json:"deploymentDigest"`
	EvidenceDigest   string `json:"evidenceDigest,omitempty"`
}

type Target struct {
	RepositoryID   string    `json:"repositoryId"`
	EnvironmentID  string    `json:"environmentId"`
	HeadCommit     string    `json:"headCommit"`
	MergedCommit   string    `json:"mergedCommit"`
	DeployedCommit string    `json:"deployedCommit"`
	DeployedAt     time.Time `json:"deployedAt"`
}

type snapshot struct {
	InspectionID  string       `json:"inspectionId"`
	InputRevision string       `json:"inputRevision"`
	Targets       []Target     `json:"targets"`
	Grant         string       `json:"grant,omitempty"`
	Proof         *attestation `json:"proof,omitempty"`
}

func hash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

func (snap snapshot) version(s Scope) string {
	snap.Proof = nil
	return hash([]any{s.OrganizationID, s.WorkspaceID, s.TicketID, s.PlanID, s.EnvironmentID, snap})
}

func (s Scope) authorize(ctx context.Context) error {
	if ctx.Err() != nil || s.Authorize == nil {
		return ErrDenied
	}
	return s.Authorize(ctx)
}

func validateTargets(s Scope, targets []Target, now time.Time) error {
	if len(targets) == 0 || len(targets) != len(s.RepositoryIDs) {
		return ErrBlocked
	}
	seen := map[string]bool{}
	for i, t := range targets {
		if !uuid.MatchString(t.RepositoryID) || seen[t.RepositoryID] || t.RepositoryID != s.RepositoryIDs[i] || t.EnvironmentID != s.EnvironmentID ||
			!commit.MatchString(t.HeadCommit) || !commit.MatchString(t.MergedCommit) || len(t.HeadCommit) != len(t.MergedCommit) ||
			strings.Trim(t.HeadCommit, "0") == "" || strings.Trim(t.MergedCommit, "0") == "" || t.MergedCommit != t.DeployedCommit ||
			t.DeployedAt.IsZero() || t.DeployedAt.After(now) {
			return ErrBlocked
		}
		seen[t.RepositoryID] = true
	}
	return nil
}

func current(ctx context.Context, tx pgx.Tx, s Scope) (snapshot, error) {
	for _, id := range []string{s.OrganizationID, s.WorkspaceID, s.TicketID, s.PlanID, s.EnvironmentID, s.ActorID} {
		if !uuid.MatchString(id) {
			return snapshot{}, ErrInvalid
		}
	}
	if strings.TrimSpace(s.InputRevision) == "" || len(s.RepositoryIDs) == 0 {
		return snapshot{}, ErrBlocked
	}
	if err := s.authorize(ctx); err != nil {
		return snapshot{}, err
	}
	targets, err := observe(ctx, tx, s)
	if err != nil {
		return snapshot{}, err
	}
	if err := validateTargets(s, targets, time.Now()); err != nil {
		return snapshot{}, err
	}
	grant, err := whippetGrant(ctx, tx, s)
	if err != nil {
		return snapshot{}, err
	}
	return snapshot{InputRevision: s.InputRevision, Targets: targets, Grant: grant}, nil
}

type record struct {
	Check
	id, actor, mode, proofID string
	created                  time.Time
	snap                     snapshot
}

func latest(ctx context.Context, tx pgx.Tx, s Scope) (record, error) {
	var r record
	err := tx.QueryRow(ctx, `SELECT id::text,actor_id::text,mode,state,deployment_digest,
 coalesce(evidence_digest,''),coalesce(proof_id::text,''),snapshot,created_at
 FROM repair_verifications WHERE organization_id=$1 AND workspace_id=$2 AND ticket_id=$3
 AND plan_id=$4 AND environment_id=$5 ORDER BY created_at DESC,id DESC LIMIT 1`,
		s.OrganizationID, s.WorkspaceID, s.TicketID, s.PlanID, s.EnvironmentID).Scan(&r.id, &r.actor, &r.mode, &r.State, &r.DeploymentDigest, &r.EvidenceDigest, &r.proofID, &r.snap, &r.created)
	if errors.Is(err, pgx.ErrNoRows) {
		return record{}, ErrBlocked
	}
	return r, err
}

// Only the latest unconsumed inspection can accept one terminal verdict.
func (prev record) attest(s Scope, r Request, snap snapshot) (*attestation, error) {
	if prev.mode != "inspect" || prev.State != "deployed" {
		return nil, ErrBlocked
	}
	snap.InspectionID = prev.id
	version := snap.version(s)
	if version != prev.DeploymentDigest || r.Manual != nil && r.Manual.DeploymentDigest != version {
		return nil, ErrStale
	}
	proof, err := readProof(version, r.Mode, s.ActorID, snap.Grant, prev.created)
	if err != nil {
		return nil, err
	}
	if r.Manual != nil && !r.Manual.matches(proof.Manual) {
		return nil, ErrBlocked
	}
	return proof, nil
}

func Record(ctx context.Context, tx pgx.Tx, s Scope, r Request) (Check, error) {
	if !slices.Contains([]string{"inspect", "manual", "whippet"}, r.Mode) || (r.Mode == "manual") != (r.Manual != nil) || r.Manual != nil && !r.Manual.valid() {
		return Check{}, ErrInvalid
	}
	snap, err := current(ctx, tx, s)
	if err != nil {
		return Check{}, err
	}
	id := platform.NewID().String()
	c := Check{PlanID: s.PlanID, EnvironmentID: s.EnvironmentID, State: "deployed"}
	var proofID string
	if r.Mode == "inspect" {
		snap.InspectionID = id
		c.DeploymentDigest = snap.version(s)
	} else {
		prev, err := latest(ctx, tx, s)
		if err != nil {
			return Check{}, err
		}
		proof, err := prev.attest(s, r, snap)
		if err != nil {
			return Check{}, err
		}
		snap.InspectionID = prev.id
		c.DeploymentDigest = proof.DeploymentDigest
		snap.Proof = proof
		proofID = proof.ProofID
		c.State = proof.Result
		c.EvidenceDigest = hash(proof)
	}
	if err := s.authorize(ctx); err != nil {
		return Check{}, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO repair_verifications
 (organization_id,workspace_id,ticket_id,plan_id,environment_id,id,actor_id,mode,state,deployment_digest,evidence_digest,proof_id,snapshot)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,''),nullif($12,'')::uuid,$13)
 ON CONFLICT DO NOTHING`, s.OrganizationID, s.WorkspaceID, s.TicketID, s.PlanID, s.EnvironmentID, id, s.ActorID, r.Mode, c.State, c.DeploymentDigest, c.EvidenceDigest, proofID, snap)
	if err != nil {
		return Check{}, err
	}
	if tag.RowsAffected() != 1 {
		return Check{}, ErrBlocked
	}
	if c.State != "passed" {
		c.EvidenceDigest = ""
	}
	return c, nil
}

// Gate re-observes all repositories and re-reads the original immutable receipt
// before an invitation. A newer inspection supersedes every earlier result.
func Gate(ctx context.Context, tx pgx.Tx, s Scope, evidenceDigest, version string) error {
	if !digest.MatchString(evidenceDigest) || !digest.MatchString(version) {
		return ErrInvalid
	}
	snap, err := current(ctx, tx, s)
	if err != nil {
		return err
	}
	last, err := latest(ctx, tx, s)
	if err != nil {
		return err
	}
	return last.allow(ctx, s, snap, evidenceDigest, version)
}

func (last record) allow(ctx context.Context, s Scope, snap snapshot, evidenceDigest, version string) error {
	if last.State != "passed" || last.snap.Proof == nil {
		return ErrBlocked
	}
	snap.InspectionID = last.snap.InspectionID
	if version != last.DeploymentDigest || version != snap.version(s) || version != last.snap.version(s) || evidenceDigest != last.EvidenceDigest || evidenceDigest != hash(last.snap.Proof) {
		return ErrStale
	}
	proof, err := readProof(version, last.mode, last.actor, snap.Grant, time.Time{})
	if err != nil {
		return err
	}
	if proof.Result != "passed" || proof.ProofID != last.proofID || hash(proof) != evidenceDigest {
		return ErrStale
	}
	return s.authorize(ctx)
}
