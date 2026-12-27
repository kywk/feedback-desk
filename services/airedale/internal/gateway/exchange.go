package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
	"github.com/kywk/rudy/agent"
	"github.com/kywk/rudy/corgi"
)

type remote interface {
	Send(context.Context, rudy.Request) (rudy.Result, error)
	Recover(context.Context, rudy.TaskRecord) (rudy.Result, error)
	Cancel(context.Context, rudy.TaskRecord) (rudy.Result, error)
}

func connect(ctx context.Context, r Request, sending bool) (remote, rudy.Target, error) {
	c := r.Connection
	s := c.source(r.Alias)
	t := rudy.Target{Kind: s.Kind, Protocol: rudy.A2AHTTPJSON, Endpoint: s.Endpoint}
	if c.Protocol != "a2a_1.0" {
		return nil, t, ErrDenied
	}
	switch c.Kind {
	case "external":
		if r.Alias != "agent" {
			return nil, t, ErrDenied
		}
		a, e := agent.New(s)
		if e != nil {
			return nil, t, e
		}
		if sending {
			card, e := a.Discover(ctx)
			if e != nil || !consultation(c, card) {
				return nil, t, ErrDenied
			}
		}
		return a, t, nil
	case "corgi":
		if !segment.MatchString(c.SubprojectRef) || !segment.MatchString(r.Alias) {
			return nil, t, ErrDenied
		}
		t.Gateway, t.ProjectID, t.Alias = s.Endpoint, c.SubprojectRef, r.Alias
		t.Endpoint = fmt.Sprintf("%s/v1/projects/%s/agents/%s/http/v1", t.Gateway, t.ProjectID, t.Alias)
		if sending {
			a, _, e := resolveAgent(ctx, c, r.Alias)
			return a, t, e
		}
		a, e := corgi.New(s)
		return a, t, e
	}
	return nil, t, ErrDenied
}

// Tie a persisted task ID to the authorized attempt, including its original
// destination. Never accept an endpoint or tenant from an execution reference.
func (r Request) ref(id string) string {
	if id == "" {
		return ""
	}
	c := r.Connection
	fields := []any{c.OrganizationID, c.WorkspaceID, c.ProviderID, c.GrantID, c.Version, c.Endpoint, c.SubprojectRef, r.Alias, r.AttemptID, id}
	if r.Role != "pm" {
		fields = append(fields, r.Role, r.DefinitionID)
	}
	scope, _ := json.Marshal(fields)
	return fmt.Sprintf("%x.%s", sha256.Sum256(scope), id)
}

func exchange(ctx context.Context, r Request, op string) (Receipt, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c := r.Connection
	sending := op == "send"
	if !c.valid() || !segment.MatchString(r.AttemptID) || c.ProviderID == "" {
		return unknown(r.ExecutionRef)
	}
	if r.Role != "pm" && (c.Kind != "corgi" || !engineeringRole(r.Role) || r.DefinitionID == "" ||
		op == "query" && (r.MaxTokens <= 0 || !r.engineeringInput())) {
		return unknown(r.ExecutionRef)
	}
	api, target, e := connect(ctx, r, sending)
	if e != nil {
		if sending {
			return unsent()
		}
		return unknown(r.ExecutionRef)
	}
	var result rudy.Result
	if sending {
		req := rudy.Request{RequestID: r.AttemptID, MessageID: r.AttemptID, Instruction: r.instruction(), Input: rudy.Input{JSON: r.Input}}
		if c.Kind == "external" {
			req.Input = rudy.Input{Text: string(r.Input)}
		}
		result, e = api.Send(ctx, req)
		if result.Status == rudy.StatusNotSent {
			return unsent()
		}
	} else {
		_, id, _ := strings.Cut(r.ExecutionRef, ".")
		if r.ExecutionRef != "" && (!segment.MatchString(id) || r.ref(id) != r.ExecutionRef) {
			return unknown(r.ExecutionRef)
		}
		rec := rudy.TaskRecord{RequestID: r.AttemptID, MessageID: r.AttemptID, TaskID: id, SourceID: c.GrantID, SourceVersion: fmt.Sprint(c.Version), Target: target, Status: rudy.StatusUnknown}
		result, e = api.Recover(ctx, rec)
		if e == nil && op == "cancel" && result.Status == rudy.StatusAccepted && result.Task != nil {
			result, e = api.Cancel(ctx, *result.Task)
		}
	}
	if result.TaskID != "" && (!segment.MatchString(result.TaskID) || clean(result.TaskID, c.Secret) != result.TaskID) {
		return unknown(r.ExecutionRef)
	}
	ref := r.ref(result.TaskID)
	if r.ExecutionRef != "" && ref != r.ExecutionRef {
		return unknown(r.ExecutionRef)
	}
	if e != nil {
		return unknown(ref)
	}
	out := Receipt{ExecutionRef: ref}
	switch result.Status {
	case rudy.StatusAccepted:
		if ref == "" {
			return unknown(ref)
		}
		out.Status = "running"
	case rudy.StatusCancelled:
		out.Status = "cancelled"
		if result.Task != nil && c.Kind == "corgi" {
			stop := result.Task.Stop
			out.Stopped = stop.ProcessStopped != nil && *stop.ProcessStopped
			out.Reclaimed = out.Stopped && stop.ResourcesReleased != nil && *stop.ResourcesReleased
		}
	case rudy.StatusFailed:
		out.Status = "failed"
	case rudy.StatusCompleted:
		if op == "cancel" {
			return unknown(ref)
		}
		if c.Kind == "external" {
			if strings.TrimSpace(result.Text) == "" || len(result.Text) > 16384 {
				return unknown(ref)
			}
			out.Status, out.Draft = "draft", clean(result.Text, c.Secret)
			return out, nil
		}
		if ref == "" || result.Verification.Receipt.Status != rudy.Verified || !trustedReceipt(c, result) || !r.acceptOutput(result.RawOutput) {
			return unknown(ref)
		}
		i, o := result.Usage.InputTokens.Value, result.Usage.OutputTokens.Value
		if i != nil && o != nil && *i >= 0 && *o >= 0 && *o <= math.MaxInt64-*i {
			out.Tokens = new(*i + *o)
		}
		if r.MaxTokens > 0 && (out.Tokens == nil || *out.Tokens > r.MaxTokens) {
			out.Status = "failed"
			return out, ErrDenied
		}
		out.Status, out.Output = "completed", result.RawOutput
	default:
		return unknown(ref)
	}
	return out, nil
}

// Rudy checks the Gateway JWKS. A configured Ed25519 pin must also validate
// the exact card and the exact single artifact covered by the receipt.
func keys(c Connection, protected string) sdk.JWKS {
	var header struct{ Kid string }
	b, e := base64.RawURLEncoding.DecodeString(protected)
	if e != nil || !uniqueJSON(b) || json.Unmarshal(b, &header) != nil || header.Kid == "" {
		return sdk.JWKS{}
	}
	return sdk.JWKS{Keys: []sdk.JWK{{Kid: header.Kid, Kty: "OKP", Crv: "Ed25519", Alg: "EdDSA", Use: "sig", X: base64.RawURLEncoding.EncodeToString(c.PublicKey)}}}
}
func trustedCard(c Connection, raw []byte) bool {
	if len(c.PublicKey) == 0 {
		return true
	}
	var card struct{ Signatures []struct{ Protected string } }
	if json.Unmarshal(raw, &card) != nil {
		return false
	}
	for _, sig := range card.Signatures {
		if sdk.VerifyCard(raw, keys(c, sig.Protected)) {
			return true
		}
	}
	return false
}
func trustedReceipt(c Connection, result rudy.Result) bool {
	if len(c.PublicKey) == 0 {
		return true
	}
	var proof sdk.Object
	if !uniqueJSON(result.Receipt) || json.Unmarshal(result.Receipt, &proof) != nil {
		return false
	}
	jws, _ := proof["jws"].(string)
	protected, _, _ := strings.Cut(jws, ".")
	return sdk.VerifyReceipt(proof, keys(c, protected), result.TaskID, result.RawOutput)
}

func safeOutput(raw []byte, secret string) bool {
	var obj map[string]any
	if len(raw) > 65536 || !uniqueJSON(raw) || json.Unmarshal(raw, &obj) != nil || len(obj) == 0 {
		return false
	}
	// The decision layer validates required fields, values and live evidence.
	// Reject hidden objects, unknown fields and sensitive text at this boundary.
	for k, v := range obj {
		switch k {
		case "kind", "severity", "priority", "impact", "rationale", "summary", "risk", "replyDraft":
			if s, ok := v.(string); !ok || clean(s, secret) != s {
				return false
			}
		case "confidence":
			if _, ok := v.(float64); !ok {
				return false
			}
		case "evidenceRefs", "gaps", "missingTools", "questions":
			a, ok := v.([]any)
			if !ok {
				return false
			}
			for _, entry := range a {
				s, ok := entry.(string)
				if !ok {
					return false
				}
				if k == "evidenceRefs" {
					if !reference.MatchString(s) {
						return false
					}
				} else if clean(s, secret) != s {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}
