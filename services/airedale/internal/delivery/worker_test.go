package delivery

import (
	"context"
	"errors"
	"slices"
	"testing"

	"airedale/internal/git"
	"airedale/internal/repairobjects"
)

// Simulate a provider that accepts a write but loses its acknowledgement.
type lostACK struct {
	calls   []string
	visible bool
}

var unknown = errors.New("unknown")

func (d *lostACK) Push(context.Context) error { d.calls = append(d.calls, "push"); return unknown }
func (d *lostACK) Pushed(context.Context) error {
	d.calls = append(d.calls, "head")
	if !d.visible {
		return unknown
	}
	return nil
}
func (d *lostACK) CreateMR(context.Context) (string, error) {
	d.calls = append(d.calls, "create")
	return "", unknown
}
func (d *lostACK) Lookup(context.Context) (string, error) {
	d.calls = append(d.calls, "lookup")
	if !d.visible {
		return "", unknown
	}
	return "mr-7", nil
}

func TestRestartReconcilesOnly(t *testing.T) {
	for _, tc := range []struct{ state, next, write, read, mr string }{
		{"pushing", "pushed", "push", "head", ""}, {"creating", "open", "create", "lookup", "mr-7"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			d := &lostACK{}
			r := record{ID: "one", State: tc.state}
			if _, _, err := r.execute(t.Context(), d, dispatch{r.ID, r.State}); !errors.Is(err, unknown) {
				t.Fatal(err)
			}
			for _, grant := range []dispatch{{}, {"other", r.State}, {r.ID, "stale"}} {
				if _, _, err := r.execute(t.Context(), d, grant); !errors.Is(err, unknown) {
					t.Fatal(err)
				}
			}
			d.visible = true
			state, mr, err := r.execute(t.Context(), d, dispatch{})
			if err != nil || state != tc.next || mr != tc.mr || !slices.Equal(d.calls, []string{tc.write, tc.read, tc.read, tc.read, tc.read}) {
				t.Fatal(state, mr, err, d.calls)
			}
		})
	}
}
func TestPushedRequiresObservationBeforeMR(t *testing.T) {
	d := &lostACK{}
	r := record{ID: "one", State: "pushed"}
	if _, _, err := r.execute(t.Context(), d, dispatch{}); err == nil {
		t.Fatal("missing head accepted")
	}
	d.visible = true
	if next, _, err := r.execute(t.Context(), d, dispatch{}); err != nil || next != "creating" {
		t.Fatal(next, err)
	}
	r.State = "stopped"
	if _, _, err := r.execute(t.Context(), d, dispatch{}); err == nil || !slices.Equal(d.calls, []string{"head", "head"}) {
		t.Fatal(err, d.calls)
	}
}

func TestOrderedPrefix(t *testing.T) {
	b := batch{inputs: []git.Input{
		{Target: repairobjects.Target{RepositoryID: "a", BaseCommit: "1"}},
		{Target: repairobjects.Target{RepositoryID: "b", BaseCommit: "2"}},
	}}
	a := record{Repository: "a", Order: 1, ID: "first", Base: "1", Intent: git.Intent{Branch: "repair/first"}, State: "open", MR: "mr-7"}
	second := record{Repository: "b", Order: 2, ID: "next", Base: "2", Intent: git.Intent{Branch: "repair/next"}, State: "creating"}
	if _, i, err := b.bind([]record{a, second}); err != nil || i != 1 {
		t.Fatal(i, err)
	}
	if _, _, err := b.bind([]record{second}); err == nil {
		t.Fatal("skipped repository")
	}
	second.State, second.MR = "open", "mr-8"
	if _, i, err := b.bind([]record{a, second}); err != nil || i != 2 || b.inputs[1].OperationID != second.ID {
		t.Fatal(i, err)
	}
	for _, edit := range []func(*record){
		func(r *record) { r.State = "stopped" }, func(r *record) { r.State = "creating" }, func(r *record) { r.Base = "stale" }, func(r *record) { r.MR = "" }, func(r *record) { r.Repository = "b" }, func(r *record) { r.ID = "mismatch" },
	} {
		bad := a
		edit(&bad)
		if _, _, err := b.bind([]record{bad, second}); err == nil {
			t.Fatal("invalid prefix", bad)
		}
	}
}
