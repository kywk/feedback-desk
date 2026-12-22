package remote

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"collie/internal/integration/corgi"
	"github.com/jackc/pgx/v5"
)

// StopObservation is signed by the independent Outbound observer. The digest
// covers the entire local scope, including the saved remote handle.
type StopObservation struct {
	Digest                                                   string
	ObservedAt, ExpiresAt                                    time.Time
	AttemptCount                                             int
	Expected                                                 corgi.StopExpectation
	Stopped, Released, EffectsReconciled, SubtasksReconciled bool
}

var stopSegment = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,199}$`)

// Read again on adoption, even if Lookup just verified the same scope.
// Neither the gateway journal nor the untrusted stop/v1 is an evidence source.
func (c Config) resolveStop(_ context.Context, _ pgx.Tx, s corgi.StopScope) (corgi.StopExpectation, error) {
	var zero corgi.StopExpectation
	if c.Source != "corgi" || s.Organization != c.Org || s.Workspace != c.Workspace || s.Provider != c.Provider || s.Version != c.Version || s.Project != c.Scope || s.Alias != c.Alias ||
		s.Task == "" || s.Attempt == "" || s.Authorization == "" || s.External == "" || s.Context == "" ||
		!private(c.EvidenceDir) || len(c.ObserverKey) != ed25519.PublicKeySize || bytes.Equal(c.ObserverKey, c.PublicKey) {
		return zero, corgi.ErrUnknown
	}
	raw, err := json.Marshal([]any{"collie/corgi/stop/v1", s})
	if err != nil {
		return zero, corgi.ErrUnknown
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	path := filepath.Join(c.EvidenceDir, digest+".signed")
	f, err := os.Lstat(path)
	if err != nil || !f.Mode().IsRegular() || f.Mode().Perm() != 0600 || f.Size() > 8192 {
		return zero, corgi.ErrUnknown
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) <= ed25519.SignatureSize {
		return zero, corgi.ErrUnknown
	}
	signature, msg := b[:ed25519.SignatureSize], b[ed25519.SignatureSize:]
	var o StopObservation
	if !ed25519.Verify(c.ObserverKey, msg, signature) || json.Unmarshal(msg, &o) != nil {
		return zero, corgi.ErrUnknown
	}
	canonical, err := json.Marshal(o)
	now := time.Now()
	if err != nil || !bytes.Equal(canonical, msg) || o.Digest != digest || o.ObservedAt.After(now) || !now.Before(o.ExpiresAt) || o.ExpiresAt.Sub(o.ObservedAt) > time.Minute ||
		o.AttemptCount != 1 || !o.Stopped || !o.Released || !o.EffectsReconciled || !o.SubtasksReconciled {
		return zero, corgi.ErrUnknown
	}
	e := o.Expected
	if e.AttemptID == s.Attempt || e.DispatchedAtMs <= 0 || e.DispatchedAtMs > o.ObservedAt.UnixMilli() || !stopSegment.MatchString(e.AttemptID) || !stopSegment.MatchString(e.NodeID) || !stopSegment.MatchString(e.EffectsRef) || !stopSegment.MatchString(e.SubtasksRef) {
		return zero, corgi.ErrUnknown
	}
	return e, nil
}
