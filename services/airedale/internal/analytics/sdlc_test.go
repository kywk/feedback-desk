package analytics

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestSDLCReplay(t *testing.T) {
	start := time.Unix(0, 0)
	makeEvent := func(id, kind string, n int) SDLCEvent {
		return SDLCEvent{Event: Event{ID: id, Kind: kind, At: start.Add(time.Duration(n) * time.Second), CaseID: "case", AttemptID: id, Billable: true, Currency: "TWD"}}
	}
	events := []SDLCEvent{makeEvent("open", "accepted", 0), makeEvent("start", "working", 3), makeEvent("done", "delivered", 10), makeEvent("again", "delivered", 11), makeEvent("expired", "closed", 12), makeEvent("late", "acceptance", 20)}
	a := makeEvent("a", "succeeded", 13)
	a.Skills = []string{"s", "s"}
	b := makeEvent("b", "failed", 14)
	b.Skills = []string{"s"}
	c := makeEvent("c", "canceled", 15)
	stale := makeEvent("old", "receipt", 11)
	stale.AttemptID = "a"
	stale.Micros = new(int64(42))
	aBill := makeEvent("final", "receipt", 16)
	aBill.AttemptID = "a"
	aBill.Micros = new(int64)
	aBill.Tokens = new(int64(9))
	missing := makeEvent("missing", "receipt", 16)
	missing.AttemptID = "b"
	other := makeEvent("other", "receipt", 17)
	other.Currency = "USD"
	other.Micros = new(int64(123))
	events = append(events, a, b, c, a, stale, aBill, missing, other, other)
	replay := func() ([]MetricRow, []CostRow) {
		return ReplaySDLC(events, start.Add(10*time.Second), start.Add(20*time.Second))
	}
	rows, costs := replay()
	slices.Reverse(events)
	rows2, costs2 := replay()
	if !reflect.DeepEqual(rows, rows2) || !reflect.DeepEqual(costs, costs2) {
		t.Fatal("order-dependent replay")
	}
	if len(costs) != 2 || costs[0].Currency != "TWD" || *costs[0].KnownMicros != 0 || costs[0].TotalMicros != nil || *costs[0].Coverage != .5 || *costs[1].TotalMicros != 123 {
		t.Fatal(costs)
	}
	want := map[string]float64{"completed": 1, "lead_seconds": 10, "cycle_seconds": 7, "closed": 1, "acceptance_passed": 0, "agent_success_rate": .5, "skill_uses": 2, "skill_success_rate": .5, "tokens": 9}
	for _, r := range rows {
		if r.Group != "" {
			continue
		}
		if n, ok := want[r.Name]; ok {
			if r.Value == nil || *r.Value != n {
				t.Fatal(r)
			}
			delete(want, r.Name)
		}
		if r.Name == "acceptance_rate" && (r.Value != nil || r.Denominator != 0) {
			t.Fatal(r)
		}
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}
