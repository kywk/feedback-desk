package intake_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"collie/internal/adapters"
	"collie/internal/intake"
)

type source struct {
	conn    adapters.Connection
	caps    adapters.Capabilities
	ticket  adapters.Ticket
	actor   adapters.Actor
	offline error
	writes  int
}

func (s *source) Connection() adapters.Connection                                { return s.conn }
func (s *source) GetCapabilities(context.Context) (adapters.Capabilities, error) { return s.caps, nil }
func (s *source) GetTicket(context.Context, string) (adapters.Ticket, error) {
	return s.ticket, s.offline
}
func (s *source) ResolveActor(context.Context, adapters.Event) (adapters.Actor, error) {
	return s.actor, nil
}
func (s *source) PostComment(_ context.Context, t adapters.Target, v adapters.Visibility, _ string) (adapters.Receipt, error) {
	s.writes++
	return adapters.Receipt{ExternalID: t.OperationKey + string(v)}, nil
}
func (s *source) TransitionStatus(context.Context, adapters.Target, string) (adapters.Receipt, error) {
	s.writes++
	return adapters.Receipt{ExternalID: "transition"}, nil
}
func (s *source) UpdateFields(context.Context, adapters.Target, map[string]string) (adapters.Receipt, error) {
	s.writes++
	return adapters.Receipt{ExternalID: "update"}, nil
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("../../contracts/events/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func setup(t *testing.T, ch intake.Channel) (*source, intake.Normalized, intake.Rules) {
	t.Helper()
	e, err := intake.DecodeEvent(fixture(t, "valid"))
	if err != nil {
		t.Fatal(err)
	}
	scope := adapters.Scope{OrganizationID: "org", ProjectID: "project", SourceInstance: "site-" + string(ch)}
	conn := adapters.Connection{Scope: scope, ID: "conn-" + string(ch), ServiceAccountID: "ai"}
	full := ch == intake.Push
	s := &source{
		conn: conn,
		caps: adapters.Capabilities{
			ReadTicket: true, ReadComments: true, Events: full, Polling: true,
			PublicComment: true, InternalComment: full, Transitions: full, Fields: full, ConditionalWrite: full,
		},
		ticket: adapters.Ticket{
			Scope: scope, ExternalID: e.ExternalID, Revision: "43", AuthorID: "reporter", Status: "open",
			Type: "bug", Labels: []string{"triage"}, Visibility: adapters.Public, Active: true, AllowedTransitions: []string{"start"},
		},
		actor: adapters.Actor{Scope: scope, AccountID: "reporter", Visibility: adapters.Public},
	}
	n, err := intake.Normalize(conn, s.caps, ch, e)
	if err != nil {
		t.Fatal(err)
	}
	return s, n, intake.Rules{Connection: conn, Marker: "triage", EnabledAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func TestContract(t *testing.T) {
	good := strings.TrimSpace(string(fixture(t, "valid")))
	for _, raw := range []string{
		string(fixture(t, "invalid")),
		good + "{}",
		good[:len(good)-1] + ",\"event_id\":\"x\"}",
		strings.Replace(good, "event_id", "EVENT_ID", 1),
		strings.Replace(good, "ev_003", strings.Repeat("a", 257), 1),
		strings.Replace(good, "comment.created", "approve", 1),
		strings.Replace(good, `,"comment_id":"c_3"`, "", 1),
		strings.Replace(good, "2026-", "bad-", 1),
	} {
		if _, err := intake.DecodeEvent([]byte(raw)); err == nil {
			t.Error("accepted invalid event", raw)
		}
	}
}

func TestIdentity(t *testing.T) {
	s, n, _ := setup(t, intake.Push)
	limited, other, _ := setup(t, intake.Poll)
	if n.Event.ExternalID != other.Event.ExternalID || n.Connection.SourceInstance == other.Connection.SourceInstance {
		t.Fatal("site identity lost")
	}
	if _, err := intake.Normalize(limited.conn, limited.caps, intake.Push, n.Event); err == nil {
		t.Fatal("unsupported channel")
	}
	for _, ch := range []intake.Channel{intake.Push, intake.Poll} {
		a, err := intake.Normalize(s.conn, s.caps, ch, n.Event)
		if err != nil {
			t.Fatal(err)
		}
		e := n.Event
		e.OccurredAt = "2026-12-12T08:15:20+08:00"
		b, err := intake.Normalize(s.conn, s.caps, ch, e)
		if err != nil || a != b {
			t.Fatal("unstable replay")
		}
		e.SourceRevision = "44"
		b, err = intake.Normalize(s.conn, s.caps, ch, e)
		if err != nil || a.Digest == b.Digest || (a.Event.EventID == b.Event.EventID) != (ch == intake.Push) {
			t.Fatal("revision conflict lost")
		}
	}
}

func TestEvaluate(t *testing.T) {
	for _, ch := range []intake.Channel{intake.Push, intake.Poll} {
		t.Run(string(ch), func(t *testing.T) {
			s, n, r := setup(t, ch)
			check := func(want bool, denied bool) {
				t.Helper()
				d, err := intake.Evaluate(t.Context(), s, n, r)
				if (err != nil) != denied || d.Analyze != want || want && (d.Revision != "43" || d.ActorID != s.actor.AccountID) {
					t.Fatalf("decision %+v err %v", d, err)
				}
			}
			check(true, false)
			s.actor.AccountID = s.conn.ServiceAccountID
			check(false, false)
			s.actor.AccountID = "other"
			check(false, false)
			s.actor.AccountID = "reporter"
			s.actor.Visibility = ""
			check(false, true)
			s.actor.Visibility = adapters.Public
			s.actor.OrganizationID = "other"
			check(false, true)
			s.actor.Scope = s.conn.Scope
			s.ticket.ProjectID = "other"
			check(false, true)
			s.ticket.Scope = s.conn.Scope
			s.ticket.Active = false
			check(false, false)
			s.ticket.Active = true
			r.EnabledAt = r.EnabledAt.AddDate(1, 0, 0)
			check(false, false)
			r.IncludeHistory = true
			check(true, false)
			r.Marker = "missing"
			check(false, false)
			r.Mode = intake.Automatic
			check(true, false)
			r.ExcludedLabels = []string{"triage"}
			check(false, false)
			r.ExcludedLabels = nil
			r.Mode = intake.Manual
			check(false, false)
			e := n.Event
			e.Type = "analysis.requested"
			var err error
			n, err = intake.Normalize(s.conn, s.caps, ch, e)
			if err != nil {
				t.Fatal(err)
			}
			check(false, false)
			s.actor.CanRequestAnalysis = true
			check(true, false)
		})
	}
}

func TestWrites(t *testing.T) {
	for _, ch := range []intake.Channel{intake.Push, intake.Poll} {
		t.Run(string(ch), func(t *testing.T) {
			s, _, _ := setup(t, ch)
			target := adapters.Target{Scope: s.conn.Scope, ExternalID: s.ticket.ExternalID, ExpectedRevision: "43", OperationKey: "op"}
			access := adapters.WriteAccess{Connection: s.conn, PublicComment: true, InternalComment: true, Fields: []string{"label"}}
			post := func(v adapters.Visibility, want bool) {
				t.Helper()
				before := s.writes
				got, err := access.PostComment(t.Context(), s, target, v, "approved")
				if (err == nil) != want || want && (got.ExternalID != "op"+string(v) || s.writes != before+1) || !want && s.writes != before {
					t.Fatalf("post %q: %v", v, err)
				}
			}
			post(adapters.Public, true)
			post(adapters.Internal, ch == intake.Push)
			post("", false)
			s.ticket.Visibility = ""
			post(adapters.Public, false)
			post(adapters.Internal, false)
			s.ticket.Visibility = adapters.Internal
			post(adapters.Public, false)
			s.ticket.Visibility = adapters.Public
			s.offline = errors.New("offline")
			post(adapters.Public, false)
			s.offline = nil
			s.ticket.Active = false
			post(adapters.Public, false)
			s.ticket.Active = true
			s.ticket.Revision = "44"
			post(adapters.Public, false)
			s.ticket.Revision = "43"
			target.SourceInstance = "another"
			post(adapters.Public, false)
			target.Scope = s.conn.Scope
			before := s.writes
			if _, err := access.TransitionStatus(t.Context(), s, target, "start"); err == nil {
				t.Fatal("default transition")
			}
			access.Transitions = []string{"start", "close"}
			if _, err := access.TransitionStatus(t.Context(), s, target, "close"); err == nil {
				t.Fatal("invalid transition")
			}
			if _, err := access.UpdateFields(t.Context(), s, target, map[string]string{"approve": "true"}); err == nil || s.writes != before {
				t.Fatal("unauthorized write")
			}
			if _, err := access.TransitionStatus(t.Context(), s, target, "start"); (err == nil) != (ch == intake.Push) {
				t.Fatal("transition capability")
			}
			if _, err := access.UpdateFields(t.Context(), s, target, map[string]string{"label": "review"}); (err == nil) != (ch == intake.Push) {
				t.Fatal("field capability")
			}
		})
	}
}
