package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/resolution"
	"collie/internal/resolutionnative"
	"collie/internal/source"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The verifier is independent of management sessions and the signing key
// never enters Collie. Canonical JSON prevents duplicate or aliased keys.
func signed(path string, key ed25519.PublicKey, out any) error {
	f, err := os.Open(path)
	if err != nil {
		return source.Hidden
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(raw) > 1<<20 || len(raw) <= ed25519.SignatureSize || len(key) != ed25519.PublicKeySize {
		return source.Hidden
	}
	msg := raw[ed25519.SignatureSize:]
	if !ed25519.Verify(key, msg, raw[:ed25519.SignatureSize]) || json.Unmarshal(msg, out) != nil {
		return source.Hidden
	}
	canonical, err := json.Marshal(out)
	if err != nil || !bytes.Equal(canonical, msg) {
		return source.Hidden
	}
	return nil
}

type lookup struct {
	Reference  source.Reference
	Operation  string
	ObservedAt time.Time
	Messages   []invitation.Message
}

func runWorker(ctx context.Context, pool *pgxpool.Pool, c resolution.Config, args []string) error {
	var s platform.Scope
	if s.OrganizationID.Scan(os.Getenv("COLLIE_ORG_ID")) != nil || s.WorkspaceID.Scan(os.Getenv("COLLIE_WORKSPACE_ID")) != nil || s.UserID.Scan(os.Getenv("COLLIE_WORKER_USER")) != nil {
		return source.Hidden
	}
	if len(args) == 2 && args[0] == "case-reclaim" {
		return c.Reclaim(ctx, pool, s, args[1])
	}
	key, _ := base64.StdEncoding.DecodeString(os.Getenv("COLLIE_SOURCE_VERIFY_KEY"))
	if len(args) == 2 && args[0] == "source-response" {
		var e ticket.SourceResponse
		if signed(args[1], key, &e) != nil {
			return source.Hidden
		}
		return c.Apply(ctx, pool, s, e)
	}
	if len(args) < 1 || args[0] != "invitations" || len(args) > 2 {
		return source.Hidden
	}
	var op string
	if len(args) == 2 {
		op = args[1]
		if uuid.Validate(op) != nil {
			return source.Hidden
		}
	}
	h := c.Handler(pool)
	if dir := os.Getenv("COLLIE_AIREDALE_LOOKUPS"); filepath.IsAbs(dir) && len(key) == ed25519.PublicKeySize {
		h.Writer = func(_ context.Context, _ platform.Scope, b source.Binding) (source.Writer, error) {
			if b.Kind != "airedale" {
				return nil, source.Hidden
			}
			return airedaleReader(), nil
		}
		h.Airedale = func(_ context.Context, ref source.Reference, id, posted string) ([]invitation.Message, error) {
			var l lookup
			if uuid.Validate(id) != nil || signed(filepath.Join(dir, id+".signed"), key, &l) != nil || l.Reference != ref || l.Operation != id || l.ObservedAt.After(time.Now()) || time.Since(l.ObservedAt) > time.Minute {
				return nil, source.Unknown
			}
			return l.Messages, nil
		}
	}
	if path := os.Getenv("COLLIE_NATIVE_CONFIG"); path != "" {
		if err := resolutionnative.Attach(&h, pool, s, path); err != nil {
			return err
		}
	}
	return resolution.Dispatch(ctx, pool, s, h, op)
}
