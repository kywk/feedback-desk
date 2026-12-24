package a2a

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"collie/internal/agent"
)

type Target struct {
	Alias, Name, Description, Mode, State, CardDigest string
	Roles, Capabilities                               []string
}
type scheme struct {
	HTTPAuthSecurityScheme *struct{ Scheme string }
	APIKeySecurityScheme   *struct{ Name, In string }
}
type card struct {
	Name, Description, Version            string
	SupportedInterfaces                   []struct{ URL, ProtocolBinding, ProtocolVersion string }
	SecuritySchemes                       map[string]scheme
	SecurityRequirements                  []struct{ Schemes map[string]json.RawMessage }
	DefaultInputModes, DefaultOutputModes []string
	Capabilities                          struct {
		Extensions []struct {
			URI      string
			Required bool
			Params   struct {
				Roles, Capabilities                    []string
				InputSchema, ResultSchema              string
				Lookup, Cancel, Receipt, Stop, Release bool
			}
		}
	}
}

func (a card) accepts(auth string) bool {
	for _, r := range a.SecurityRequirements {
		if len(r.Schemes) != 1 {
			continue
		}
		for name := range r.Schemes {
			s := a.SecuritySchemes[name]
			if h := s.HTTPAuthSecurityScheme; auth == "bearer" && h != nil && s.APIKeySecurityScheme == nil && strings.EqualFold(h.Scheme, "bearer") {
				return true
			}
			if k := s.APIKeySecurityScheme; auth == "api_key" && k != nil && s.HTTPAuthSecurityScheme == nil && k.In == "header" && strings.EqualFold(k.Name, "X-API-Key") {
				return true
			}
		}
	}
	return false
}
func validSet(values, allowed []string) bool {
	if len(values) > 256 {
		return false
	}
	for i, v := range values {
		if !segment.MatchString(v) || slices.Contains(values[:i], v) || allowed != nil && !slices.Contains(allowed, v) {
			return false
		}
	}
	return len(values) > 0
}

// Discover performs only a card GET. A disabled target cannot be bound.
func (c *Client) Discover(ctx context.Context) (Target, error) {
	raw, err := c.call(ctx, c.origin+"/.well-known/agent-card.json", "", nil, false)
	if err != nil {
		return Target{}, err
	}
	return c.inspectCard(raw)
}

func (c *Client) inspectCard(raw []byte) (Target, error) {
	var a card
	if json.Unmarshal(raw, &a) != nil || a.Name != c.cfg.Service || strings.TrimSpace(a.Version) == "" || !a.accepts(c.cfg.AuthScheme) {
		return Target{}, agent.ErrDenied
	}
	supported := false
	for _, v := range a.SupportedInterfaces {
		if v.URL == c.cfg.Endpoint && v.ProtocolBinding == "HTTP+JSON" && v.ProtocolVersion == "1.0" {
			supported = true
		}
	}
	if !supported {
		return Target{}, agent.ErrDenied
	}
	t := Target{Alias: c.cfg.Alias, Name: a.Name, Description: a.Description, Mode: "disabled", State: "unavailable", CardDigest: digest(raw), Roles: []string{}, Capabilities: []string{}}
	modes := func(m string) bool {
		return slices.Contains(a.DefaultInputModes, m) && slices.Contains(a.DefaultOutputModes, m)
	}
	seen := false
	for _, e := range a.Capabilities.Extensions {
		if e.URI != Extension {
			if e.Required {
				return Target{}, agent.ErrDenied
			}
			continue
		}
		if seen || e.Required && c.cfg.Mode != "execution" {
			return Target{}, agent.ErrDenied
		}
		seen = true
		p := e.Params
		if c.formal() && modes("application/json") && p.Lookup && p.Cancel && p.Receipt && p.Stop && p.Release &&
			p.InputSchema == "contracts/agents/input.schema.json" && p.ResultSchema == "contracts/agents/result.schema.json" &&
			validSet(p.Roles, []string{"pm", "rd", "reviewer", "qa"}) && validSet(p.Capabilities, nil) && slices.Contains(p.Capabilities, "structured") {
			t.Mode, t.State, t.Roles, t.Capabilities = "execution", "available", p.Roles, p.Capabilities
		}
	}
	if c.cfg.Mode == "consultation" && modes("text/plain") {
		t.Mode, t.State, t.Capabilities = "consultation", "available", []string{"text"}
	}
	return t, nil
}
func (c *Client) recheck(ctx context.Context) (Target, error) {
	t, err := c.Discover(ctx)
	if err != nil {
		return Target{}, err
	}
	if t.Mode != c.cfg.Mode || t.State != "available" || t.CardDigest != c.cfg.CardDigest {
		return Target{}, agent.ErrDenied
	}
	return t, nil
}

// Draft is untrusted plain text. No conversion to agent.Event is provided.
type Draft struct {
	Text                 string
	RequiresConfirmation bool
}
type object = map[string]any

func (c *Client) Consult(ctx context.Context, key, prompt string, check func(context.Context) error) (Draft, error) {
	if c.cfg.Mode != "consultation" || !segment.MatchString(key) || strings.TrimSpace(prompt) == "" || check == nil || check(ctx) != nil {
		return Draft{}, agent.ErrDenied
	}
	if _, err := c.recheck(ctx); err != nil {
		return Draft{}, err
	}
	if check(ctx) != nil {
		return Draft{}, agent.ErrDenied
	}
	body := object{"message": object{"messageId": key, "role": "ROLE_USER", "parts": []object{{"text": prompt}}}, "configuration": object{"acceptedOutputModes": []string{"text/plain"}}}
	raw, err := c.call(ctx, c.cfg.Endpoint+"/message:send", key, body, false)
	if err != nil {
		return Draft{}, err
	}
	var reply struct {
		Task    json.RawMessage
		Message struct {
			Role  string
			Parts []map[string]json.RawMessage
		}
	}
	var text string
	if json.Unmarshal(raw, &reply) != nil || reply.Task != nil || reply.Message.Role != "ROLE_AGENT" || len(reply.Message.Parts) != 1 ||
		len(reply.Message.Parts[0]) != 1 || json.Unmarshal(reply.Message.Parts[0]["text"], &text) != nil || strings.TrimSpace(text) == "" {
		return Draft{}, agent.ErrInvalid
	}
	if check(ctx) != nil {
		return Draft{}, agent.ErrDenied
	}
	return Draft{text, true}, nil
}
