package remote

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"testing"
	"time"

	"collie/internal/integration/corgi"
	"github.com/jackc/pgx/v5"
)

func TestCorgiStopResolverWiring(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	observer, signer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	provider, issuer, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	c := Config{Approval: Approval{Source: "corgi", Scope: "child", EvidenceDir: dir, ObserverKey: observer}, Org: "org", Workspace: "ws", Provider: "provider", Version: 2, Alias: "bot", PublicKey: provider}
	s := corgi.StopScope{Organization: c.Org, Workspace: c.Workspace, Provider: c.Provider, Version: c.Version, Project: c.Scope, Alias: c.Alias, Task: "task", Attempt: "local", Authorization: "grant", External: "job", Context: "session"}
	now := time.Now().UTC()
	want := corgi.StopExpectation{AttemptID: "outbound", NodeID: "node", DispatchedAtMs: now.Add(-time.Second).UnixMilli(), EffectsRef: "effects", SubtasksRef: "children"}
	digest := hash(encoded(t, []any{"collie/corgi/stop/v1", s}))
	o := StopObservation{Digest: digest, ObservedAt: now, ExpiresAt: now.Add(time.Minute), AttemptCount: 1, Expected: want, Stopped: true, Released: true, EffectsReconciled: true, SubtasksReconciled: true}
	publish := func(v StopObservation, key ed25519.PrivateKey) {
		t.Helper()
		b := encoded(t, v)
		if err := os.WriteFile(filepath.Join(dir, digest+".signed"), append(ed25519.Sign(key, b), b...), 0600); err != nil {
			t.Fatal(err)
		}
	}
	resolve := c.gateway().ResolveStop
	if resolve == nil {
		t.Fatal("missing resolver")
	}
	check := func(label string, tx pgx.Tx, ok bool) {
		t.Helper()
		got, err := resolve(t.Context(), tx, s)
		if ok && (err != nil || got != want) || !ok && (err != corgi.ErrUnknown || got != (corgi.StopExpectation{})) {
			t.Fatalf("%s: unexpected resolution %v", label, err)
		}
	}
	check("missing", nil, false)
	publish(o, issuer)
	check("self-certified", nil, false)
	publish(o, signer)
	check("lookup", nil, true)
	tx := struct{ pgx.Tx }{}
	check("adoption", tx, true)
	for label, change := range map[string]func(*StopObservation){
		"effects":       func(v *StopObservation) { v.EffectsReconciled = false },
		"children":      func(v *StopObservation) { v.Expected.SubtasksRef = "" },
		"ambiguous":     func(v *StopObservation) { v.AttemptCount++ },
		"local attempt": func(v *StopObservation) { v.Expected.AttemptID = s.Attempt },
		"running":       func(v *StopObservation) { v.Stopped = false },
		"wrong scope":   func(v *StopObservation) { v.Digest = hash([]byte("other")) },
		"expired":       func(v *StopObservation) { v.ExpiresAt = now },
	} {
		v := o
		change(&v)
		publish(v, signer)
		check(label, tx, false)
	}
}
