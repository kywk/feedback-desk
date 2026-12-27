package api

import (
	"testing"
	"time"

	"airedale/internal/analytics"
)

func TestReportProjectionRounds(t *testing.T) {
	at := time.Unix(10, 0)
	source := func(id, kind, outcome, reason string, seq int64) reportSource {
		return reportSource{Event: analytics.Event{ID: id, CaseID: "case", At: at, Seq: seq, Kind: kind, Reason: reason}, outcome: outcome}
	}
	events := source("1", "ticket.created", "", "", 1).appendTo(nil)
	events = source("2", "ticket.reopened", "unresolved", "", 2).appendTo(events)
	events = source("3", "ticket.closed", "resolved", "", 3).appendTo(events)
	want := []string{"accepted", "unresolved", "acceptance", "reopened", "resolved", "acceptance", "closed"}
	if len(events) != len(want) {
		t.Fatal(events)
	}
	for i, e := range events {
		if e.Kind != want[i] || i > 0 && e.Seq <= events[i-1].Seq {
			t.Fatal(events)
		}
	}
	if events[2].Reason != "rejected" || events[5].Reason != "passed" || events[6].Reason != "confirmed" {
		t.Fatal(events)
	}
	history := source("4", "ticket.created", "", "history_closed", 1).appendTo(nil)
	history = source("5", "ticket.closed", "", "history_closed", 2).appendTo(history)
	if len(history) != 1 || history[0].Kind != "imported" || history[0].Reason != "closed" {
		t.Fatal(history)
	}
}

func TestReportProjectionReceipt(t *testing.T) {
	at := time.Unix(10, 0)
	end := at.Add(time.Minute)
	a := reportAttempt{Event: analytics.Event{AttemptID: "attempt", CaseID: "case", At: at, Billable: true, Currency: "USD"}, start: &at, end: &end, terminal: "failed", retry: true}
	if events := a.appendTo(nil, end); len(events) != 3 {
		t.Fatal(events)
	}
	events := a.appendTo(nil, end.Add(time.Second))
	if len(events) != 5 || events[4].Kind != "receipt" || events[4].Cost != nil || !events[4].Billable {
		t.Fatal(events)
	}
	zero := 0.0
	a.Cost = &zero
	events = a.appendTo(nil, end.Add(time.Second))
	if events[4].Cost == nil || *events[4].Cost != 0 || events[0].Cost != nil {
		t.Fatal(events)
	}
}
