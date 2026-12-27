package gateway

import (
	"context"
	"encoding/json"
	"slices"

	runtime "agent-runtime"
)

type meter struct {
	started bool
	tokens  *int64
	model   string
}

func (m *meter) Before(ctx context.Context) error                     { m.started = true; return ctx.Err() }
func (m *meter) Tool(context.Context, runtime.Call) ([]string, error) { return nil, ErrDenied }
func (m *meter) Record(_ context.Context, b []byte, u runtime.Usage) error {
	var envelope struct{ Model string }
	if !uniqueJSON(b) || json.Unmarshal(b, &envelope) != nil || envelope.Model != "" && envelope.Model != m.model {
		return ErrUnknown
	}
	m.tokens = new(u.Input + u.Output)
	return nil
}

func runModel(ctx context.Context, r Request) (Receipt, error) {
	c := r.Connection
	cat, e := catalog(ctx, c, false)
	if e != nil || !slices.ContainsFunc(cat.Targets, func(t Target) bool { return t.Alias == r.Alias }) {
		return unsent()
	}
	m := &meter{model: r.Alias}
	cfg := runtime.Config{BaseURL: c.Endpoint, Model: r.Alias, Protocol: c.Protocol, Currency: "USD", MaxOutput: 4096, MaxTurns: 1,
		Key: func(context.Context) (string, error) { return c.Secret, nil },
		// Reserve the serialized byte length plus framing before starting inference.
		Bound: func(_ string, b []byte) (int64, error) { return int64(len(b)) + 128, nil }}
	job := runtime.Job{Attempt: r.AttemptID, Instruction: r.instruction(), Input: r.Input, Tokens: r.MaxTokens, Currency: cfg.Currency}
	if r.Role != "pm" {
		cfg.Capabilities = []string{"structured"}
		job.Required = []string{"structured"}
	}
	data, e := cfg.Run(ctx, job, m)
	if !m.started {
		return unsent()
	}
	out := Receipt{ExecutionRef: r.AttemptID, Tokens: m.tokens, Status: "unknown"}
	if e != nil || !r.acceptOutput(data) {
		return out, ErrUnknown
	}
	out.Status, out.Output = "completed", data
	return out, nil
}
