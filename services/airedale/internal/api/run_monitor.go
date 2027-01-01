package api

import (
	"strings"
	"time"
)

const runFields = "heartbeatSeconds missedHeartbeats leaseSeconds warnSeconds stallSeconds timeoutSeconds maxRetries sameErrorLimit unchangedFailureLimit roundTripLimit toolLimit maxDepth tokenLimit costLimitMicros"

func validateRunPolicy(parent object) {
	raw, ok := parent["runPolicy"]
	if !ok {
		return
	}
	p := workflowObject(raw)
	workflowFields(p, runFields, "")
	for _, k := range strings.Fields(runFields) {
		switch k {
		case "maxRetries", "maxDepth", "tokenLimit", "costLimitMicros":
			workflowNonnegative(p[k])
		default:
			sdlcPositive(p, k)
		}
		require(amount(p, k) <= 1<<53-1, 400)
		if strings.HasSuffix(k, "Seconds") {
			require(amount(p, k) <= 1<<33, 400)
		}
	}
	require(validRunPolicy(p), 400)
}
func validRunPolicy(p object) bool {
	interval := amount(p, "heartbeatSeconds")
	return interval > 0 && amount(p, "missedHeartbeats") > 0 &&
		amount(p, "missedHeartbeats") <= (amount(p, "leaseSeconds")-1)/interval &&
		amount(p, "warnSeconds") > 0 && amount(p, "warnSeconds") < amount(p, "stallSeconds") && amount(p, "timeoutSeconds") > 0
}
func (c *dispatchCatalog) runPolicy(stage, u object) object {
	p := object{"heartbeatSeconds": 30, "missedHeartbeats": 3, "leaseSeconds": 120, "warnSeconds": 600, "stallSeconds": 1200, "timeoutSeconds": 3600, "maxRetries": 2, "sameErrorLimit": 3, "unchangedFailureLimit": 3, "roundTripLimit": 3, "toolLimit": 100, "maxDepth": stage["maxDepth"], "tokenLimit": c.policy["workspaceTokens"], "costLimitMicros": c.policy["itemCostMicros"]}
	capAt := func(k string, n int64) { p[k] = min(amount(p, k), max(0, n)) }
	ws, node := dispatchMap(c.policy, "runPolicy"), dispatchMap(stage, "runPolicy")
	for k, v := range ws {
		p[k] = v
	}
	for k, v := range node {
		if ws == nil {
			p[k] = v
		} else {
			capAt(k, amount(node, k))
		}
	}
	for _, k := range []string{"timeoutSeconds", "maxDepth", "maxRetries"} {
		capAt(k, amount(stage, k))
	}
	limits := dispatchMap(u, "limits")
	if u == nil {
		limits = dispatchMap(c.nodes[stage["nodeId"].(string)], "limits")
	}
	for k, key := range map[string]string{"heartbeatSeconds": "heartbeatSeconds", "missedHeartbeats": "missedHeartbeats", "warnAfterSeconds": "warnSeconds", "stallSeconds": "stallSeconds", "totalSeconds": "timeoutSeconds", "maxRetries": "maxRetries", "maxRepeatedErrors": "sameErrorLimit", "maxTokens": "tokenLimit", "maxCostMicros": "costLimitMicros"} {
		if limits[k] != nil {
			capAt(key, amount(limits, k))
		}
	}
	capAt("timeoutSeconds", amount(c.policy, "itemSeconds")-amount(u, "seconds"))
	capAt("tokenLimit", amount(c.policy, "workspaceTokens")-amount(c.usage, "tokens")+amount(u, "usedTokens"))
	capAt("costLimitMicros", amount(c.policy, "itemCostMicros"))
	capAt("costLimitMicros", amount(c.policy, "workspaceCostMicros")-amount(c.usage, "cost")+amount(u, "usedCost"))
	capAt("costLimitMicros", amount(c.usage, "organizationCostMicros")-amount(c.usage, "spent")+amount(u, "usedCost"))
	return p
}

type runClock struct {
	Start     time.Time  `json:"startedAt"`
	Deadline  time.Time  `json:"deadlineAt"`
	Lease     time.Time  `json:"leaseExpiresAt"`
	Probe     time.Time  `json:"probeAt"`
	Warn      time.Time  `json:"warnAt"`
	Stall     time.Time  `json:"stallAt"`
	Heartbeat *time.Time `json:"lastHeartbeatAt,omitempty"`
	Progress  *time.Time `json:"lastProgressAt,omitempty"`
}

// Only monitor is mutable. The enclosing row pins the reservation, original
// context and acceptance. Query and Purpose identify one outstanding check.
type runMonitor struct {
	Dispatch                             *dispatchBinding `json:"Dispatch,omitempty"`
	State, Lease, Query, Purpose, Intent string
	Latest, Adapter, AdapterUser, Owner  string
	Revision, Sequence                   int64
	Cleanup, Result                      object
	Policy, Usage, Incident, Stop        object
	Clock                                *runClock
	Events                               []object
	Notification                         string
	Warned, Probed                       bool
	Seen                                 map[string]bool
	Errors                               map[string]int64
	Stage, Previous, Artifact, Failure   string
	End, Wait                            time.Time
}

func newMonitor(policy, u object, owner string) *runMonitor {
	usage := object{"elapsedSeconds": 0, "humanWaitSeconds": 0, "retries": 0, "reassignments": amount(u, "attempts"), "sameErrors": 0, "unchangedFailures": 0, "roundTrips": 0, "toolCalls": 0, "depth": amount(u, "depth"), "controlModelCalls": 0}
	return &runMonitor{State: "reserved", Revision: 1, Owner: owner, Policy: policy, Usage: usage, Events: []object{}, Seen: map[string]bool{}, Errors: map[string]int64{}}
}
func (m *runMonitor) duration(k string) time.Duration {
	return time.Duration(amount(m.Policy, k)) * time.Second
}
func (m *runMonitor) renew(now time.Time) {
	c := m.Clock
	c.Lease = now.Add(m.duration("leaseSeconds"))
	if c.Lease.After(c.Deadline) {
		c.Lease = c.Deadline
	}
	c.Probe = now.Add(m.duration("heartbeatSeconds") * time.Duration(amount(m.Policy, "missedHeartbeats")))
	m.Probed = false
}
func (m *runMonitor) progress(now time.Time) {
	m.Clock.Warn = now.Add(m.duration("warnSeconds"))
	m.Clock.Stall = now.Add(m.duration("stallSeconds"))
	m.Warned = false
}
func (m *runMonitor) accept(now time.Time, session string) {
	m.State, m.Lease, m.Adapter = "running", id(), session
	m.Clock = &runClock{Start: now, Deadline: now.Add(m.duration("timeoutSeconds"))}
	m.renew(now)
	m.progress(now)
}
func (m *runMonitor) event(now time.Time, kind string, data object) {
	m.Revision++
	data["revision"], data["recordedAt"], data["kind"] = m.Revision, now, kind
	m.Events = append(m.Events, data)
}
func (m *runMonitor) system(now time.Time, kind string) {
	m.event(now, kind, object{"evidenceId": id()})
}
func (m *runMonitor) notify(now time.Time, reason string) {
	if reason != "no_progress" {
		if m.Notification == reason {
			return
		}
		m.Notification = reason
	}
	m.event(now, "notified", object{"notificationId": id(), "reason": reason})
}
func (m *runMonitor) query(now time.Time, purpose string) {
	m.Query, m.Purpose = id(), purpose
	m.event(now, purpose+"_requested", object{"queryId": m.Query})
}
func (m *runMonitor) incident(now time.Time, code, reason string) {
	m.Incident = object{"code": code, "reason": reason}
	m.event(now, "incident", object{"incident": m.Incident})
}
func (m *runMonitor) limit() (string, string) {
	u := m.Usage
	for _, v := range []struct{ key, limit, reason string }{
		{"sameErrors", "sameErrorLimit", "repeated_error"}, {"unchangedFailures", "unchangedFailureLimit", "unchanged_test"}, {"roundTrips", "roundTripLimit", "round_trips"},
		{"toolCalls", "toolLimit", "tools"}, {"tokens", "tokenLimit", "tokens"}, {"costMicros", "costLimitMicros", "cost"}, {"depth", "maxDepth", "depth"}, {"retries", "maxRetries", "retries"}} {
		n := amount(u, v.key)
		if v.key == "depth" || v.key == "retries" {
			if n <= amount(m.Policy, v.limit) {
				continue
			}
		} else if u[v.key] == nil || n < amount(m.Policy, v.limit) {
			continue
		}
		if v.key == "sameErrors" || v.key == "unchangedFailures" || v.key == "roundTrips" {
			return "STALLED", v.reason
		}
		return "BUDGET_EXCEEDED", v.reason
	}
	return "", ""
}

// Facts are operator-attested deltas and content identities, never caller
// counters. A new sequence alone cannot refresh a checkpoint.
func (m *runMonitor) account(now time.Time, s, f object) bool {
	u := m.Usage
	for _, k := range []string{"tokens", "costMicros"} {
		if f[k] != nil {
			n := amount(f, k)
			require(n >= 0 && n <= 1<<53-1, 409)
			u[k] = amount(u, k) + n
		}
	}
	if f["depth"] != nil {
		u["depth"] = max(amount(u, "depth"), amount(f, "depth"))
	}
	if s["kind"] == "error" {
		k := s["errorId"].(string)
		m.Errors[k]++
		u["sameErrors"] = max(amount(u, "sameErrors"), m.Errors[k])
		if f["temporary"] == true {
			u["retries"] = amount(u, "retries") + 1
		}
		return false
	}
	if s["kind"] != "progress" {
		return false
	}
	source := s["source"].(string)
	key, _ := f["content"].(string)
	if key == "" {
		key = s["evidenceId"].(string)
	}
	switch source {
	case "tool":
		u["toolCalls"] = amount(u, "toolCalls") + 1
	case "stage":
		if key != m.Stage {
			if key == m.Previous {
				u["roundTrips"] = amount(u, "roundTrips") + 1
			}
			m.Previous, m.Stage = m.Stage, key
		}
	case "artifact":
		if key != m.Artifact {
			m.Artifact = key
			m.Failure = ""
			u["unchangedFailures"] = 0
		}
	case "test":
		if f["failed"] == true {
			if m.Failure != key {
				m.Failure = key
				u["unchangedFailures"] = 0
			}
			u["unchangedFailures"] = amount(u, "unchangedFailures") + 1
		}
		key = hash(key, m.Artifact)
	}
	k := hash(source, key)
	if m.Seen[k] {
		return false
	}
	m.Seen[k] = true
	m.Latest = s["evidenceId"].(string)
	m.Clock.Progress = &now
	m.progress(now)
	m.State = "running"
	return true
}
