package analytics

import (
	"math"
	"sort"
	"strings"
	"time"
)

type attemptKey struct{ ticket, id string }
type attempt struct {
	queued, started                               time.Time
	ended, billable, eligible, hasCost, hasTokens bool
}

type charge struct {
	amount float64
	cases  map[string]bool
}

type attemptLog struct {
	attempts                              map[attemptKey]*attempt
	queue, execution                      sample
	failed, terminated, canceled, retries int
	tokens                                float64
	costs                                 map[string]*charge
}

func (l *attemptLog) record(e Event, in bool) bool {
	switch e.Kind {
	case "retried":
		if in {
			l.retries++
		}
		return true
	case "queued", "started", "succeeded", "failed", "canceled", "receipt":
	default:
		return false
	}
	if e.AttemptID == "" {
		return true
	}
	if l.attempts == nil {
		l.attempts = map[attemptKey]*attempt{}
	}
	key := attemptKey{e.CaseID, e.AttemptID}
	a := l.attempts[key]
	if a == nil {
		l.attempts[key] = &attempt{}
		a = l.attempts[key]
	}
	a.billable = a.billable || e.Billable
	switch e.Kind {
	case "receipt":
		if in {
			a.eligible = true
			l.receipt(a, e)
		}
	case "queued":
		if !a.ended && a.queued.IsZero() && a.started.IsZero() {
			a.queued = e.At
		}
	case "started":
		if !a.ended && a.started.IsZero() {
			a.started = e.At
			if in {
				l.queue.duration(a.queued, e.At)
			}
		}
	default:
		if a.ended {
			return true
		}
		a.ended = true
		if in {
			a.eligible = true
			l.terminated++
			l.execution.duration(a.started, e.At)
			if e.Kind == "failed" {
				l.failed++
			}
			if e.Kind == "canceled" {
				l.canceled++
			}
		}
	}
	return true
}

func (l *attemptLog) receipt(a *attempt, e Event) {
	if e.Tokens != nil && *e.Tokens >= 0 {
		a.hasTokens = true
		l.tokens += float64(*e.Tokens)
	}
	currency := strings.ToUpper(strings.TrimSpace(e.Currency))
	if e.Cost == nil || currency == "" || *e.Cost < 0 || math.IsNaN(*e.Cost) || math.IsInf(*e.Cost, 0) {
		return
	}
	a.hasCost = true
	if l.costs == nil {
		l.costs = map[string]*charge{}
	}
	c := l.costs[currency]
	if c == nil {
		c = &charge{cases: map[string]bool{}}
		l.costs[currency] = c
	}
	c.amount += *e.Cost
	c.cases[e.CaseID] = true
}

func (l *attemptLog) emit(r *report) {
	l.queue.emit(r, "queue_seconds")
	l.execution.emit(r, "execution_seconds")
	r.rate("failure_rate", l.failed, l.terminated)
	r.count("canceled", l.canceled)
	r.count("retries", l.retries)
	var billable, priced, tokenized, eligible int
	for _, a := range l.attempts {
		if !a.eligible {
			continue
		}
		eligible++
		if a.hasTokens {
			tokenized++
		}
		if a.billable {
			billable++
			if a.hasCost {
				priced++
			}
		}
	}
	r.add("tokens", "all", "tokens", l.tokens, 1).coverage(tokenized, eligible)
	coverage := r.rate("cost_coverage", priced, billable).Value
	if len(l.costs) == 0 {
		for _, name := range []string{"cost", "cost_per_case"} {
			*r = append(*r, Metric{Name: name, Group: "all", Unit: "currency", Coverage: coverage})
		}
		return
	}
	currencies := make([]string, 0, len(l.costs))
	for currency := range l.costs {
		currencies = append(currencies, currency)
	}
	sort.Strings(currencies)
	for _, currency := range currencies {
		c := l.costs[currency]
		group := "currency:" + currency
		r.add("cost", group, currency, c.amount, 1).Coverage = coverage
		r.add("cost_per_case", group, currency, c.amount, float64(len(c.cases))).Coverage = coverage
	}
}
