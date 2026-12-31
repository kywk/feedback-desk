package analytics

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

type MetricRow struct {
	Section     string   `json:"section"`
	Name        string   `json:"name"`
	Definition  string   `json:"definition"`
	Group       string   `json:"groupId,omitempty"`
	Unit        string   `json:"unit"`
	Numerator   *int64   `json:"numerator"`
	Denominator int64    `json:"denominator"`
	Value       *float64 `json:"value"`
}

type CostRow struct {
	Currency    string   `json:"currency"`
	Known       int64    `json:"known"`
	Unknown     int64    `json:"unknown"`
	KnownMicros *int64   `json:"knownMicros"`
	TotalMicros *int64   `json:"totalMicros"`
	Coverage    *float64 `json:"coverage"`
}

type SDLCEvent struct {
	Event
	Group   string
	Skills  []string
	Micros  *int64
	Seconds int64
}

type tally struct{ n, d int64 }
type dimension struct{ name, group string }
type ledger struct {
	values map[dimension]tally
	costs  map[string]*CostRow
}

func (l ledger) add(name, group string, n, d int64) {
	key := dimension{name, group}
	v := l.values[key]
	v.n += n
	v.d += d
	l.values[key] = v
	if group != "" {
		l.add(name, "", n, d)
	}
}

func (l ledger) bill(e SDLCEvent) {
	if e.Tokens != nil {
		l.add("tokens", "", *e.Tokens, 1)
	}
	currency := e.Currency
	// XXX denotes unspecified currency. Never mix unlabelled receipts with
	// a site's configured currency, or infer charges from a reservation.
	if currency == "" {
		currency = "XXX"
	}
	c := l.costs[currency]
	if c == nil {
		c = &CostRow{Currency: currency}
		l.costs[currency] = c
	}
	if e.Micros == nil && e.Cost != nil {
		e.Micros = new(int64(math.Round(*e.Cost * 1e6)))
	}
	if e.Micros == nil {
		c.Unknown++
	} else {
		if c.KnownMicros == nil {
			c.KnownMicros = new(int64)
		}
		c.Known++
		*c.KnownMicros += *e.Micros
	}
}

func (l ledger) attempt(e SDLCEvent) {
	success := int64(0)
	terminal := e.Kind == "succeeded" || e.Kind == "failed"
	if e.Kind == "succeeded" {
		success = 1
	}
	if terminal {
		l.add("agent_successes", e.Group, success, 1)
		l.add("agent_failures", e.Group, 1-success, 1)
		l.add("agent_success_rate", e.Group, success, 1)
	}
	used := map[string]bool{}
	for _, skill := range e.Skills {
		if !used[skill] {
			used[skill] = true
			l.add("skill_uses", skill, 1, 1)
			if terminal {
				l.add("skill_success_rate", skill, success, 1)
			}
		}
	}
}

var definitions = []struct{ section, name, text string }{
	{"delivery", "lead_seconds", "受理或重開至該輪首次全案交付的平均秒數"},
	{"delivery", "cycle_seconds", "首次開工至該輪首次全案交付的平均秒數"},
	{"delivery", "completed", "首次全案交付的輪次數"},
	{"delivery", "closed", "來源結案事件數，含逾期"},
	{"delivery", "stage_seconds", "已結束節點造訪的平均秒數"},
	{"delivery", "stage_returns", "退回節點的次數"},
	{"human", "wait_seconds", "已解除人工等待的平均秒數"},
	{"human", "takeovers", "有效人工接手次數"},
	{"agent", "agent_successes", "成功終止的嘗試數"},
	{"agent", "agent_failures", "失敗終止的嘗試數"},
	{"agent", "agent_success_rate", "成功嘗試占成功與失敗嘗試的比例"},
	{"usage", "tokens", "計費嘗試最終可信收據的已知 Token 合計"},
	{"quality", "verification_rate", "通過驗證的修復輪次占已完成修復輪次的比例"},
	{"quality", "acceptance_passed", "明確驗收通過的輪次數"},
	{"quality", "acceptance_rate", "明確通過占明確通過與未通過輪次的比例"},
	{"knowledge", "skill_uses", "每次嘗試使用每個技能版本計一次"},
	{"knowledge", "skill_success_rate", "使用技能後成功的嘗試占使用後成功與失敗嘗試的比例"},
	{"knowledge", "memory_references", "每次執行引用每個記憶版本計一次"},
	{"knowledge", "memory_adoptions", "已採納的記憶提案數"},
	{"knowledge", "memory_expired", "記憶版本過期事件數"},
}

func (l ledger) result() ([]MetricRow, []CostRow) {
	rows := []MetricRow{}
	for _, def := range definitions {
		groups := []string{""}
		for key := range l.values {
			if key.name == def.name && key.group != "" {
				groups = append(groups, key.group)
			}
		}
		slices.Sort(groups)
		for _, g := range groups {
			v := l.values[dimension{def.name, g}]
			m := MetricRow{Section: def.section, Name: def.name, Definition: def.text, Group: g, Unit: "count", Denominator: 1}
			switch {
			case strings.HasSuffix(def.name, "_rate"):
				m.Unit = "ratio"
				m.Denominator = v.d
			case strings.HasSuffix(def.name, "_seconds"):
				m.Unit = "seconds"
				m.Denominator = v.d
			case def.name == "tokens":
				m.Unit = "tokens"
			}
			if m.Unit == "count" || v.d > 0 {
				m.Numerator = &v.n
				m.Value = new(float64(v.n) / float64(m.Denominator))
			}
			rows = append(rows, m)
		}
	}
	costs := []CostRow{}
	for _, key := range slices.Sorted(maps.Keys(l.costs)) {
		c := *l.costs[key]
		if c.Unknown == 0 {
			c.TotalMicros = c.KnownMicros
		}
		c.Coverage = new(float64(c.Known) / float64(c.Known+c.Unknown))
		costs = append(costs, c)
	}
	return rows, costs
}

type deliveryRound struct {
	accepted, started             time.Time
	delivered, answered, repaired bool
}

// ReplaySDLC consumes only authorized facts. Period boundaries apply to
// endpoints. Earlier transitions still determine the current round.
func ReplaySDLC(events []SDLCEvent, from, until time.Time) ([]MetricRow, []CostRow) {
	l := ledger{map[dimension]tally{}, map[string]*CostRow{}}
	ordered := slices.Clone(events)
	slices.SortFunc(ordered, func(a, b SDLCEvent) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Seq, b.Seq), strings.Compare(a.ID, b.ID))
	})
	rounds := map[string]*deliveryRound{}
	seen := map[string]bool{}
	attempts := map[string]bool{}
	receipts := map[string]SDLCEvent{}
	for _, e := range ordered {
		if !e.At.Before(until) {
			break
		}
		if e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		in := !e.At.Before(from)
		r := rounds[e.CaseID]
		if r == nil {
			r = &deliveryRound{}
			rounds[e.CaseID] = r
		}
		switch e.Kind {
		case "accepted", "reopened":
			rounds[e.CaseID] = &deliveryRound{accepted: e.At}
		case "started", "working":
			if r.started.IsZero() {
				r.started = e.At
			}
		case "delivered":
			if !r.delivered && in {
				l.add("completed", "", 1, 1)
				for name, start := range map[string]time.Time{"lead_seconds": r.accepted, "cycle_seconds": r.started} {
					if !start.IsZero() && !start.After(e.At) {
						l.add(name, "", int64(e.At.Sub(start)/time.Second), 1)
					}
				}
			}
			r.delivered = true
		case "acceptance":
			if !r.answered && in {
				var passed int64
				if e.Reason == "passed" {
					passed = 1
				}
				l.add("acceptance_passed", "", passed, 1)
				l.add("acceptance_rate", "", passed, 1)
			}
			r.answered = true
		case "repair_completed":
			if !r.repaired && in {
				var verified int64
				if e.Reason == "verified" {
					verified = 1
				}
				l.add("verification_rate", "", verified, 1)
			}
			r.repaired = true
		case "receipt":
			if e.Billable {
				receipts[e.AttemptID] = e
			}
		case "failed", "succeeded", "canceled", "other_terminal":
			if !attempts[e.AttemptID] && in {
				l.attempt(e)
			}
			attempts[e.AttemptID] = true
		case "stage_seconds", "wait_seconds":
			if in {
				l.add(e.Kind, e.Group, e.Seconds, 1)
			}
		case "taken_over", "closed", "stage_returns", "memory_references", "memory_adoptions", "memory_expired":
			if in {
				name := e.Kind
				if name == "taken_over" {
					name = "takeovers"
				}
				l.add(name, e.Group, 1, 1)
			}
		}
	}
	for _, e := range receipts {
		if !e.At.Before(from) {
			l.bill(e)
		}
	}
	return l.result()
}
