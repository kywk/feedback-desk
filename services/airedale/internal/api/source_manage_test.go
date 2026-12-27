package api

import (
	"context"
	"encoding/json"
	"maps"
	"testing"
	"time"

	"airedale/internal/source"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestSourceConfiguration(t *testing.T) {
	input := object{"connectionRef": id(), "projectRef": "7", "mode": "api", "native": object{"deployment": "gitlab_com"}, "trigger": object{"kind": "manual"}, "permissions": object{"level": "read"}}
	raw, enabled := sourceConfig(input, nil)
	var cfg object
	if json.Unmarshal(raw, &cfg) != nil || !enabled || cfg["autoTriage"] != true || input["filters"] != nil || cfg["connectionRef"] != nil {
		t.Fatal("defaults or request mutation")
	}
	for _, change := range []object{
		{"trigger": object{"kind": "command"}}, {"permissions": object{"level": "update", "fields": []string{"x", "x"}}},
		{"filters": object{"statuses": true}}, {"intervalSeconds": int64(0)}, {"enabled": "false"},
		{"mode": "hybrid"}, {"native": object{"deployment": "gitlab_com", "ingress": "direct", "verifySecretRef": id()}},
		{"grantId": id()}, {"permissions": object{"level": "read", "fields": []string{"x"}}},
	} {
		m := maps.Clone(input)
		maps.Copy(m, change)
		claimReject(t, 400, func() { sourceConfig(m, nil) })
	}
	update := object{"mode": "api", "trigger": input["trigger"], "permissions": input["permissions"], "filters": object{}, "enabled": false}
	cfg["autoTriage"] = false
	raw, enabled = sourceConfig(update, cfg)
	var saved object
	if enabled || json.Unmarshal(raw, &saved) != nil || saved["autoTriage"] != false || saved["native"].(object)["deployment"] != "gitlab_com" {
		t.Fatal("update changed policy")
	}
	update["native"] = object{"deployment": "gitlab_self_managed"}
	claimReject(t, 422, func() { sourceConfig(update, cfg) })
}

func TestSourcePublicProjection(t *testing.T) {
	q := request{}
	b := managedSource{Binding: source.Binding{ID: id(), Kind: "native"}, enabled: true}
	if m := q.sourceView(b, true); len(m) != 4 || m["kind"] != "builtin" || m["health"] != "ready" {
		t.Fatal("builtin summary")
	}
	b.Kind = "jira"
	b.enabled = false
	b.Config = json.RawMessage(`{"mode":"webhook","native":{"deployment":"jira_cloud","ingress":"receiver"},"autoTriage":true,"private":"hidden"}`)
	if q.sourceView(b, true) != nil {
		t.Fatal("disabled source disclosed")
	}
	t.Setenv("AIREDALE_RECEIVER_ORIGIN", "https://receiver.invalid/")
	m := q.sourceView(b, false)
	if m["webhookUrl"] != "https://receiver.invalid/webhooks/jira/"+b.ID || m["private"] != nil || m["autoTriage"] != nil || m["health"] != "disabled" {
		t.Fatal("management projection")
	}
	t.Setenv("AIREDALE_RECEIVER_ORIGIN", "https://receiver.invalid/?key=hidden")
	claimReject(t, 503, func() { q.sourceView(b, false) })
}

type sourceImportTx struct {
	pgx.Tx
	args []any
}

func (tx *sourceImportTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx.args != nil {
		panic("unexpected additional work")
	}
	tx.args = args
	return pgconn.CommandTag{}, nil
}
func TestSourceImportRange(t *testing.T) {
	tx := &sourceImportTx{}
	q := request{ctx: t.Context(), tx: tx, receipt: id(), op: "importSource", input: object{"from": "2026-01-01T08:00:00+08:00", "until": "2026-01-01T00:00:00Z"}}
	b := managedSource{Binding: source.Binding{ID: id(), Version: 9}}
	claimReject(t, 422, func() { q.importSource(b) })
	q.input["until"] = "invalid"
	claimReject(t, 400, func() { q.importSource(b) })
	q.input["until"] = "2026-01-01T01:00:00Z"
	q.importSource(b)
	if len(tx.args) != 7 || tx.args[2] != q.output["resourceId"] || tx.args[3] != b.ID || tx.args[4] != b.Version || tx.args[6].(time.Time).Sub(tx.args[5].(time.Time)) != time.Hour || q.output["state"] != "recorded" {
		t.Fatal("import registration")
	}
}
