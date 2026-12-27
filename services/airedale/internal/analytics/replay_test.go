package analytics

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

var from = time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
var until = from.Add(time.Minute)

func ev(ticket string, sec int, kind string) Event {
	return Event{ID: fmt.Sprintf("%s:%d:%s", ticket, sec, kind), CaseID: ticket, Kind: kind, At: from.Add(time.Duration(sec) * time.Second).UTC()}
}
func reason(e Event, s string) Event { e.Reason = s; return e }
func metric(t *testing.T, ms []Metric, name string, groups ...string) Metric {
	t.Helper()
	group := "all"
	if len(groups) > 0 {
		group = groups[0]
	}
	for _, m := range ms {
		if m.Name == name && m.Group == group {
			return m
		}
	}
	t.Fatalf("missing %s/%s", name, group)
	return Metric{}
}
func check(t *testing.T, m Metric, n, d float64) {
	t.Helper()
	if m.Numerator == nil || m.Denominator == nil || *m.Numerator != n || *m.Denominator != d ||
		(d == 0 && m.Value != nil) || (d > 0 && (m.Value == nil || *m.Value != n/d)) {
		b, _ := json.Marshal(m)
		t.Errorf("want %v/%v, got %s", n, d, b)
	}
}
func cover(t *testing.T, m Metric, want float64) {
	t.Helper()
	if m.Coverage == nil || *m.Coverage != want {
		t.Errorf("%s coverage want %v", m.Name, want)
	}
}

func TestPeriodAndSequence(t *testing.T) {
	closed, reopened := ev("a", 10, "closed"), ev("a", 10, "reopened")
	closed.Seq, reopened.Seq = 1, 2
	classify := ev("a", 1, "classified")
	classify.Type, classify.Severity, classify.Product = "bug", "S3", "p"
	update := ev("a", 2, "classified")
	update.Severity = "S1"
	events := []Event{
		ev("a", 0, "accepted"), ev("a", 3, "accepted"), classify, update, closed, reopened, reopened,
		ev("a", 60, "closed"), ev("b", -5, "accepted"), ev("b", 3, "triaged"),
		ev("c", -1, "accepted"), reason(ev("c", 4, "closed"), "expired"), ev("c", 5, "closed"),
		ev("d", 1, "imported"), ev("d", 4, "closed"), reason(ev("e", 1, "imported"), "closed"),
		ev("f", 60, "accepted"), ev("g", 1, "reopened"), ev("z", -5, "accepted"), ev("z", -2, "closed"),
	}
	slices.Reverse(events)
	before := slices.Clone(events)
	ms := Replay(events, from, until)
	if !reflect.DeepEqual(events, before) {
		t.Fatal("mutated input")
	}
	for k, n := range map[string]float64{"new": 1, "active": 2, "closed": 3, "reopened": 1, "expired": 1, "confirmed": 0} {
		check(t, metric(t, ms, k), n, 1)
	}
	check(t, metric(t, ms, "triage_rate"), 0, 2)
	check(t, metric(t, ms, "resolution_rate"), 0, 0)
	handling := metric(t, ms, "handling_seconds")
	check(t, handling, 15, 2)
	cover(t, handling, 2.0/3)
	for _, g := range []string{"type:bug", "product:p", "severity:S1"} {
		check(t, metric(t, ms, "distribution", g), 1, 4)
	}
}

func TestRoundCohortAndDecisions(t *testing.T) {
	var events []Event
	for i, k := range []string{"accepted", "triaged", "triaged", "corrected", "corrected", "taken_over", "retriaged", "auto_answered", "unresolved", "reopened", "triaged", "overturned", "resolved", "closed"} {
		events = append(events, ev("a", i, k))
	}
	events[len(events)-1].Reason = "confirmed"
	events = append(events, ev("b", 1, "accepted"), ev("b", 2, "assistance"), ev("b", 3, "corrected"), reason(ev("b", 4, "closed"), "expired"), ev("b", 5, "triaged"),
		ev("c", 1, "accepted"), ev("c", 60, "resolved"),
		reason(ev("c", 2, "repair_completed"), "verified"), reason(ev("c", 3, "repair_completed"), "failed"),
		reason(ev("c", 4, "review_decided"), "returned"), reason(ev("c", 5, "review_decided"), "approved"), reason(ev("c", 6, "review_decided"), "pending"),
		reason(ev("c", 7, "acceptance"), "passed"), reason(ev("c", 8, "acceptance"), "rejected"), reason(ev("c", 9, "acceptance"), "help"))
	ms := Replay(events, from, until)
	check(t, metric(t, ms, "triage_rate"), 2, 4)
	for _, k := range []string{"takeover_rate", "auto_answer_rate", "retriage_rate"} {
		check(t, metric(t, ms, k), 1, 4)
	}
	for _, k := range []string{"correction_rate", "overturn_rate", "resolution_rate", "repair_success_rate", "review_return_rate", "acceptance_rate"} {
		check(t, metric(t, ms, k), 1, 2)
	}
	check(t, metric(t, ms, "confirmed"), 1, 1)
	check(t, metric(t, ms, "closed"), 2, 1)
	check(t, metric(t, ms, "handling_seconds"), 16, 3)
}

func TestEmptyEvidence(t *testing.T) {
	ms := Replay(nil, from, until)
	for _, name := range []string{"tokens", "cost", "cost_per_case", "queue_seconds", "execution_seconds", "handling_seconds", "resolution_rate", "failure_rate", "cost_coverage"} {
		m := metric(t, ms, name)
		if m.Value != nil || m.Coverage != nil {
			t.Errorf("expected no data for %s", name)
		}
	}
	check(t, metric(t, ms, "new"), 0, 1)
}

func TestOverturnRequiresJudgment(t *testing.T) {
	events := []Event{ev("a", 0, "accepted"), ev("a", 1, "triaged"), ev("a", 2, "corrected")}
	m := metric(t, Replay(events, from, until), "overturn_rate")
	if m.Value != nil || m.Numerator != nil || *m.Denominator != 1 {
		t.Fatal("correction is not evidence of overturn")
	}
	check(t, metric(t, Replay(append(events, ev("a", 3, "upheld")), from, until), "overturn_rate"), 0, 1)
}

func attemptEvent(ticket, id string, sec int, kind string) Event {
	e := ev(ticket, sec, kind)
	e.AttemptID = id
	e.ID += ":" + id
	e.Billable = true
	return e
}
func receipt(ticket, id string, sec int, unit string, cost float64, tokens int64) Event {
	e := attemptEvent(ticket, id, sec, "receipt")
	e.Currency, e.Cost, e.Tokens = unit, &cost, &tokens
	return e
}

func TestAttemptsAndReceipts(t *testing.T) {
	usd := receipt("a", "1", 4, "usd", 2, 10)
	cancel := attemptEvent("a", "2", 9, "canceled")
	cancel.Billable = false
	events := []Event{
		attemptEvent("a", "1", -2, "queued"), ev("a", 0, "accepted"), attemptEvent("a", "1", 1, "started"),
		attemptEvent("a", "1", 4, "failed"), attemptEvent("a", "1", 5, "failed"), usd, usd,
		attemptEvent("a", "2", 5, "retried"), ev("a", 8, "closed"), cancel,
		attemptEvent("b", "1", 2, "started"), attemptEvent("b", "1", 7, "succeeded"), receipt("b", "1", 7, "USD", 0, 0),
		attemptEvent("b", "2", 8, "succeeded"), receipt("b", "2", 8, "USD", 4, 5),
		attemptEvent("b", "3", 9, "succeeded"), receipt("b", "3", 9, "EUR", 1, 1),
		attemptEvent("b", "4", 10, "succeeded"), receipt("b", "4", 60, "USD", 5, 5),
	}
	ms := Replay(events, from, until)
	check(t, metric(t, ms, "failure_rate"), 1, 6)
	check(t, metric(t, ms, "canceled"), 1, 1)
	check(t, metric(t, ms, "retries"), 1, 1)
	check(t, metric(t, ms, "queue_seconds"), 3, 1)
	check(t, metric(t, ms, "execution_seconds"), 8, 2)
	cover(t, metric(t, ms, "queue_seconds"), 0.5)
	cover(t, metric(t, ms, "execution_seconds"), 2.0/6)
	check(t, metric(t, ms, "tokens"), 16, 1)
	check(t, metric(t, ms, "cost_coverage"), 4, 5)
	check(t, metric(t, ms, "cost", "currency:USD"), 6, 1)
	check(t, metric(t, ms, "cost_per_case", "currency:USD"), 6, 2)
	check(t, metric(t, ms, "cost_per_case", "currency:EUR"), 1, 1)
	cover(t, metric(t, ms, "cost", "currency:EUR"), 0.8)
}

func TestMissingVersusZero(t *testing.T) {
	events := []Event{attemptEvent("a", "1", 1, "succeeded"), attemptEvent("a", "1", 1, "receipt")}
	ms := Replay(events, from, until)
	check(t, metric(t, ms, "cost_coverage"), 0, 1)
	for _, k := range []string{"cost", "tokens", "cost_per_case"} {
		m := metric(t, ms, k)
		if m.Value != nil || m.Numerator != nil {
			t.Errorf("missing %s", k)
		}
		cover(t, m, 0)
	}
	events[1] = receipt("a", "1", 1, "USD", 0, 0)
	ms = Replay(events, from, until)
	check(t, metric(t, ms, "cost_coverage"), 1, 1)
	check(t, metric(t, ms, "cost", "currency:USD"), 0, 1)
	check(t, metric(t, ms, "tokens"), 0, 1)
}
