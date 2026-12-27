package api

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

type connectionStore struct {
	pgx.Tx
	private string
}

func (s connectionStore) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return loginRow(func(dst ...any) error {
		switch {
		case strings.Contains(sql, "FROM vault_secrets"):
			*dst[0].(*string) = "rotated"
		case strings.Contains(sql, "SELECT secret_version FROM connections"):
			*dst[0].(*string) = "old"
		case strings.Contains(sql, "FROM connections c"):
			*dst[0].(*object) = object{"privateWorkspaceId": s.private, "enabled": true, "kind": "git", "endpoint": "https://git.invalid", "secretRef": id()}
		default:
			panic("unexpected query")
		}
		return nil
	})
}

func TestConnectionFences(t *testing.T) {
	t.Setenv("AIREDALE_CONNECTION_ENDPOINTS", `[{"organizationId":"org","kind":"git","endpoint":"https://git.invalid","ip":"127.0.0.1"}]`)
	q := request{ctx: t.Context(), org: "org", ws: id(), tx: connectionStore{private: id()},
		input: object{"connectionId": id(), "resourceRef": "project", "actions": []string{"read"}}}
	claimReject(t, 404, q.grantConnection)
	q.tx = connectionStore{private: q.ws}
	claimReject(t, 412, q.grantConnection)
	q.input["actions"] = []string{"read", "read"}
	claimReject(t, 400, q.grantConnection)
	q.input = object{"kind": "git", "name": "site", "endpoint": "https://other.invalid", "secretRef": id()}
	claimReject(t, 403, func() { q.writeConnection("", nil) })
}

func TestConnectionServiceMetadata(t *testing.T) {
	t.Setenv("AIREDALE_CONNECTION_ENDPOINTS", `[{"organizationId":"org","kind":"llm","endpoint":"https://model.invalid","ip":"127.0.0.1"}]`)
	for _, org := range []string{"org", "other"} {
		g := object{"serviceKind": "llm", "serviceName": "model", "endpoint": "https://model.invalid"}
		q := request{org: org}
		q.grantMetadata(g)
		if g["endpoint"] != nil || (g["serviceName"] != nil) != (org == "org") || (g["serviceKind"] != nil) != (org == "org") {
			t.Fatal("unexpected grant disclosure")
		}
	}
}
