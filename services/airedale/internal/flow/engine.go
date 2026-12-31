// Package flow evaluates published definitions without I/O or model calls.
// The caller supplies authorized facts and commits the chosen plan under lock.
package flow

import (
	"cmp"
	"slices"
	"strings"
)

type Definition struct {
	EntryNodeID string
	Nodes       []Node
	Edges       []Edge
}
type Node struct {
	NodeID, Kind, Name, JoinNodeID, Remaining string
	Processor                                 struct {
		Type, Role, ManualNodeID, ExceptionNodeID string
		Roles, SkillVersionIDs                    []string
		ApprovalRequired                          *bool
		DecisionPolicy                            map[string]any
	}
	Inputs, RuleVersionIDs, ContextSources []string
	Outputs                                []Output
	Completion                             *Condition
	Limits                                 struct{ MaxRepeatedErrors int }
}
type Output struct {
	Key, Source, Format, Verification string
	Required                          bool
}
type Edge struct {
	From, To, Event, EscalationNodeID              string
	Priority, MaxVisits, MaxSeconds, MaxCostMicros int64
	Condition                                      *Condition
}
type Condition struct {
	Field, Operator, Value, Artifact string
	Values                           []string
	Conditions                       []Condition
}
type Facts struct {
	Priority, Result, SourceKind, Reason string
	Artifacts                            map[string]bool
	Approved, Submitted, CanSkip         bool
}

func (f Definition) Node(key string) Node {
	for _, n := range f.Nodes {
		if n.NodeID == key {
			return n
		}
	}
	return Node{}
}
func (n Node) Human() bool {
	return n.Kind == "stage" && n.Processor.Type == "human" && n.Processor.Role != "" && n.Processor.ApprovalRequired != nil
}
func (n Node) ProcessorName() string {
	if n.Processor.Type == "ai" {
		return strings.Join(n.Processor.Roles, "、")
	}
	return n.Processor.Role
}
func (c *Condition) Match(x Facts) bool {
	if c == nil {
		return true
	}
	switch c.Operator {
	case "":
		return c.Artifact != "" && x.Artifacts[c.Artifact]
	case "and", "or":
		if len(c.Conditions) == 0 {
			return false
		}
		for _, child := range c.Conditions {
			if child.Match(x) == (c.Operator == "or") {
				return c.Operator == "or"
			}
		}
		return c.Operator == "and"
	case "equals", "in":
		value := map[string]string{"priority": x.Priority, "result": x.Result, "sourceKind": x.SourceKind, "reason": x.Reason}[c.Field]
		return value != "" && (c.Operator == "equals" && value == c.Value || c.Operator == "in" && slices.Contains(c.Values, value))
	}
	return false
}

func (o Output) Present(result map[string]any, approved bool) bool {
	ids, _ := result["evidenceIds"].([]any)
	typed, _ := result["evidenceIds"].([]string)
	evidence := len(ids)+len(typed) > 0
	switch o.Verification {
	case "nonempty":
	case "human_review":
		if !approved {
			return false
		}
	case "evidence":
		if !evidence {
			return false
		}
	default:
		return false
	}
	v, _ := result[o.Source].(string)
	switch o.Format {
	case "evidence":
		return o.Source == "evidenceIds" && evidence
	case "diff":
		return o.Source == "changes" && strings.TrimSpace(v) != ""
	case "test_report":
		return o.Source == "tests" && strings.TrimSpace(v) != ""
	case "text", "markdown", "deployment", "version":
		return strings.TrimSpace(v) != ""
	}
	return false
}
func (n Node) Complete(x Facts) bool {
	if n.Processor.ApprovalRequired != nil && *n.Processor.ApprovalRequired && !x.Approved || !n.Completion.Match(x) {
		return false
	}
	for _, o := range n.Outputs {
		if o.Required && (!x.Submitted || !x.Artifacts[o.Key]) {
			return false
		}
	}
	return true
}

// Select rejects an ambiguous publication even if validation was bypassed.
func (f Definition) Select(from, event string, x Facts) []Edge {
	n := f.Node(from)
	if n.Kind == "stage" {
		switch event {
		case "complete":
			if !n.Complete(x) {
				return nil
			}
		case "approve":
			if !x.Approved || !n.Complete(x) {
				return nil
			}
		case "skip":
			if !x.CanSkip || n.Processor.ApprovalRequired != nil && *n.Processor.ApprovalRequired || slices.ContainsFunc(n.Outputs, func(o Output) bool { return o.Required && o.Verification == "human_review" }) {
				return nil
			}
		}
	}
	if n.Kind != "fork" {
		return f.singleRoute(from, event, x)
	}
	var edges []Edge
	for i := range f.Edges {
		e := &f.Edges[i]
		if e.matches(from, event, x) {
			edges = append(edges, *e)
		}
	}
	slices.SortStableFunc(edges, func(a, b Edge) int { return cmp.Compare(a.Priority, b.Priority) })
	return edges
}

func (e *Edge) matches(from, event string, x Facts) bool {
	return e.From == from && e.Event == event && e.Condition.Match(x)
}

// Only ties at the lowest matching priority are ambiguous.
func (f Definition) singleRoute(from, event string, x Facts) []Edge {
	var best *Edge
	tied := false
	for i := range f.Edges {
		e := &f.Edges[i]
		if !e.matches(from, event, x) {
			continue
		}
		if best == nil || e.Priority < best.Priority {
			best, tied = e, false
		} else if e.Priority == best.Priority {
			tied = true
		}
	}
	if best == nil || tied {
		return nil
	}
	return []Edge{*best}
}

// Resolve traverses pure decisions. Forks and joins require transactional state.
func (f Definition) Resolve(key string, x Facts) Node {
	for range len(f.Nodes) {
		n := f.Node(key)
		if n.Kind != "branch" {
			return n
		}
		next := f.Select(key, "complete", x)
		if len(next) != 1 {
			break
		}
		key = next[0].To
	}
	return Node{}
}
