package source

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"airedale/internal/connection"
	"github.com/jackc/pgx/v5"
)

func TestSourceGrantCeiling(t *testing.T) {
	for _, tc := range []struct {
		mode, requested, actions, level string
		allow                           bool
	}{
		{"api", "api", "read sync", "read", true},
		{"api", "hybrid", "read sync webhook", "read", false},
		{"hybrid", "webhook", "read webhook", "read", true},
		{"hybrid", "hybrid", "read sync", "read", false},
		{"hybrid", "api", "sync", "read", false},
		{"hybrid", "api", "read sync", "comment", false},
		{"hybrid", "api", "read sync update", "update", false},
		{"hybrid", "api", "read sync comment update", "update", true},
		{"hybrid", "api", "read sync comment update", "transition", false},
	} {
		if allows(connection.Grant{Mode: tc.mode, Actions: strings.Fields(tc.actions)}, tc.requested, tc.level) != tc.allow {
			t.Errorf("unexpected grant decision %+v", tc)
		}
	}
}

type sourceRow func(...any) error

func (f sourceRow) Scan(dst ...any) error { return f(dst...) }

type sourceTx struct {
	pgx.Tx
	revoked, failed, rotated bool
}

func (tx sourceTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return sourceRow(func(dest ...any) error {
		switch {
		case strings.Contains(sql, "FROM source_bindings"):
			*dest[0].(*string) = "gitlab"
			*dest[1].(*string) = "grant"
			*dest[2].(*string) = "connection"
			*dest[3].(*string) = "7"
			*dest[4].(*int64) = 3
			*dest[5].(*json.RawMessage) = json.RawMessage(`{"mode":"api","permissions":{"level":"read"},"native":{"deployment":"gitlab_self_managed"}}`)
		case strings.Contains(sql, "FROM connection_grants"):
			if tx.revoked {
				return pgx.ErrNoRows
			}
			for i, s := range []string{"connection", "gitlab", "https://fixture.invalid", "instance", "secret", "1", "7", "api"} {
				*dest[i].(*string) = s
			}
			*dest[8].(*[]string) = []string{"read", "sync"}
			*dest[9].(*int64) = 4
			*dest[10].(*int64) = 1
		case strings.Contains(sql, "FROM vault_secrets"):
			*dest[0].(*string) = "1"
			if tx.rotated {
				*dest[0].(*string) = "2"
			}
		case strings.Contains(sql, "FROM connections"):
			if tx.failed {
				return pgx.ErrNoRows
			}
			*dest[0].(*bool) = true
		default:
			panic("unexpected source query")
		}
		return nil
	})
}

func TestSourceResolveRechecks(t *testing.T) {
	t.Setenv("AIREDALE_CONNECTION_ENDPOINTS", `[{"organizationId":"org","kind":"gitlab","endpoint":"https://fixture.invalid","ip":"127.0.0.1"}]`)
	resolve := func(tx sourceTx) (Binding, error) { return Resolve(t.Context(), tx, "org", "ws", "binding") }
	b, err := resolve(sourceTx{})
	if err != nil || b.Version != 3 || b.Grant.Version != 4 || b.Grant.GrantVersion != 1 {
		t.Fatal("missing version fence", err)
	}
	for _, tx := range []sourceTx{{failed: true}, {revoked: true}, {rotated: true}} {
		if _, err := resolve(tx); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("stale binding accepted", err)
		}
	}
	b.ProjectRef = "8"
	if _, err := Authorize(t.Context(), sourceTx{}, "org", "ws", b); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("wrong project")
	}
	t.Setenv("AIREDALE_CONNECTION_ENDPOINTS", "[]")
	if _, err := resolve(sourceTx{}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("removed endpoint")
	}
}

func TestSourceDedicatedVerifier(t *testing.T) {
	b := Binding{ConnectionID: "connection", ProjectRef: "7", Grant: connection.Grant{InstanceKey: "instance", SecretRef: "api"}}
	grant := hookGrant{"org", "ws", "connection", "instance", "7", "receiver", "hook", "1"}
	verify := func(ws, ref string, tx sourceTx) error {
		return verifyHook(t.Context(), tx, "org", ws, b, "receiver", ref)
	}
	raw, _ := json.Marshal([]hookGrant{grant})
	t.Setenv("AIREDALE_SOURCE_VERIFIERS", string(raw))
	if verify("ws", "hook", sourceTx{}) != nil || verify("ws", "api", sourceTx{}) == nil || verify("other", "hook", sourceTx{}) == nil || verify("ws", "hook", sourceTx{rotated: true}) == nil {
		t.Fatal("verifier scope")
	}
	raw, _ = json.Marshal([]hookGrant{grant, grant})
	t.Setenv("AIREDALE_SOURCE_VERIFIERS", string(raw))
	if verify("ws", "hook", sourceTx{}) == nil {
		t.Fatal("ambiguous verifier")
	}
}
