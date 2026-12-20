package resolutionapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"collie/internal/cases"
	"collie/internal/identity"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/verification"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	ticket    = "01900000-0000-7000-8000-000000000005"
	workspace = "01900000-0000-7000-8000-000000000006"
	path      = "/api/v1/workspaces/" + workspace + "/tickets/" + ticket + "/"
	tag       = `"snapshot"`
	hash      = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	pair      = `"planId":"01900000-0000-7000-8000-000000000002","environmentId":"01900000-0000-7000-8000-000000000003"`
	create    = `{"action":"create","title":"合成顯示問題"}`
	manual    = `{` + pair + `,"mode":"manual","manual":{"deploymentDigest":"` + hash + `","executedAt":"2030-01-01T01:00:00Z","proofId":"01900000-0000-7000-8000-000000000004","coverage":["list","detail"],"result":"passed"}}`
	invite    = `{` + pair + `,"evidenceDigest":"` + hash + `","summary":"已修正","version":"v2","steps":["重試"]}`
)

type stub struct {
	t     *testing.T
	calls int
	err   error
}

func (f *stub) Read(_ context.Context, s platform.Scope, id string) (cases.Resolution, error) {
	f.calls++
	if s.WorkspaceID.String() != workspace || id != ticket {
		f.t.Fatal("scope")
	}
	return cases.Resolution{TicketID: id, ETag: tag}, f.err
}
func (f *stub) write(w cases.Write) (verification.Receipt, error) {
	f.calls++
	if w.TicketID != ticket || w.IfMatch != tag || w.IdempotencyKey != "sample" {
		f.t.Fatal(w)
	}
	return verification.Receipt{OperationID: "01900000-0000-7000-8000-000000000001", ResourceID: ticket, State: "reconciling"}, f.err
}
func (f *stub) Link(_ context.Context, _ platform.Scope, l cases.Link) (verification.Receipt, error) {
	if l.Title != "合成顯示問題" {
		f.t.Fatal(l)
	}
	return f.write(l.Write)
}
func (f *stub) Invite(_ context.Context, _ platform.Scope, i cases.Invitation) (verification.Receipt, error) {
	if i.EvidenceDigest != hash || i.Steps[0] != "重試" {
		f.t.Fatal(i)
	}
	return f.write(i.Write)
}
func (f *stub) Verify(_ context.Context, _ platform.Scope, c verification.Command) (verification.Receipt, error) {
	if c.Manual == nil || c.Manual.DeploymentDigest != hash || c.Manual.Coverage[1] != "detail" {
		f.t.Fatal(c)
	}
	return f.write(cases.Write{TicketID: c.TicketID, IfMatch: c.IfMatch, IdempotencyKey: c.IdempotencyKey})
}

func TestHTTP(t *testing.T) {
	f := &stub{t: t}
	m := http.NewServeMux()
	var denied error
	register(m, Config{Cases: f, Verification: f}, func(r *http.Request, _ *pgxpool.Pool) (identity.Principal, error) {
		kind := r.Header.Get("Authorization")
		if kind == "" {
			return identity.Principal{}, pgx.ErrNoRows
		}
		return identity.Principal{Kind: kind}, nil
	}, func(r *http.Request, _ identity.Principal) (context.Context, platform.Scope, error) {
		var s platform.Scope
		s.WorkspaceID.Scan(r.PathValue("workspaceId"))
		return r.Context(), s, denied
	})
	run := func(op, body, kind, match string, status int, code string) {
		t.Helper()
		method := "POST"
		if op == "resolution" {
			method = "GET"
		}
		r := httptest.NewRequest(method, path+op, strings.NewReader(body))
		r.Header.Set("Authorization", kind)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", "sample")
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		var out object
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &out) != nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, w.Body.String())
		}
		switch status {
		case 200:
			if w.Header().Get("ETag") != tag || !out.fields("ticketId", "cases", "checks") {
				t.Fatal(out)
			}
		case 202:
			if !out.fields("operationId", "resourceId", "state") || out["resourceId"] != ticket || out["state"] != "reconciling" {
				t.Fatal(out)
			}
		default:
			if !out.fields("code", "message", "requestId") || out["code"] != code || w.Header().Get("ETag") != "" {
				t.Fatal(out)
			}
		}
	}
	run("resolution", "", "session", "", 200, "")
	run("case-links", create, "session", tag, 202, "")
	run("verifications", manual, "session", tag, 202, "")
	run("invitations", invite, "session", tag, 202, "")
	run("case-links", create, "", tag, 401, "unauthorized")
	run("case-links", create, "token", tag, 403, "forbidden")
	denied = source.Hidden
	run("case-links", create, "session", "", 404, "not_found")
	denied = nil
	run("case-links", create, "session", "", 428, "precondition_required")
	run("case-links", create, "session", "W/"+tag, 400, "invalid_request")
	for _, b := range []string{create + "{}", `{"action":"create","title":null}`, `{"action":"create","title":"x","Title":"y"}`, `{"action":"create","title":"x","title":"y"}`} {
		run("case-links", b, "session", tag, 400, "invalid_request")
	}
	for _, b := range []string{strings.Replace(manual, "detail", "list", 1), strings.Replace(manual, "Z", "+00:00", 1), strings.Replace(manual, "manual", "whippet", 1), strings.Replace(manual, `"result"`, `"result":"failed","result"`, 1)} {
		run("verifications", b, "session", tag, 400, "invalid_request")
	}
	if f.calls != 4 {
		t.Fatal(f.calls)
	}
	for code, status := range map[string]int{"conflict": 409, "idempotency_conflict": 409, "stale_version": 412, "invalid_input": 422, "rate_limited": 429} {
		f.err = problem(code)
		run("case-links", create, "session", tag, status, code)
	}
	f.err = errors.New("private")
	run("case-links", create, "session", tag, 503, "unavailable")
}

type syntheticReader struct{ snapshot source.Snapshot }

func (r syntheticReader) Read(context.Context, source.Reference) (source.Snapshot, error) {
	return r.snapshot, nil
}

func TestSourceAndEvidence(t *testing.T) {
	ctx := t.Context()
	var s platform.Scope
	o := origin{reference: source.Reference{Kind: "jira", ExternalID: "sample"}, revision: "r2", reporter: "author"}
	var c Config
	if !errors.Is(c.checkSource(ctx, s, o), source.Hidden) || !errors.Is(Recheck(ctx, nil, s, ticket), source.Hidden) {
		t.Fatal("missing authorization")
	}
	snap := source.Snapshot{TicketID: "sample", Version: "r1", ReporterRef: "author"}
	c.Reader = func(platform.Scope) source.Reader { return syntheticReader{snap} }
	if !errors.Is(c.checkSource(ctx, s, o), source.Hidden) {
		t.Fatal("revision drift")
	}
	snap.Version = "r2"
	if err := c.checkSource(ctx, s, o); err != nil {
		t.Fatal(err)
	}
	v := cases.Resolution{Checks: []cases.Check{{PlanID: ticket, EnvironmentID: workspace, State: "blocked", EvidenceDigest: hash}}}
	body, ok := projection(v)
	if !ok || body["checks"].([]object)[0]["evidenceDigest"] != nil {
		t.Fatal(body)
	}
	v.Checks[0].State = "passed"
	if _, ok := projection(v); ok {
		t.Fatal("missing deployment digest")
	}
	v.Checks[0].DeploymentDigest = hash
	if body, ok := projection(v); !ok || body["checks"].([]object)[0]["evidenceDigest"] != hash {
		t.Fatal(body)
	}
}
