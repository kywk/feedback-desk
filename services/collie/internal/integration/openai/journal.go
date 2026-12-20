package openai

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	rt "agent-runtime"
	"collie/internal/agent"
)

// Journal is a private, persistent directory shared by trusted workers only.
type Journal string
type Evidence struct {
	Provider, Protocol, Model, Previous string
	Version                             int64
	Event                               agent.Event
	Raw                                 []byte
	Usage                               rt.Usage
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (j Journal) publish(name string, b []byte) error {
	f, err := os.CreateTemp(string(j), ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	path := filepath.Join(string(j), name)
	if err = os.Link(f.Name(), path); os.IsExist(err) {
		old, readErr := os.ReadFile(path)
		if readErr != nil || string(old) != string(b) {
			return agent.ErrConflict
		}
		return nil
	}
	return err
}
func (j Journal) save(t agent.Task, e agent.Event, raw []byte, u rt.Usage) (agent.Event, error) {
	prev := e.Proof
	e.Proof = ""
	if e.Action == "failed" || e.Action == "cancelled" {
		e.Stop = "stopped/" + e.Attempt
		e.Release = "released/" + e.Attempt
	}
	b, err := json.Marshal(Evidence{t.Route.Provider, t.Route.Protocol, t.Route.Target, prev, t.Route.ProviderVersion, e, raw, u})
	if err != nil {
		return agent.Event{}, err
	}
	e.Proof = digest(b)
	return e, j.publish(e.Proof, b)
}
func finalKey(t agent.Task) string { return "final-" + digest([]byte(t.Task+"/"+t.Attempt)) }
func (j Journal) finish(t agent.Task, e agent.Event) (agent.Event, error) {
	e, err := j.save(t, e, nil, rt.Usage{})
	if err != nil {
		return agent.Event{}, err
	}
	return e, j.publish(finalKey(t), []byte(e.Proof))
}
func (j Journal) Read(t agent.Task, ref string) (Evidence, error) {
	var v Evidence
	if len(ref) != 64 || strings.ContainsAny(ref, "/\\") {
		return v, agent.ErrInvalid
	}
	b, err := os.ReadFile(filepath.Join(string(j), ref))
	if err != nil || digest(b) != ref || json.Unmarshal(b, &v) != nil || v.Provider != t.Route.Provider || v.Version != t.Route.ProviderVersion || v.Protocol != t.Route.Protocol || v.Model != t.Route.Target || v.Event.Attempt != t.Attempt || v.Event.Context != t.Task || v.Event.Lease != t.Lease {
		return Evidence{}, agent.ErrInvalid
	}
	if string(v.Event.Result) == "null" {
		v.Event.Result = nil
	}
	v.Event.Proof = ref
	return v, nil
}
func (j Journal) readFinal(t agent.Task) (agent.Event, error) {
	b, err := os.ReadFile(filepath.Join(string(j), finalKey(t)))
	if os.IsNotExist(err) {
		return agent.Event{}, rt.ErrUnknown
	}
	if err != nil {
		return agent.Event{}, err
	}
	v, err := j.Read(t, string(b))
	if err != nil || v.Event.Action != "completed" && v.Event.Action != "failed" {
		return agent.Event{}, agent.ErrInvalid
	}
	return v.Event, nil
}

// Verify binds Store events to the worker's original receipt. Inspect Previous
// and Raw for provider-specific verification in Authority.Verify.
func (j Journal) Verify(t agent.Task, e agent.Event) (Evidence, error) {
	v, err := j.Read(t, e.Proof)
	e.Action = strings.TrimPrefix(e.Action, "found_")
	if err != nil || !reflect.DeepEqual(v.Event, e) {
		return Evidence{}, agent.ErrInvalid
	}
	return v, nil
}
