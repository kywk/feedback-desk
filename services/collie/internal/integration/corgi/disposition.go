package corgi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/kywk/rudy"
)

type outcome struct {
	Status rudy.Status
	Task   *rudy.TaskRecord
}

// A definitive send disposition is local evidence. It cannot attest to
// remote execution, stop, release, usage or an entitlement to retry.
func (x *rudyExecutor) dispositionRef(status rudy.Status) string {
	return id("unaccepted", x.record(), inputDigest(x.task.Input), string(status))
}

func (x *rudyExecutor) disposition(status rudy.Status) (authority.Receipt, error) {
	t, g := x.task, x.gateway
	var zero authority.Receipt
	if !g.matches(t) || t.External != "" || t.Context != "" || t.Proof != "" || t.State != "dispatched" && t.State != "reconciling" && t.State != "cancelling" {
		return zero, agent.ErrDenied
	}
	for _, prefix := range []string{"remote-", "handle-"} {
		if _, err := os.Lstat(filepath.Join(g.cfg.Dir, prefix+x.record())); !os.IsNotExist(err) {
			return zero, ErrUnknown
		}
	}
	raw, err := os.ReadFile(filepath.Join(g.cfg.Dir, "send-"+id(t.Attempt)))
	var intent dispatchIntent
	if err != nil || !uniqueJSON(raw) || json.Unmarshal(raw, &intent) != nil || !x.matchesIntent(intent) {
		return zero, ErrUnknown
	}
	expected := outcome{Status: status}
	switch status {
	case rudy.StatusRejected:
		rec := intent.Record
		rec.Status = status
		expected.Task = &rec
	case rudy.StatusNotSent:
	default:
		return zero, ErrUnknown
	}
	want, err := json.Marshal(expected)
	got, e := os.ReadFile(filepath.Join(g.cfg.Dir, x.sendResultName()))
	if err != nil || e != nil || !bytes.Equal(got, want) {
		return zero, ErrUnknown
	}
	return authority.Receipt{Source: t.Route.Source, Provider: t.Route.Provider, Protocol: t.Route.Protocol, OperationKey: t.Attempt, Attempt: t.Attempt, Status: "unaccepted", Proof: x.dispositionRef(status), Tokens: t.Tokens, Cost: t.Cost}, nil
}

func (x *rudyExecutor) unaccepted(status rudy.Status) (agent.Event, error) {
	r, err := x.disposition(status)
	if err != nil {
		return agent.Event{}, err
	}
	return agent.Event{Action: r.Status, Attempt: r.Attempt, Lease: x.task.Lease, OperationKey: r.OperationKey, Proof: r.Proof, Tokens: r.Tokens, Cost: r.Cost}, nil
}
