package a2a

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"collie/internal/agent"
	"github.com/kywk/rudy"
	ra "github.com/kywk/rudy/agent"
)

type credential func(context.Context) (string, error)

func (resolve credential) Resolve(ctx context.Context, _ string) (string, error) {
	secret, err := resolve(ctx)
	if err != nil || strings.TrimSpace(secret) == "" || strings.ContainsAny(secret, "\r\n") {
		return "", agent.ErrDenied
	}
	return secret, nil
}

// One client per consultation ensures Send uses precisely the checked card.
func (c *Client) discoverConsultation(ctx context.Context) (*ra.Client, Target, error) {
	p := c.cfg
	addr := p.Address.String()
	source := rudy.Source{
		ID: p.Provider, Version: strconv.FormatInt(p.Version, 10), Kind: rudy.SourceAgent, Endpoint: p.Endpoint, Protocol: rudy.A2AHTTPJSON,
		CredentialRef: p.Provider, Runtime: rudy.Runtime{Credentials: credential(p.Secret), RootCAs: c.roots, Transport: &http.Transport{MaxResponseHeaderBytes: 64 << 10}},
		Network:  rudy.NetworkPolicy{PinnedAddress: addr, Allowlist: []string{addr}, MaxResponseBytes: limit},
		Timeouts: rudy.Timeouts{Discover: 15 * time.Second, Send: 15 * time.Second}, MaxReadRetries: new(int),
	}
	if p.AuthScheme == "api_key" {
		source.APIKeyHeader = "X-API-Key"
	}
	if p.CardDigest != "" {
		source.CardTrust.Digest = "sha256:" + p.CardDigest
	}
	rc, err := ra.New(source)
	if err != nil {
		return nil, Target{}, agent.ErrDenied
	}
	card, err := rc.Discover(ctx)
	if err != nil {
		if errors.Is(err, rudy.AuthenticationFailed) || errors.Is(err, rudy.PermissionDenied) || errors.Is(err, rudy.EndpointDenied) || errors.Is(err, rudy.VerificationFailed) {
			return nil, Target{}, agent.ErrDenied
		}
		return nil, Target{}, ErrUnknown
	}
	if card.Tenant != "" || p.CardDigest != "" && !card.Trust.Digest || !uniqueJSON(card.Raw) {
		return nil, Target{}, agent.ErrDenied
	}
	t, err := c.inspectCard(card.Raw)
	return rc, t, err
}

// Candidate only. The public Consult keeps strict envelope validation.
func (c *Client) consultRudy(ctx context.Context, key, prompt string, check func(context.Context) error) (Draft, error) {
	p := c.cfg
	if p.Mode != "consultation" || !filepath.IsAbs(p.Dir) || len(p.CardDigest) != 64 || !segment.MatchString(key) || strings.TrimSpace(prompt) == "" || check == nil || check(ctx) != nil {
		return Draft{}, agent.ErrDenied
	}
	// Bound escaped input plus the fixed HTTP+JSON request envelope.
	if len(prompt) > limit {
		return Draft{}, agent.ErrInvalid
	}
	encoded, err := json.Marshal(prompt)
	if err != nil || len(encoded)+len(key)+256 > limit {
		return Draft{}, agent.ErrInvalid
	}
	rc, t, err := c.discoverConsultation(ctx)
	if err != nil {
		return Draft{}, err
	}
	if t.Mode != p.Mode || t.State != "available" || t.CardDigest != p.CardDigest {
		return Draft{}, agent.ErrDenied
	}
	op := id(p.Organization, p.Workspace, p.Provider, key)
	intent := rudy.TaskRecord{RequestID: key, MessageID: key, SourceID: p.Provider, SourceVersion: strconv.FormatInt(p.Version, 10), Target: rudy.Target{Kind: rudy.SourceAgent, Protocol: rudy.A2AHTTPJSON, Endpoint: p.Endpoint}, Status: rudy.StatusUnknown}
	b, err := json.Marshal(intent)
	if err != nil {
		return Draft{}, agent.ErrInvalid
	}
	if err = c.save("consult-send-"+op, b, false); err != nil {
		return Draft{}, err
	}
	if check(ctx) != nil {
		return Draft{}, agent.ErrDenied
	}
	result, callErr := rc.Send(ctx, rudy.Request{RequestID: key, MessageID: key, Input: rudy.Input{Text: prompt}})
	if result.Task != nil {
		b, err = json.Marshal(result.Task)
		if err != nil || c.save("consult-task-"+op, b, true) != nil {
			return Draft{}, ErrUnknown
		}
	}
	switch result.Status {
	case rudy.StatusNotSent, rudy.StatusRejected:
		return Draft{}, agent.ErrDenied
	case rudy.StatusUnknown:
		return Draft{}, ErrUnknown
	}
	if result.Task != nil || result.TaskID != "" || result.Status != rudy.StatusCompleted || callErr != nil {
		return Draft{}, agent.ErrInvalid
	}
	var parts []map[string]json.RawMessage
	var text string
	if !uniqueJSON(result.RawOutput) || json.Unmarshal(result.RawOutput, &parts) != nil || len(parts) != 1 || len(parts[0]) != 1 || json.Unmarshal(parts[0]["text"], &text) != nil || strings.TrimSpace(text) == "" {
		return Draft{}, agent.ErrInvalid
	}
	if check(ctx) != nil {
		return Draft{}, agent.ErrDenied
	}
	return Draft{text, true}, nil
}
