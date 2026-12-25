// Package agent owns Collie dispatch decisions. Only trusted service adapters
// may construct commands. No provider calls run inside database transactions.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"collie-contracts/routing"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

var (
	ErrDenied   = errors.New("agent: denied")
	ErrConflict = errors.New("agent: conflict")
	ErrInvalid  = errors.New("agent: invalid")
)

// Request is a server-side plan. IDs and revisions refer to immutable V1 rows.
type Request struct {
	Task, Work, Version, Policy, Key, Authorization, Phase string
	Input                                                  json.RawMessage
	Required                                               []string
	WorkLease, WriterEpoch                                 int64
	Deadline                                               time.Time
	MaxTokens, MaxCost                                     int64 // cost in 10^-8 currency units
	Currency                                               string
	AllowFallback                                          bool
}

type Route struct {
	Pin                                                                   Pin
	Source, Protocol, Definition, Instance, Instruction, Provider, Target string
	Priority, ProviderVersion                                             int64
	Tools, Commands, Knowledge                                            []string
}

// Grant is rebuilt from live server authority on every operation.
type Grant struct {
	Workspace, Source, Egress, Approval, Fallback, Recovery, Revoke bool
	Digest                                                          string
	Capabilities, References, Commands                              []string
	Repositories                                                    map[string][]string
}

type Task struct {
	BaseTokens, BaseCost int64
	Request
	Route                                                Route
	Attempt, ReceiptID, State, External, Context, Reason string
	Question, Supplement                                 string
	TicketVersion                                        int64
	Number, Lease, Tokens, Cost                          int64
	Until                                                time.Time
	Proof, Stop, Release                                 string
	Result                                               json.RawMessage
}

type Event struct {
	TokenQuality, CostQuality                               string
	Action, Attempt, Instance, External, Context, Reference string
	Lease                                                   int64
	OperationKey, ArgumentsDigest                           string
	Tool, Repository, Command                               string
	Tokens, Cost                                            int64 // cumulative across attempts
	Proof, Stop, Release                                    string
	Result                                                  json.RawMessage
}

// Authority must check caller identity, current ticket visibility, approval,
// credential, references and role schemas. Verify authenticates original bytes
// against the pinned endpoint and attempt, including stop/reclamation proofs.
type Authority interface {
	Authorize(context.Context, pgx.Tx, platform.Scope, Task, Event) (Grant, error)
	Verify(context.Context, pgx.Tx, Task, Event) error
}

func (t Task) allowed(g Grant, e Event) bool {
	route, ok := routing.Resolve(t.Route.Source, t.Route.Protocol)
	if !g.Workspace || !g.Source || !g.Egress || g.Digest == "" || g.Digest != t.Authorization || !ok ||
		(route.Executor == routing.Claim) != (t.Route.Instance != "") {
		return false
	}
	var in struct {
		Role, Stage  string
		Approval     string `json:"approval_ref"`
		Repositories []string
	}
	if json.Unmarshal(t.Input, &in) != nil {
		return false
	}
	repair := in.Role == "rd" && in.Stage == "repair"
	if repair && (!g.Approval || in.Approval == "") {
		return false
	}
	for _, cap := range t.Required {
		if !slices.Contains(g.Capabilities, cap) {
			return false
		}
		switch cap {
		case "text", "image", "structured":
			continue
		case "read", "search", "test", "command":
		case "modify", "commit", "mr":
			if !repair {
				return false
			}
		default:
			return false
		}
		if len(g.Repositories) == 0 || !slices.Contains(t.Route.Tools, cap) {
			return false
		}
		if e.Action == "tool" && cap == e.Tool {
			if !slices.Contains(g.Repositories[e.Repository], cap) {
				return false
			}
			if len(in.Repositories) > 0 && !slices.Contains(in.Repositories, e.Repository) {
				return false
			}
			if cap == "command" && (e.Command == "" || !slices.Contains(t.Route.Commands, e.Command) || !slices.Contains(g.Commands, e.Command)) {
				return false
			}
		} else {
			for _, repo := range in.Repositories {
				if !slices.Contains(g.Repositories[repo], cap) {
					return false
				}
			}
		}
	}
	if e.Action == "tool" && (!text(e.OperationKey) || !text(e.ArgumentsDigest) || !slices.Contains(t.Required, e.Tool) || slices.Contains([]string{"text", "image", "structured"}, e.Tool) || (e.Tool != "command" && e.Command != "")) {
		return false
	}
	return true
}

// CanContinue reports whether a heartbeat may renew the current attempt.
func (t Task) CanContinue() bool {
	return t.State == "running" || t.State == "waiting_input"
}

func (t Task) terminal() bool {
	return slices.Contains([]string{"completed", "failed", "cancelled"}, t.State)
}
func (t *Task) cancel(reason string) { t.State = "cancelling"; t.Reason = reason }
func (t *Task) renew(now time.Time) {
	t.Until = now.Add(90 * time.Second)
	if t.Deadline.Before(t.Until) {
		t.Until = t.Deadline
	}
}

// advance mutates a transaction-local copy. Errors discard all changes.
func (t *Task) advance(now time.Time, e Event, g Grant) error {
	if t.terminal() || e.Attempt != t.Attempt || e.Instance != t.Route.Instance || e.Lease != t.Lease {
		return ErrConflict
	}
	if e.Action == "unaccepted" {
		// A recovery service can close a verified refusal even after expiry,
		// but cannot grant a retry or invent remote stop/release evidence.
		if !g.Workspace || !g.Recovery || t.Route.Source != "corgi" || t.Route.Protocol != "a2a_1.0" ||
			!slices.Contains([]string{"dispatched", "reconciling", "cancelling"}, t.State) ||
			t.External != "" || t.Context != "" || t.Proof != "" || !text(e.Proof) || e.OperationKey != t.Attempt ||
			e.External != "" || e.Context != "" || e.Stop != "" || e.Release != "" || len(e.Result) != 0 || e.Cost != t.Cost || e.Tokens != t.Tokens {
			return ErrInvalid
		}
		t.State, t.Reason, t.Proof = "failed", "unaccepted", e.Proof
		return nil
	}
	if e.Action == "cancel" {
		if t.State != "cancelling" {
			t.cancel("requested")
		}
		return nil
	}
	if !now.Before(t.Deadline) || !validInput(*t, g) || !t.allowed(g, Event{}) {
		if t.State != "cancelling" {
			t.cancel("expired_or_revoked")
		}
	}
	if t.State == "cancelling" && e.Action != "cancelled" {
		return nil
	}
	if e.Action == "unknown" || (!now.Before(t.Until) && t.State != "cancelling" && e.Action != "cancelled") {
		if t.State != "reconciling" {
			t.State = "reconciling"
			return nil
		}
	}
	if t.State == "reconciling" && (e.Action == "completed" || e.Action == "failed") {
		return ErrConflict
	}
	if e.Action == "found_completed" || e.Action == "found_failed" {
		if t.State != "reconciling" {
			return ErrConflict
		}
		e.Action = strings.TrimPrefix(e.Action, "found_")
	}
	switch e.Action {
	case "unknown":
		t.State = "reconciling"
	case "started", "found", "completed", "failed", "cancelled":
		if !text(e.Proof) || !text(e.External) || !text(e.Context) || t.External != "" && (e.External != t.External || e.Context != t.Context) {
			return ErrInvalid
		}
		if e.Tokens < t.Tokens || e.Cost < t.Cost {
			return ErrInvalid
		}
		t.External, t.Context, t.Proof = e.External, e.Context, e.Proof
		t.Tokens, t.Cost = e.Tokens, e.Cost
		switch e.Action {
		case "started", "found":
			if e.Action == "started" && t.State != "dispatched" || e.Action == "found" && t.State != "reconciling" {
				return ErrConflict
			}
			t.State = "running"
			if t.Question != "" {
				t.State = "waiting_input"
			}
			t.renew(now)
		case "cancelled", "failed":
			if !text(e.Stop) || !text(e.Release) || e.Stop == e.Release || e.Action == "cancelled" && t.State != "cancelling" {
				return ErrInvalid
			}
			t.Stop, t.Release, t.State = e.Stop, e.Release, e.Action
			if t.State == "failed" {
				t.Reason = "confirmed_failure"
			}
		case "completed":
			if t.Question != "" || !validResult(*t, e.Result, g) {
				return ErrInvalid
			}
			t.State = "completed"
			t.Result = e.Result
		}
	case "heartbeat", "tool", "wait", "resume", "usage":
		if !t.CanContinue() {
			return ErrConflict
		}
		switch e.Action {
		case "usage":
			if e.Tokens < t.Tokens || e.Cost < t.Cost {
				return ErrInvalid
			}
			t.Tokens, t.Cost = e.Tokens, e.Cost
		case "heartbeat":
			t.renew(now)
		case "tool":
			if t.State != "running" || !t.allowed(g, e) {
				return ErrDenied
			}
		case "wait", "resume":
			if e.Reference == "" || !slices.Contains(g.References, e.Reference) {
				return ErrDenied
			}
			if e.Action == "wait" && t.State == "running" {
				t.Question = e.Reference
				t.State = "waiting_input"
			} else if e.Action == "resume" && t.State == "waiting_input" {
				t.Question = ""
				t.Supplement = e.Reference
				t.State = "running"
			} else {
				return ErrConflict
			}
		}
	default:
		return ErrInvalid
	}
	if (t.Tokens > t.MaxTokens || t.Cost > t.MaxCost) && t.State != "cancelled" {
		t.Result = nil
		t.cancel("budget")
	}
	return nil
}
