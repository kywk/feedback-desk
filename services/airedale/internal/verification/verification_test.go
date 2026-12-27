package verification

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"airedale/internal/platform"
)

func id() string { return platform.NewID().String() }

func fixture() (Scope, snapshot) {
	s := Scope{OrganizationID: id(), WorkspaceID: id(), TicketID: id(), PlanID: id(), EnvironmentID: id(), ActorID: id(), InputRevision: "r1", RepositoryIDs: []string{id(), id()}, Authorize: func(context.Context) error { return nil }}
	snap := snapshot{InspectionID: id(), InputRevision: s.InputRevision}
	for i, n := range []int{40, 64} {
		sha := strings.Repeat("a", n)
		snap.Targets = append(snap.Targets, Target{s.RepositoryIDs[i], s.EnvironmentID, strings.Repeat("b", n), sha, sha, time.Now().UTC().Add(-time.Minute)})
	}
	return s, snap
}

func TestEveryRepositoryRequired(t *testing.T) {
	s, snap := fixture()
	now := time.Now()
	if err := validateTargets(s, snap.Targets, now); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Target){
		func(x *Target) { x.RepositoryID = s.RepositoryIDs[0] },
		func(x *Target) { x.EnvironmentID = id() },
		func(x *Target) { x.DeployedAt = now.Add(time.Minute) },
		func(x *Target) { x.DeployedAt = time.Time{} },
		func(x *Target) { x.DeployedCommit = x.HeadCommit },
		func(x *Target) { x.MergedCommit = ""; x.DeployedCommit = "" },
		func(x *Target) { x.HeadCommit = "abc" },
	} {
		targets := slices.Clone(snap.Targets)
		change(&targets[1])
		if validateTargets(s, targets, now) == nil {
			t.Fatal("accepted invalid deployment")
		}
	}
	if validateTargets(s, snap.Targets[:1], now) == nil {
		t.Fatal("missing repository")
	}
}

func receipt(t *testing.T, mode string) (Scope, snapshot, record, string) {
	t.Helper()
	s, snap := fixture()
	p := &attestation{Mode: mode, ActorID: s.ActorID, ArtifactDigest: hash("artifact")}
	if mode == "whippet" {
		snap.Grant = hash("current grant")
		p.RunID, p.TestVersion, p.QAID = id(), id(), id()
	}
	v := snap.version(s)
	p.Manual = Manual{DeploymentDigest: v, ProofID: id(), ExecutedAt: time.Now().UTC().Format(time.RFC3339Nano), Coverage: []string{"synthetic"}, Result: "passed"}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_VERIFICATION_ROOT", dir)
	path := filepath.Join(dir, v[7:]+".json")
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0400); err != nil {
		t.Fatal(err)
	}
	saved := snap
	saved.Targets = slices.Clone(snap.Targets)
	saved.Proof = p
	r := record{Check: Check{State: "passed", DeploymentDigest: v, EvidenceDigest: hash(p)}, actor: s.ActorID, mode: mode, proofID: p.ProofID, snap: saved}
	return s, snap, r, path
}

func TestGateRechecks(t *testing.T) {
	for _, mode := range []string{"manual", "whippet"} {
		t.Run(mode, func(t *testing.T) {
			s, snap, r, path := receipt(t, mode)
			gate := func() error { return r.allow(t.Context(), s, snap, r.EvidenceDigest, r.DeploymentDigest) }
			if err := gate(); err != nil {
				t.Fatal(err)
			}
			if r.allow(t.Context(), s, snap, hash("another proof"), r.DeploymentDigest) == nil || r.allow(t.Context(), s, snap, r.EvidenceDigest, hash("another deployment")) == nil {
				t.Fatal("borrowed evidence")
			}
			for _, state := range []string{"deployed", "failed", "inconclusive"} {
				r.State = state
				if gate() == nil {
					t.Fatal(state)
				}
			}
			r.State = "passed"
			s.Authorize = func(context.Context) error { return ErrDenied }
			if !errors.Is(gate(), ErrDenied) {
				t.Fatal("revocation")
			}
			s.Authorize = func(context.Context) error { return nil }
			snap.Targets[1].DeployedAt = snap.Targets[1].DeployedAt.Add(time.Second)
			if !errors.Is(gate(), ErrStale) {
				t.Fatal("redeployment")
			}
			snap.Targets[1] = r.snap.Targets[1]
			for _, field := range []*string{&s.TicketID, &s.PlanID, &s.WorkspaceID, &s.EnvironmentID, &snap.Grant, &snap.InputRevision} {
				old := *field
				*field = id()
				if gate() == nil {
					t.Fatal("scope drift")
				}
				*field = old
			}
			if err := os.Chmod(path, 0600); err != nil {
				t.Fatal(err)
			}
			if gate() == nil {
				t.Fatal("mutable proof")
			}
		})
	}
}

func TestAttestationBinding(t *testing.T) {
	s, snap, r, path := receipt(t, "whippet")
	read := func(actor, grant string, since time.Time) error {
		_, err := readProof(r.DeploymentDigest, r.mode, actor, grant, since)
		return err
	}
	if read(id(), snap.Grant, time.Time{}) == nil || read(s.ActorID, "", time.Time{}) == nil || read(s.ActorID, snap.Grant, time.Now().Add(time.Minute)) == nil {
		t.Fatal("wrong actor, grant or execution time")
	}
	if _, err := readProof(r.DeploymentDigest, "manual", s.ActorID, snap.Grant, time.Time{}); !errors.Is(err, ErrDenied) {
		t.Fatal("manual fallback")
	}
	p := *r.snap.Proof
	p.QAID = ""
	b, _ := json.Marshal(p)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0400); err != nil {
		t.Fatal(err)
	}
	if read(s.ActorID, snap.Grant, time.Time{}) == nil {
		t.Fatal("missing QA")
	}
	if err := os.Rename(path, path+".other"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".other", path); err != nil {
		t.Fatal(err)
	}
	if read(s.ActorID, snap.Grant, time.Time{}) == nil {
		t.Fatal("symlink")
	}
}

func TestManualRequiresExactReceipt(t *testing.T) {
	_, _, r, _ := receipt(t, "manual")
	m := r.snap.Proof.Manual
	if !m.valid() || !m.matches(m) {
		t.Fatal("manual")
	}
	m.Result = "failed"
	if !m.valid() || m.matches(r.snap.Proof.Manual) {
		t.Fatal("altered outcome")
	}
	for _, items := range [][]string{nil, {" "}, {"case", "case"}} {
		m.Coverage = items
		if m.valid() {
			t.Fatal("invalid coverage")
		}
	}
}

func TestOneResultPerInspection(t *testing.T) {
	s, snap, done, _ := receipt(t, "manual")
	req := Request{Mode: "manual", Manual: &done.snap.Proof.Manual}
	inspection := record{id: snap.InspectionID, mode: "inspect", Check: Check{State: "deployed", DeploymentDigest: done.DeploymentDigest}}
	if _, err := inspection.attest(s, req, snap); err != nil {
		t.Fatal(err)
	}
	if _, err := done.attest(s, req, snap); !errors.Is(err, ErrBlocked) {
		t.Fatal("reused terminal verdict")
	}
	inspection.id = id()
	if _, err := inspection.attest(s, req, snap); !errors.Is(err, ErrStale) {
		t.Fatal("reused previous inspection")
	}
}

func TestReceiptReplacement(t *testing.T) {
	s, snap, r, path := receipt(t, "manual")
	p := *r.snap.Proof
	p.ArtifactDigest = hash("different artifact")
	b, _ := json.Marshal(p)
	for _, data := range [][]byte{b, append([]byte(`{"result":"failed",`), b[1:]...)} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0400); err != nil {
			t.Fatal(err)
		}
		if err := r.allow(t.Context(), s, snap, r.EvidenceDigest, r.DeploymentDigest); err == nil {
			t.Fatal("replaced receipt")
		}
	}
	if _, err := readProof(r.DeploymentDigest, r.mode, s.ActorID, "", time.Time{}); !errors.Is(err, ErrBlocked) {
		t.Fatal("ambiguous result")
	}
}
