package gitlab

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"collie/internal/source"
	"github.com/google/uuid"
)

const marker = "<!-- collie:"

func rank(s string) int {
	return map[string]int{"read": 1, "comment": 2, "update": 3, "transition": 4}[s]
}
func intersect(x, y Capabilities) Capabilities {
	if rank(x.Level) > rank(y.Level) {
		x, y = y, x
	}
	out := Capabilities{Level: x.Level}
	if rank(x.Level) >= 3 {
		for _, k := range []string{"title", "description", "labels"} {
			if slices.Contains(x.Fields, k) && slices.Contains(y.Fields, k) {
				out.Fields = append(out.Fields, k)
			}
		}
	}
	if rank(x.Level) == 4 {
		for _, k := range []string{"close", "reopen"} {
			if slices.Contains(x.Transitions, k) && slices.Contains(y.Transitions, k) {
				out.Transitions = append(out.Transitions, k)
			}
		}
		if len(out.Transitions) == 0 {
			out.Level = "update"
		}
	}
	if out.Level == "update" && len(out.Fields) == 0 {
		out.Level = "comment"
	}
	return out
}

type membership struct {
	Level int `json:"access_level"`
}

func (g *api) probe() (Capabilities, error) {
	var p struct {
		ID          int64
		Archived    *bool
		Issues      string `json:"issues_access_level"`
		Permissions struct {
			Project membership `json:"project_access"`
			Group   membership `json:"group_access"`
		}
	}
	if e := g.call("GET", g.project(), nil, &p); e != nil {
		return Capabilities{}, e
	}
	if strconv.FormatInt(p.ID, 10) != g.route.Project || p.Archived == nil || (p.Issues != "enabled" && p.Issues != "private") {
		return Capabilities{}, source.Hidden
	}
	level := max(p.Permissions.Project.Level, p.Permissions.Group.Level)
	limit := g.Rights
	limit.Level = "read"
	if !*p.Archived && level >= 10 {
		limit.Level = "comment"
	}
	if !*p.Archived && level >= 30 {
		limit.Level = "transition"
	}
	return intersect(limit, g.Rights), nil
}

// Probe returns a project ceiling. A successful health check never grants
// object access. The caller persists health and the probe timestamp.
func (a *Adapter) Probe(ctx context.Context, ref source.Reference) (Capabilities, error) {
	g, e := a.connect(ctx, ref)
	if e != nil {
		return Capabilities{}, e
	}
	return g.probe()
}

func publicText(s string) bool {
	if strings.TrimSpace(s) == "" || strings.ContainsAny(s, "\x00\r") || strings.Contains(s, marker) {
		return false
	}
	// GitLab executes quick actions in both notes and descriptions.
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "/") {
			return false
		}
	}
	return true
}
func content(m source.Comment) string {
	return "[AI] " + m.Body + "\n\n" + marker + m.Operation + " -->"
}
func receipt(r record, m source.Comment) (string, error) {
	result := ""
	for _, n := range r.notes {
		if n.Author.ID.String() != m.Actor || !strings.Contains(n.Body, marker+m.Operation+" -->") {
			continue
		}
		if n.Body != content(m) || result != "" {
			return "", source.Unknown
		}
		result = n.ID.String()
	}
	return result, nil
}
func (a *Adapter) Lookup(ctx context.Context, m source.Comment) (string, error) {
	if uuid.Validate(m.Operation) != nil {
		return "", source.Hidden
	}
	g, e := a.connect(ctx, m.Reference)
	if e != nil {
		return "", e
	}
	r, e := g.read(m.ExternalID)
	if e != nil {
		return "", e
	}
	id, e := receipt(r, m)
	if e != nil || id == "" {
		return "", source.Unknown
	}
	return id, nil
}
func (g *api) authorize(r record, m source.Comment, check Check) error {
	if uuid.Validate(m.Operation) != nil || m.Version != r.snap.Version || !r.snap.Writable() && !(check.Action == "transition" && check.Body == "reopen" && r.State == "closed") ||
		!g.Binding.Staff && (check.Action != "comment" || m.Actor != r.snap.ReporterRef) {
		return source.Hidden
	}
	ceiling, e := g.probe()
	if e != nil {
		return e
	}
	// Check may commit a dispatch receipt. Reject insufficient live rights first.
	if !permits(ceiling, check) {
		return source.Hidden
	}
	check.Operation = m.Operation
	check.Version = m.Version
	d, e := g.access.Check(g.ctx, g.Binding, check)
	if e != nil {
		return e
	}
	allowed := intersect(ceiling, d.Rights)
	if !permits(allowed, check) {
		return source.Hidden
	}
	return nil
}
func (a *Adapter) Post(ctx context.Context, m source.Comment) (string, error) {
	if !publicText(m.Body) {
		return "", source.Hidden
	}
	g, e := a.connect(ctx, m.Reference)
	if e != nil {
		return "", e
	}
	r, e := g.read(m.ExternalID)
	if e != nil {
		return "", e
	}
	if e = g.authorize(r, m, Check{Action: "comment", Body: content(m)}); e != nil {
		return "", e
	}
	if id, e := receipt(r, m); e != nil || id != "" {
		return id, e
	}
	var n note
	if e = g.call("POST", r.path+"/notes", map[string]string{"body": content(m)}, &n); e != nil || !number(n.ID.String()) || n.Author.ID.String() != m.Actor || n.Target != r.ID || n.Type != "Issue" || n.Body != content(m) || n.Internal == nil || *n.Internal || n.Confidential || n.System == nil || *n.System {
		return "", source.Unknown
	}
	return n.ID.String(), nil
}

// Update and Transition require an operation receipt, just like Post.
// Body is the single field value or the GitLab state_event respectively.
func (a *Adapter) Update(ctx context.Context, m source.Comment, field string) (string, error) {
	if !slices.Contains([]string{"title", "description", "labels"}, field) || !publicText(m.Body) {
		return "", source.Hidden
	}
	return a.put(ctx, m, "update", field)
}
func (a *Adapter) Transition(ctx context.Context, m source.Comment) (string, error) {
	if m.Body != "close" && m.Body != "reopen" {
		return "", source.Hidden
	}
	return a.put(ctx, m, "transition", "state_event")
}
func (a *Adapter) put(ctx context.Context, m source.Comment, action, field string) (string, error) {
	g, e := a.connect(ctx, m.Reference)
	if e != nil {
		return "", e
	}
	r, e := g.read(m.ExternalID)
	if e != nil {
		return "", e
	}
	if action == "transition" && (m.Body == "close") != (r.State == "opened") {
		return "", source.Hidden
	}
	if e = g.authorize(r, m, Check{Action: action, Field: field, Body: m.Body}); e != nil {
		return "", e
	}
	var result issue
	if e = g.call("PUT", r.path, map[string]string{field: m.Body}, &result); e != nil || result.ID != r.ID || result.Project != r.Project || result.IID != r.IID || !result.Updated.After(r.Updated) {
		return "", source.Unknown
	}
	if action == "transition" && (m.Body == "close" && result.State != "closed" || m.Body == "reopen" && result.State != "opened") {
		return "", source.Unknown
	}
	switch field {
	case "title":
		if result.Title != m.Body {
			return "", source.Unknown
		}
	case "description":
		if result.Description != m.Body {
			return "", source.Unknown
		}
	case "labels":
		labels := strings.Split(m.Body, ",")
		for i := range labels {
			labels[i] = strings.TrimSpace(labels[i])
		}
		slices.Sort(labels)
		slices.Sort(result.Labels)
		if !slices.Equal(labels, result.Labels) {
			return "", source.Unknown
		}
	}
	return stamp(result.Updated), nil
}

func permits(c Capabilities, check Check) bool {
	return rank(c.Level) >= rank(check.Action) && (check.Action != "update" || slices.Contains(c.Fields, check.Field)) && (check.Action != "transition" || slices.Contains(c.Transitions, check.Body))
}
