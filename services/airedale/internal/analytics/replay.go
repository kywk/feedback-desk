// Package analytics replays authorized, de-identified events without storage access.
package analytics

import (
	"sort"
	"time"
)

// Event IDs are unique across sources. Seq orders simultaneous source events.
// Receipt costs use major currency units. Nil means no observation.
type Event struct {
	ID, CaseID, Kind        string
	At                      time.Time
	Seq                     int64
	Type, Severity, Product string
	Reason                  string
	AttemptID               string
	Billable                bool
	Tokens                  *int64
	Cost                    *float64
	Currency                string
}

// Metric shares the report's [from, until) bounds. Totals use a unit denominator.
type Metric struct {
	Name        string   `json:"name"`
	Group       string   `json:"group"`
	Unit        string   `json:"unit"`
	Value       *float64 `json:"value"`
	Coverage    *float64 `json:"coverage"`
	Numerator   *float64 `json:"numerator"`
	Denominator *float64 `json:"denominator"`
}

type report []Metric

func (r *report) add(name, group, unit string, n, d float64) *Metric {
	m := Metric{Name: name, Group: group, Unit: unit, Numerator: &n, Denominator: &d}
	if d > 0 {
		v := n / d
		m.Value = &v
	}
	*r = append(*r, m)
	return &(*r)[len(*r)-1]
}

func (m *Metric) coverage(known, total int) {
	if total > 0 {
		v := float64(known) / float64(total)
		m.Coverage = &v
	}
	if known == 0 {
		m.Value = nil
		m.Numerator = nil
	}
}

func (r *report) count(name string, n int) { r.add(name, "all", "count", float64(n), 1) }
func (r *report) rate(name string, n, d int) *Metric {
	return r.add(name, "all", "ratio", float64(n), float64(d))
}

type sample struct {
	sum          float64
	known, total int
}

func (s *sample) duration(start, end time.Time) {
	s.total++
	if !start.IsZero() && !end.Before(start) {
		s.sum += end.Sub(start).Seconds()
		s.known++
	}
}
func (s sample) emit(r *report, name string) {
	r.add(name, "all", "seconds", s.sum, float64(s.known)).coverage(s.known, s.total)
}

type ticket struct {
	current    *round
	dimensions [3]string
	included   bool
}
type round struct {
	start    time.Time
	flags    map[string]bool
	response string
}
type totals struct {
	newCases, closed, reopened, expired, confirmed            int
	repairs, verified, reviews, returned, acceptances, passed int
	handling                                                  sample
	cohort                                                    []*round
	attempts                                                  attemptLog
}

// Replay expects one workspace's complete history filtered by current access.
// The caller resolves workspace calendar boundaries to instants before replay.
func Replay(events []Event, from, until time.Time) []Metric {
	ordered := append([]Event(nil), events...)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		return a.Seq < b.Seq
	})
	seen := map[string]bool{}
	cases := map[string]*ticket{}
	var t totals
	for _, e := range ordered {
		if !e.At.Before(until) {
			break
		}
		if e.ID == "" || seen[e.ID] || e.CaseID == "" || e.At.IsZero() {
			continue
		}
		seen[e.ID] = true
		c := cases[e.CaseID]
		in := !e.At.Before(from)
		switch e.Kind {
		case "accepted", "imported":
			if c != nil {
				continue
			}
			c = &ticket{}
			cases[e.CaseID] = c
			if e.Kind == "imported" && e.Reason == "closed" {
				continue
			}
			if in && e.Kind == "accepted" {
				t.newCases++
			}
			t.open(c, e, in)
		case "reopened":
			if c == nil {
				continue
			}
			// A negative response can begin a new round without a formal closure.
			if in {
				t.reopened++
				if c.current != nil {
					t.handling.duration(c.current.start, e.At)
				}
			}
			t.open(c, e, in)
		}
		// Dispatch may precede intake in one transaction, and cancellation
		// can settle after closure. Attempt events are already authorized.
		if t.attempts.record(e, in) || c == nil || c.current == nil {
			continue
		}
		if in {
			c.included = true
		}
		for i, v := range []string{e.Type, e.Severity, e.Product} {
			if v != "" {
				c.dimensions[i] = v
			}
		}
		t.apply(c, e, in)
	}
	var result report
	result.count("new", t.newCases)
	result.snapshot(cases)
	result.count("closed", t.closed)
	result.count("reopened", t.reopened)
	result.count("expired", t.expired)
	result.count("confirmed", t.confirmed)
	t.handling.emit(&result, "handling_seconds")
	result.quality(t.cohort)
	t.attempts.emit(&result)
	result.rate("repair_success_rate", t.verified, t.repairs)
	result.rate("review_return_rate", t.returned, t.reviews)
	result.rate("acceptance_rate", t.passed, t.acceptances)
	return result
}

func (t *totals) open(c *ticket, e Event, in bool) {
	c.current = &round{flags: map[string]bool{}}
	if e.Kind != "imported" {
		c.current.start = e.At
		if in {
			t.cohort = append(t.cohort, c.current)
		}
	}
}

func (t *totals) apply(c *ticket, e Event, in bool) {
	r := c.current
	switch e.Kind {
	case "closed":
		if in {
			t.closed++
			t.handling.duration(r.start, e.At)
			if e.Reason == "expired" {
				t.expired++
			}
		}
		if e.Reason == "confirmed" {
			t.respond(r, "resolved", in)
		}
		c.current = nil
	case "resolved", "unresolved":
		t.respond(r, e.Kind, in)
	case "triaged", "auto_answered", "taken_over", "corrected", "overturned", "upheld", "retriaged":
		r.flags[e.Kind] = true
	case "repair_completed":
		if in {
			t.repairs++
			if e.Reason == "verified" {
				t.verified++
			}
		}
	case "review_decided":
		if in && (e.Reason == "returned" || e.Reason == "approved") {
			t.reviews++
			if e.Reason == "returned" {
				t.returned++
			}
		}
	case "acceptance":
		if in && (e.Reason == "passed" || e.Reason == "rejected") {
			t.acceptances++
			if e.Reason == "passed" {
				t.passed++
			}
		}
	}
}

func (t *totals) respond(r *round, kind string, in bool) {
	if r.response != "" {
		return
	}
	r.response = kind
	if in && kind == "resolved" {
		t.confirmed++
	}
}

func (out *report) quality(cohort []*round) {
	counts := map[string]int{}
	for _, r := range cohort {
		for flag := range r.flags {
			if (flag == "corrected" || flag == "overturned" || flag == "upheld") && !r.flags["triaged"] {
				continue
			}
			counts[flag]++
		}
		counts[r.response]++
	}
	out.rate("triage_rate", counts["triaged"], len(cohort))
	out.rate("auto_answer_rate", counts["auto_answered"], len(cohort))
	out.rate("takeover_rate", counts["taken_over"], len(cohort))
	out.rate("correction_rate", counts["corrected"], counts["triaged"])
	overturn := out.rate("overturn_rate", counts["overturned"], counts["triaged"])
	// Without an explicit judgment there is no evidence of a zero rate.
	if counts["overturned"]+counts["upheld"] == 0 {
		overturn.Value, overturn.Numerator = nil, nil
	}
	out.rate("retriage_rate", counts["retriaged"], len(cohort))
	out.rate("resolution_rate", counts["resolved"], counts["resolved"]+counts["unresolved"])
}

// Distribute once per case active at the end or handled during the period.
func (out *report) snapshot(cases map[string]*ticket) {
	active, total := 0, 0
	groups := map[string]int{}
	for _, c := range cases {
		if c.current != nil {
			active++
		} else if !c.included {
			continue
		}
		total++
		for i, prefix := range []string{"type:", "severity:", "product:"} {
			value := c.dimensions[i]
			if value == "" {
				value = "unknown"
			}
			groups[prefix+value]++
		}
	}
	out.count("active", active)
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out.add("distribution", k, "ratio", float64(groups[k]), float64(total))
	}
}
