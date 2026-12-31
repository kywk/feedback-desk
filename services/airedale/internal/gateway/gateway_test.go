package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
	rt "github.com/kywk/rudy/rudytest"
)

const answer = `{"kind":"operation","summary":"設定"}`

func TestCorgiProxyPrefix(t *testing.T) {
	c := Connection{OrganizationID: "org", WorkspaceID: "ws", GrantID: "grant", Kind: "corgi",
		Protocol: "a2a_1.0", ParentRef: "parent", AuthType: "bearer", Secret: "fixture", Version: 1, Approved: true}
	for _, path := range []string{"", "/", "/corgi", "/corgi/"} {
		c.Endpoint = "https://gateway.invalid" + path
		if !c.valid() || c.source("alias").Endpoint != strings.TrimSuffix(c.Endpoint, "/") {
			t.Fatal(path)
		}
	}
	c.PrivateIP = "10.20.30.40"
	network := c.source("alias").Network
	if !c.valid() || network.PinnedAddress != c.PrivateIP || len(network.Allowlist) != 1 || network.Allowlist[0] != c.PrivateIP {
		t.Fatal("expected a single pinned gateway")
	}
	for _, address := range []string{"127.0.0.1", "10.0.0.0/8", "gateway.invalid", "169.254.169.254"} {
		c.PrivateIP = address
		if c.valid() {
			t.Fatal(address)
		}
	}
	c.PrivateIP = ""
	for _, path := range []string{"/corgi/v1", "/corgi/..", "/%63orgi", "/corgi?query", "/corgi//"} {
		c.Endpoint = "https://gateway.invalid" + path
		if c.valid() {
			t.Fatal(path)
		}
	}
}

func request(s rudy.Source, kind string) Request {
	key, _ := s.Runtime.Credentials.Resolve(context.Background(), s.CredentialRef)
	c := Connection{OrganizationID: "org", WorkspaceID: "ws", GrantID: "grant", ProviderID: "provider", Kind: kind, Protocol: "a2a_1.0", Version: 1, Approved: true, AuthType: "bearer", Secret: key, Endpoint: s.Endpoint}
	alias := "agent"
	if kind == "managed" {
		alias = s.Model
		c.Protocol = string(s.Protocol)
	}
	if kind == "corgi" {
		alias = s.Corgi.Alias
		c.ParentRef = s.Corgi.ProjectID
	}
	return Request{Connection: c, AttemptID: "attempt-1", DefinitionID: "def", Alias: alias, Role: "pm", Input: json.RawMessage(`{"title":"example","description":"Authorization: Bearer hidden","evidence":"report:00000000-0000-7000-8000-000000000001:1"}`), MaxTokens: 8192}
}

func TestResolve(t *testing.T) {
	c := Connection{OrganizationID: "org", WorkspaceID: "ws", GrantID: "grant", Kind: "managed", Protocol: "responses"}
	const entry = `{"organizationId":"org","workspaceId":"ws","grantId":"grant","kind":"managed","protocol":"responses","version":2,"authType":"bearer","endpoint":"http://127.0.0.1:1/v1","secret":"synthetic","approved":true}`
	t.Setenv("AIREDALE_GATEWAY_CONFIG", "["+entry+"]")
	live, e := Resolve(c)
	b, _ := json.Marshal(live)
	if e != nil || live.Secret != "synthetic" || strings.Contains(string(b), "synthetic") {
		t.Fatal("grant or secret isolation")
	}
	other, stale := c, c
	other.WorkspaceID = "other"
	stale.Version = 1
	for _, bad := range []Connection{other, stale} {
		if _, e = Resolve(bad); e == nil {
			t.Fatal("wrong scope")
		}
	}
	t.Setenv("AIREDALE_GATEWAY_CONFIG", "["+entry+","+entry+"]")
	if _, e = Resolve(c); e == nil {
		t.Fatal("ambiguous grant")
	}
}

func TestManaged(t *testing.T) {
	for _, p := range []rudy.Protocol{rudy.Responses, rudy.ChatCompletions} {
		t.Run(string(p), func(t *testing.T) {
			m := rt.NewModel(t, p)
			r := request(m.Source(), "managed")
			reply := rt.ModelReply{Text: answer, InputTokens: new(int64(20)), OutputTokens: new(int64(7))}
			m.Reply(reply, reply, rt.ModelReply{Text: answer})
			g := Client{}
			out, e := g.Dispatch(t.Context(), r)
			if e != nil || out.Status != "completed" || string(out.Output) != answer || out.Tokens == nil || *out.Tokens != 27 {
				t.Fatalf("managed %v %v", out.Status, e)
			}
			x := m.Requests(rt.Inference)[0]
			if strings.Contains(string(x.Body), "hidden") || !strings.Contains(string(x.Body), `"store":false`) || x.Header.Get("Idempotency-Key") != r.AttemptID {
				t.Fatal("unsafe request")
			}
			r.AttemptID = "trial"
			r.Connection.TrialTokens = 8192
			r.SampleID = "synthetic_deep"
			if _, e = g.Trial(t.Context(), r); e != nil || strings.Contains(string(m.Requests(rt.Inference)[1].Body), "example") {
				t.Fatal("trial")
			}
			r.AttemptID = "missing"
			out, e = g.Dispatch(t.Context(), r)
			if e == nil || out.Status != "unknown" || out.Tokens != nil {
				t.Fatal("missing usage")
			}
			for _, op := range []func(context.Context, Request) (Receipt, error){g.Cancel, g.Reconcile} {
				if out, _ = op(t.Context(), r); out.Stopped || out.Status != "unknown" {
					t.Fatal("fabricated stop")
				}
			}
			r.MaxTokens = 1
			if out, _ = g.Dispatch(t.Context(), r); out.Status != "unsent" || m.Count(rt.Inference) != 3 {
				t.Fatal("budget")
			}
		})
	}
}

func TestExternalOnlyDraft(t *testing.T) {
	a := rt.NewAgent(t, rudy.A2AHTTPJSON)
	r := request(a.Source(), "external")
	g := Client{}
	cat, e := g.Discover(t.Context(), r.Connection)
	if e != nil || len(cat.Targets) != 1 || cat.Targets[0].Mode != "consultation" {
		t.Fatal("discover", e)
	}
	r.Connection.CardDigest = cat.Targets[0].CardDigest
	a.Reply(rt.TaskReply{Message: answer})
	out, e := g.Dispatch(t.Context(), r)
	if e != nil || out.Status != "draft" || out.Draft != answer || out.Output != nil {
		t.Fatal("draft", out.Status, e)
	}
	a.SetCard(rt.CardTampered)
	if out, _ = g.Dispatch(t.Context(), r); out.Status != "unsent" || a.Count(rt.Send) != 1 {
		t.Fatal("changed card")
	}
}

func bound(t *testing.T) (*rt.Corgi, Request) {
	t.Helper()
	a := rt.NewCorgi(t)
	r := request(a.Source(), "corgi")
	g := Client{}
	for range 2 {
		cat, e := g.Bind(t.Context(), r.Connection)
		if e != nil || !cat.CanInvoke || len(a.Subprojects()) != 1 {
			t.Fatalf("bind %v children=%d agents=%d cards=%d", e, len(a.Subprojects()), a.Count(rt.ListAgents), a.Count(rt.Card))
		}
		r.Connection.SubprojectRef = cat.SubprojectRef
		r.Connection.CardDigest = cat.Targets[0].CardDigest
	}
	return a, r
}
func TestCorgiRecovery(t *testing.T) {
	a, r := bound(t)
	g := Client{}
	api := sdk.NewClient(r.Connection.Endpoint, r.Connection.Secret)
	jwks, err := api.FetchJWKS(t.Context())
	if err != nil || len(jwks.Keys) != 1 {
		t.Fatal("keys")
	}
	r.Connection.PublicKey, err = base64.RawURLEncoding.DecodeString(jwks.Keys[0].X)
	if err != nil {
		t.Fatal("public key")
	}
	reply := rt.CorgiReply{TaskReply: rt.TaskReply{Data: json.RawMessage(answer)}, Usage: &rt.CorgiUsage{InputTokens: new(int64(3)), OutputTokens: new(int64(4)), EstimatedCost: "0.01", Currency: "USD", ModelProfile: "test"}}
	a.Reply(reply)
	a.Fail(rt.Send, rt.LoseResponse())
	out, e := g.Dispatch(t.Context(), r)
	if e == nil || out.Status != "unknown" {
		t.Fatal("lost", out.Status, e)
	}
	out, e = g.Reconcile(t.Context(), r)
	if e != nil || out.Status != "completed" || out.Tokens == nil || *out.Tokens != 7 || a.Count(rt.Send) != 1 {
		t.Fatal("recover", out.Status, e, a.Count(rt.Lookup))
	}
	r.AttemptID = "bad"
	reply.Receipt = rt.ReceiptTampered
	a.Reply(reply)
	out, e = g.Dispatch(t.Context(), r)
	if e != nil || out.Status != "running" {
		t.Fatal("expected task before receipt")
	}
	r.ExecutionRef = out.ExecutionRef
	out, e = g.Reconcile(t.Context(), r)
	if out.Output != nil || out.Status == "completed" || e == nil {
		t.Fatal("tampered", out.Status)
	}
}

func TestCorgiStop(t *testing.T) {
	a, r := bound(t)
	a.Reply(rt.CorgiReply{TaskReply: rt.TaskReply{Working: 10}})
	g := Client{}
	out, e := g.Dispatch(t.Context(), r)
	if e != nil || out.Status != "running" {
		t.Fatal("dispatch", out.Status, e)
	}
	r.ExecutionRef = out.ExecutionRef
	out, e = g.Cancel(t.Context(), r)
	if e != nil || out.Status != "cancelled" || out.Stopped || out.Reclaimed {
		t.Fatal("cancel", out.Status, e)
	}
	a.ConfirmStop(a.TaskIDs()[0], true)
	out, e = g.Reconcile(t.Context(), r)
	if e != nil || !out.Stopped || !out.Reclaimed || a.Count(rt.Cancel) != 1 {
		t.Fatal("confirm", out.Status, e)
	}
	r.AttemptID = "other"
	if out, _ = g.Reconcile(t.Context(), r); out.Status != "unknown" {
		t.Fatal("wrong attempt")
	}
}

func TestDeniedBeforeSend(t *testing.T) {
	a := rt.NewAgent(t, rudy.A2AHTTPJSON)
	r := request(a.Source(), "external")
	r.Connection.CardDigest = "sha256:" + strings.Repeat("0", 64)
	for _, mutate := range []func(*Request){
		func(x *Request) { x.Connection.Approved = false },
		func(x *Request) { x.Connection.Protocol = "bridge" },
		func(x *Request) { x.Role = "rd" },
		func(x *Request) { x.MaxTokens = 0 },
		func(x *Request) { x.Input = []byte(strings.Replace(string(x.Input), "{", `{"private":"data",`, 1)) },
		func(x *Request) { x.Input = []byte(strings.Replace(string(x.Input), "{", `{"Title":"data",`, 1)) },
	} {
		x := r
		mutate(&x)
		if out, _ := (Client{}).Dispatch(t.Context(), x); out.Status != "unsent" {
			t.Fatal(out.Status)
		}
	}
	if a.Count(rt.Card)+a.Count(rt.Send) != 0 {
		t.Fatal("network")
	}
}

func TestCorgiRejectsChangedBinding(t *testing.T) {
	a, r := bound(t)
	for _, mutate := range []func(*Connection){
		func(c *Connection) { c.CardDigest = "sha256:" + strings.Repeat("0", 64) },
		func(c *Connection) { c.PublicKey = make([]byte, 32) },
		func(c *Connection) { c.WorkspaceID = "unrelated" },
		func(c *Connection) { c.SubprojectRef = "wrong" },
	} {
		x := r
		mutate(&x.Connection)
		if out, _ := (Client{}).Dispatch(t.Context(), x); out.Status != "unsent" {
			t.Fatal(out.Status)
		}
	}
	if a.Count(rt.Send) != 0 {
		t.Fatal("changed grant")
	}
}

func TestNoSensitiveOutput(t *testing.T) {
	for _, b := range []string{
		`{"summary":"x","Summary":"y"}`,
		`{"reasoning":"private"}`,
		`{"summary":{"secret":"value"}}`,
		`{"questions":["Authorization: Bearer sample"]}`,
		`{"replyDraft":"synthetic-key"}`,
	} {
		if safeOutput([]byte(b), "synthetic-key") {
			t.Fatal("unsafe response")
		}
	}
}
