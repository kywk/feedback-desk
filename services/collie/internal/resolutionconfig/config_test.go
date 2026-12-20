package resolutionconfig

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/cases"
	"collie/internal/platform"
	auto "collie/internal/resolutionauto"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type isolated struct{}

func (isolated) Begin(context.Context) (pgx.Tx, error) { return nil, v.ErrDenied }

func fixture(t *testing.T) (policy, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COLLIE_RESOLUTION_DIR", dir)
	t.Setenv("COLLIE_RESOLUTION_VERIFY_KEY", base64.StdEncoding.EncodeToString(pub))
	t.Setenv("COLLIE_WHIPPET_ORIGIN", "https://whippet.invalid")
	return policy{dir: dir, key: pub, db: isolated{}}, key
}

func TestConfiguration(t *testing.T) {
	for _, name := range []string{"COLLIE_RESOLUTION_DIR", "COLLIE_RESOLUTION_VERIFY_KEY", "COLLIE_WHIPPET_ORIGIN"} {
		t.Setenv(name, "")
	}
	c, err := FromEnv(isolated{}, nil)
	if err != nil || c.Analyze != nil || c.Whippet != nil || c.QA != nil || c.Published != nil || c.ValidateRuns != nil || c.RecoverQA != nil {
		t.Fatal("manual")
	}
	t.Setenv("COLLIE_WHIPPET_ORIGIN", "https://whippet.invalid")
	if _, err = FromEnv(isolated{}, nil); err == nil {
		t.Fatal("partial configuration")
	}
	fixture(t)
	c, err = FromEnv(isolated{}, nil)
	if err != nil || c.Analyze == nil || c.Whippet == nil || c.QA == nil || c.Published == nil || c.ValidateRuns == nil || c.RecoverQA == nil {
		t.Fatal("incomplete binding")
	}
	if c.Analyze(t.Context(), nil, platform.Scope{}, cases.Comparison{}) {
		t.Fatal("empty history")
	}
	if _, err = c.RecoverQA(t.Context(), platform.Scope{}, v.Subject{}, "missing"); err == nil {
		t.Fatal("missing round")
	}
	t.Setenv("COLLIE_WHIPPET_ORIGIN", "http://whippet.invalid")
	if _, err = FromEnv(isolated{}, nil); err == nil {
		t.Fatal("non-TLS endpoint")
	}
}

func sign[T any](t *testing.T, p policy, key ed25519.PrivateKey, now time.Time, value T, purpose string, args ...any) string {
	t.Helper()
	k := digest([]any{purpose, args})
	msg, err := json.Marshal(envelope[T]{k, now, now.Add(time.Minute), value})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.dir, k[7:]+".signed")
	if err = os.WriteFile(path, append(ed25519.Sign(key, msg), msg...), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSignedAction(t *testing.T) {
	p, key := fixture(t)
	now := time.Now().UTC()
	q := auto.Request{Action: "accept", Run: v.Run{RunRef: "run", AttemptRef: "1", ArtifactRefs: []string{"a", "b"}}}
	path := sign(t, p, key, now, permit{Observation: auto.Observation{GrantID: "grant"}}, "whippet", q)
	if a, err := read[permit](p, now, "whippet", q); err != nil || a.Observation.GrantID != "grant" {
		t.Fatal("valid observation")
	}
	for _, at := range []time.Time{now.Add(-time.Second), now.Add(time.Minute)} {
		if _, err := read[permit](p, at, "whippet", q); err == nil {
			t.Fatal("outside observation window")
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := q
	changed.Run.ArtifactRefs = []string{"b", "a"}
	copyPath := filepath.Join(p.dir, digest([]any{"whippet", []any{changed}})[7:]+".signed")
	if err = os.WriteFile(copyPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = read[permit](p, now, "whippet", changed); err == nil {
		t.Fatal("artifact substitution")
	}
	data[0] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = read[permit](p, now, "whippet", q); err == nil {
		t.Fatal("bad signature")
	}
}

func TestWorkerRejectsMissingLease(t *testing.T) {
	p, key := fixture(t)
	s := platform.Scope{}
	for _, id := range []*pgtype.UUID{&s.UserID, &s.OrganizationID, &s.WorkspaceID} {
		if err := id.Scan("01900000-0000-7000-8000-000000000001"); err != nil {
			t.Fatal(err)
		}
	}
	u := v.Subject{TicketID: "ticket"}
	runs := []v.Run{{RunRef: "one"}}
	a := assignment{Endpoint: "https://qa.invalid", Target: "qa", Provider: "provider", Deadline: time.Now().UTC().Add(time.Minute), Protocol: "bridge", Definition: "definition", Instance: "instance", Revision: "policy", ProofTTL: time.Hour, Currency: "USD", MaxTokens: 10}
	sign(t, p, key, time.Now().UTC(), a, "qa", s, u, v.QAKey(u, runs))
	p.db = nil // Missing lease must fail before beginning any transaction.
	if _, err := p.workerFor(t.Context(), s, u, runs); err != v.ErrDenied {
		t.Fatal("missing lease")
	}
}

type localTx struct {
	pgx.Tx
	now time.Time
}
type scan func(...any) error

func (r scan) Scan(args ...any) error { return r(args...) }
func (tx localTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return scan(func(out ...any) error {
		if sql == "select clock_timestamp()" {
			*out[0].(*time.Time) = tx.now
			return nil
		}
		return pgx.ErrNoRows
	})
}

func TestObservationRequiresLiveAuthority(t *testing.T) {
	p, key := fixture(t)
	now := time.Now().UTC()
	tx := localTx{now: now}
	s := platform.Scope{}
	u := v.Subject{TicketID: "ticket"}
	q := auto.Request{Action: "validate"}
	a := permit{Lease: lease{"work", "owner", 1, 1}, Observation: auto.Observation{Scope: s, Subject: u, ObservedAt: now, ExpiresAt: now.Add(time.Minute)}}
	sign(t, p, key, now, a, "whippet", s, u, q)
	if _, err := p.check(t.Context(), tx, s, u, q); err == nil {
		t.Fatal("missing workspace")
	}
	other := a.Lease
	other.Token++
	if _, err := p.authorize(t.Context(), tx, s, u, q, &other); err == nil {
		t.Fatal("lease replacement")
	}
	q = auto.Request{Action: "cancel", Reclaim: true}
	sign(t, p, key, now, a, "whippet", s, u, q)
	if _, err := p.check(t.Context(), tx, s, u, q); err == nil {
		t.Fatal("missing service identity")
	}
}

func TestCompletedReceiptJSONB(t *testing.T) {
	p, key := fixture(t)
	now := time.Now().UTC()
	task := agent.Task{Attempt: "attempt", External: "external", Context: "context", Proof: "proof", Result: json.RawMessage(`{"gaps": [], "outcome": "passed"}`)}
	task.Route = agent.Route{Provider: "provider", Source: "external", Protocol: "bridge"}
	receipt := authority.Receipt{Source: "external", Provider: "provider", Protocol: "bridge", OperationKey: "attempt", Attempt: "attempt", External: "external", Context: "context", Proof: "proof", Status: "completed", Result: task.Result}
	sign(t, p, key, now, receipt, "receipt", task.Proof)
	auth, err := authority.New(func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (authority.Decision, error) {
		return authority.Decision{}, agent.ErrDenied
	}, func(_ context.Context, _ pgx.Tx, _ agent.Task, ref string) (authority.Receipt, error) {
		return read[authority.Receipt](p, now, "receipt", ref)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = verifyCompleted(t.Context(), localTx{}, auth, task); err != nil {
		t.Fatal(err)
	}
	task.Result = json.RawMessage(`{"gaps": [], "outcome": "failed"}`)
	if err = verifyCompleted(t.Context(), localTx{}, auth, task); err == nil {
		t.Fatal("accepted altered outcome")
	}
}

type policyTx struct {
	pgx.Tx
	staff bool
}

func (tx policyTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return scan(func(out ...any) error {
		switch {
		case strings.Contains(sql, "from verifications v join evidence"):
			*out[0].(*bool) = true
		case strings.Contains(sql, "u.kind='service'"):
			*out[0].(*bool) = true
		case strings.Contains(sql, "select b.id::text"):
			*out[0].(*string) = "binding"
			*out[2].(*string) = "builtin"
		case strings.Contains(sql, "select wm.id::text"):
			*out[1].(*bool) = tx.staff
		case strings.Contains(sql, "select kind,grant_id"):
			*out[0].(*string) = "builtin"
		default:
			return pgx.ErrNoRows
		}
		return nil
	})
}
func TestRecoveryRequiresServiceSourceAndExactGrant(t *testing.T) {
	p, priv := fixture(t)
	id := pgtype.UUID{Valid: true, Bytes: [16]byte{6: 0x70, 8: 0x80}}
	s := platform.Scope{OrganizationID: id, WorkspaceID: id, UserID: id}
	service := s
	service.UserID.Bytes[15] = 1
	p.worker = service.UserID.String()
	tx := policyTx{staff: true}
	u := v.Subject{TicketID: "ticket"}
	key := v.QAKey(u, []v.Run{{RunRef: "run"}})
	a := assignment{Lease: lease{"job", "owner", 1, 1}}
	allowed := func() bool { return p.allowRecovery(t.Context(), tx, service, s, u, key, a) }
	if allowed() {
		t.Fatal("missing service grant")
	}
	pin := sourcePin(t.Context(), tx, service, u.TicketID)
	sign(t, p, priv, time.Now().UTC(), pin, "recover", service, s, u, key, a)
	if !allowed() {
		t.Fatal("signed service recovery")
	}
	tx.staff = false
	if allowed() {
		t.Fatal("lost source access")
	}
	tx.staff = true
	a.Lease.Token++
	if allowed() {
		t.Fatal("replaced lease")
	}
	a.Lease.Token--
	s.UserID.Bytes[15] = 2
	if allowed() {
		t.Fatal("different engineer")
	}
}

func TestComparisonFromEnv(t *testing.T) {
	t.Setenv("COLLIE_RESOLUTION_DIR", "")
	t.Setenv("COLLIE_RESOLUTION_VERIFY_KEY", "")
	if check, err := ComparisonFromEnv(); err != nil || check != nil {
		t.Fatal("unconfigured comparison")
	}
	t.Setenv("COLLIE_RESOLUTION_DIR", t.TempDir())
	if _, err := ComparisonFromEnv(); err == nil {
		t.Fatal("partial configuration")
	}
	p, key := fixture(t)
	t.Setenv("COLLIE_WHIPPET_ORIGIN", "")
	id := pgtype.UUID{Valid: true, Bytes: [16]byte{6: 0x70, 8: 0x80}}
	service := platform.Scope{OrganizationID: id, WorkspaceID: id, UserID: id}
	t.Setenv("COLLIE_WORKER_USER", id.String())
	check, err := ComparisonFromEnv()
	if err != nil || check == nil {
		t.Fatal("comparison verifier", err)
	}
	tx := policyTx{staff: true}
	c := cases.Comparison{Reanalysis: cases.Reanalysis{TicketID: "ticket", PreviousRunID: "run", NewVersionID: "version", EvidenceDigest: "proof"}, PreviousInput: "before", NewInput: "after", Decision: "unresolved", PublicVersion: "release", PlanDigest: "plan", DeploymentDigest: "deployment", VerificationIDs: []string{"verification"}}
	signed := c
	signed.NewVersionID = ""
	grant := analysisGrant{Source: sourcePin(t.Context(), tx, service, c.TicketID)}
	other := service
	other.UserID.Bytes[15] = 1
	sign(t, p, key, time.Now().UTC(), grant, "analyze", other, signed)
	if check(t.Context(), tx, service, c) || check(t.Context(), tx, other, c) {
		t.Fatal("reused another principal's grant")
	}
	sign(t, p, key, time.Now().UTC(), grant, "analyze", service, signed)
	if !check(t.Context(), tx, service, c) {
		t.Fatal("service grant")
	}
	tx.staff = false
	if check(t.Context(), tx, service, c) {
		t.Fatal("revoked source")
	}
	tx.staff = true
	c.EvidenceDigest = "changed"
	if check(t.Context(), tx, service, c) {
		t.Fatal("changed evidence")
	}
}
