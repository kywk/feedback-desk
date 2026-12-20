package jira

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"collie/internal/source"
	"github.com/google/uuid"
)

const marker = "[Collie AI] "

type Mutation struct {
	source.Comment
	Field, Transition string
	Value             json.RawMessage
}

type Health struct {
	Actor, Version string
	Effective      Permissions
}

func (s session) probe(r record) (Health, error) {
	var p struct {
		Permissions map[string]struct{ HavePermission bool }
	}
	if e := s.call("GET", "/mypermissions?issueId="+r.TicketID+"&permissions=BROWSE_PROJECTS,ADD_COMMENTS,EDIT_ISSUES,TRANSITION_ISSUES", nil, &p); e != nil {
		return Health{}, e
	}
	if !p.Permissions["BROWSE_PROJECTS"].HavePermission {
		return Health{}, source.Hidden
	}
	h := Health{Actor: s.Binding.Actor, Version: r.Version, Effective: Permissions{Level: "read"}}
	max := s.Permissions
	if !r.Writable() || !slices.Contains([]string{"comment", "update", "transition"}, max.Level) || !p.Permissions["ADD_COMMENTS"].HavePermission {
		return h, nil
	}
	h.Effective.Level = "comment"
	if max.Level == "comment" {
		return h, nil
	}
	if len(max.Fields) > 0 && p.Permissions["EDIT_ISSUES"].HavePermission {
		var meta struct {
			Fields map[string]struct{ Operations []string }
		}
		if e := s.call("GET", s.issuePath()+"/editmeta", nil, &meta); e != nil {
			return Health{}, e
		}
		for _, field := range max.Fields {
			switch strings.ToLower(field) {
			case "", "comment", "comments", "attachment", "attachments", "status", "transition", "project", "security", "issuelinks", "worklog", "resolution":
				continue
			}
			if slices.Contains(meta.Fields[field].Operations, "set") {
				h.Effective.Level = "update"
				h.Effective.Fields = append(h.Effective.Fields, field)
			}
		}
	}
	if max.Level == "transition" && p.Permissions["TRANSITION_ISSUES"].HavePermission {
		for _, id := range max.Transitions {
			if slices.Contains(r.transitions, id) {
				h.Effective.Level = "transition"
				h.Effective.Transitions = append(h.Effective.Transitions, id)
			}
		}
	}
	return h, nil
}

// Probe requires a specific issue. Project-level permissions alone cannot
// establish which fields or workflow transitions are available.
func (a *Adapter) Probe(ctx context.Context, ref source.Reference) (Health, error) {
	s, e := a.open(ctx, ref, "read")
	if e != nil {
		return Health{}, e
	}
	r, e := s.load()
	if e != nil {
		return Health{}, e
	}
	h, e := s.probe(r)
	if e == nil {
		e = s.recheck("read")
	}
	if e != nil {
		return Health{}, e
	}
	return h, nil
}
func marked(m source.Comment) string { return marker + m.Operation + "\n" + m.Body }
func (s session) commentBody(text string) any {
	if s.route.Deployment == DataCenter {
		return text
	}
	var parts []any
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			parts = append(parts, map[string]string{"type": "hardBreak"})
		}
		if line != "" {
			parts = append(parts, map[string]string{"type": "text", "text": line})
		}
	}
	return map[string]any{"type": "doc", "version": 1, "content": []any{map[string]any{"type": "paragraph", "content": parts}}}
}

func (a *Adapter) Post(ctx context.Context, m source.Comment) (string, error) {
	if strings.TrimSpace(m.Body) == "" {
		return "", source.Hidden
	}
	return a.write(ctx, Mutation{Comment: m}, "comment")
}
func (a *Adapter) Update(ctx context.Context, m source.Comment, field string, value json.RawMessage) error {
	if field == "" || m.Body != "" || !json.Valid(value) {
		return source.Hidden
	}
	_, e := a.write(ctx, Mutation{Comment: m, Field: field, Value: slices.Clone(value)}, "update")
	return e
}
func (a *Adapter) Transition(ctx context.Context, m source.Comment, id string) error {
	if !decimal.MatchString(id) || m.Body != "" {
		return source.Hidden
	}
	_, e := a.write(ctx, Mutation{Comment: m, Transition: id}, "transition")
	return e
}

func (a *Adapter) write(ctx context.Context, m Mutation, action string) (string, error) {
	if !m.Staff || uuid.Validate(m.Operation) != nil || a.policy.Release == nil {
		return "", source.Hidden
	}
	// ticket/input.go stores both field and transition grants as update.
	scopeAction := action
	if action == "transition" {
		scopeAction = "update"
	}
	s, e := a.open(ctx, m.Reference, scopeAction)
	if e != nil {
		return "", e
	}
	r, e := s.load()
	if e != nil {
		return "", e
	}
	if !r.Writable() || r.Version != m.Version {
		return "", source.Hidden
	}
	h, e := s.probe(r)
	if e != nil {
		return "", e
	}
	method, path := "POST", s.issuePath()
	var payload any
	var out any
	var result named
	switch action {
	case "comment":
		if h.Effective.Level == "read" {
			return "", source.Hidden
		}
		path += "/comment"
		payload = map[string]any{"body": s.commentBody(marked(m.Comment))}
		out = &result
	case "update":
		if !slices.Contains(h.Effective.Fields, m.Field) {
			return "", source.Hidden
		}
		method = "PUT"
		payload = map[string]any{"fields": map[string]any{m.Field: m.Value}}
	case "transition":
		if !slices.Contains(h.Effective.Transitions, m.Transition) {
			return "", source.Hidden
		}
		path += "/transitions"
		payload = map[string]any{"transition": map[string]string{"id": m.Transition}}
	default:
		return "", source.Hidden
	}
	if e = s.recheck(scopeAction); e != nil {
		return "", e
	}
	if e = a.policy.Release(ctx, s.Binding, m); e != nil {
		return "", source.Hidden
	}
	if e = s.call(method, path, payload, out); e != nil {
		return "", e
	}
	if action == "comment" && !decimal.MatchString(result.ID) {
		return "", source.Unknown
	}
	return result.ID, nil
}

func (a *Adapter) Lookup(ctx context.Context, m source.Comment) (string, error) {
	if !m.Staff || uuid.Validate(m.Operation) != nil {
		return "", source.Hidden
	}
	s, e := a.open(ctx, m.Reference, "comment")
	if e != nil {
		return "", e
	}
	r, e := s.load()
	if e != nil {
		return "", e
	}
	var id string
	for _, c := range r.comments {
		if s.actor(c.Author) == m.Actor && content(c.Body) == marked(m) {
			if id != "" {
				return "", source.Unknown
			}
			id = c.ID
		}
	}
	if e = s.recheck("comment"); e != nil {
		return "", e
	}
	if id == "" {
		return "", source.Unknown
	}
	return id, nil
}
