package agent

import (
	"context"
	"encoding/json"
	"time"
)

// Executor is implemented inside Collie by the runtime, external claim and
// A2A adapters. The external adapter delivers only on an authenticated pull.
// Lookup and Cancel must never create a new remote task.
type Executor interface {
	Send(context.Context, Assignment) (Event, error)
	Lookup(context.Context, Handle) (Event, error)
	Cancel(context.Context, Handle) (Event, error)
}

// Handle binds the adapter to one attempt, even before external IDs are known.
// Use Attempt as the outbound idempotency key (messageId for A2A).
type Handle struct {
	Attempt, External, Context string
}

// Assignment is the outbound allowlist. Resolve instruction and knowledge
// references through a scoped loader. Never serialize a Task to a provider.
type Assignment struct {
	Handle
	Input                          json.RawMessage
	Instruction                    string
	Tools                          []string
	Deadline                       time.Time
	RemainingTokens, RemainingCost int64
	Currency                       string
}

func (t Task) Handle() Handle { return Handle{t.Attempt, t.External, t.Context} }

// Assignment projects an already committed Dispatch response. The caller
// must not use this projection to resend a recovered snapshot.
func (t Task) Assignment() Assignment {
	a := Assignment{Handle: t.Handle(), Input: t.Input, Instruction: t.Route.Instruction, Tools: []string{}, Deadline: t.Deadline, RemainingTokens: t.MaxTokens - t.Tokens, RemainingCost: t.MaxCost - t.Cost, Currency: t.Currency}
	for _, cap := range t.Required {
		switch cap {
		case "text", "image", "structured":
		default:
			a.Tools = append(a.Tools, cap)
		}
	}
	return a
}
