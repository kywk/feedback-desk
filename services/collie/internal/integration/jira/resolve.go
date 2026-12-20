package jira

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	"collie/internal/source"
	"collie/internal/source/native"
)

func match(b source.Binding, r record) (bool, error) {
	components := []string{}
	for _, x := range r.issue.Fields.Components {
		components = append(components, x.Name)
	}
	values := map[string][]string{"issueTypes": {r.IssueType}, "statuses": {r.Status, r.SourceState}, "components": components, "priorities": {r.Priority}, "labels": r.Labels}
	for k, v := range b.Filters {
		if k == "query" {
			continue
		}
		vals, ok := values[k]
		if !ok {
			return false, source.Hidden
		}
		opts, ok := v.([]string)
		if !ok {
			list, ok := v.([]any)
			if !ok {
				return false, source.Hidden
			}
			for _, item := range list {
				str, ok := item.(string)
				if !ok {
					return false, source.Hidden
				}
				opts = append(opts, str)
			}
		}
		if len(opts) > 0 && !slices.ContainsFunc(opts, func(o string) bool { return o != "" && slices.Contains(vals, o) }) {
			return false, nil
		}
	}
	return true, nil
}

func (s session) evidence(r record, h native.Hint) (kind, actor, body string) {
	at := h.OccurredAt
	action, stamp, ok := strings.Cut(h.ChangeRef, "-")
	if !ok || stamp != revision(at) || at.After(r.updated) || at.Before(r.created) || h.ExternalID != r.TicketID {
		return
	}
	if h.Kind == "comment" && decimal.MatchString(h.CommentID) {
		for _, c := range r.comments {
			if c.ID != h.CommentID || !date(c.Updated).Equal(at) {
				continue
			}
			if action == "created" && date(c.Created).Equal(at) {
				actor = s.actor(c.Author)
			} else if action == "updated" && date(c.Created).Before(at) {
				actor = s.actor(c.UpdateAuthor)
			} else {
				return
			}
			body = commandText(c.Body)
			if strings.HasPrefix(content(c.Body), marker) {
				actor = s.ServiceActor
			}
			return "comment." + action, actor, body
		}
		return
	}
	if h.Kind != "issue" || h.CommentID != "" {
		return
	}
	if action == "created" && at.Equal(r.created) {
		return "ticket.created", s.actor(r.issue.Fields.Creator), ""
	}
	if action != "updated" {
		return
	}
	for _, change := range r.issue.Changelog.Histories {
		if !date(change.Created).Equal(at) {
			continue
		}
		if kind != "" {
			return "", "", ""
		}
		kind = "ticket.updated"
		actor = s.actor(change.Author)
		for _, x := range change.Items {
			if x.Field != "status" {
				continue
			}
			if slices.Contains(s.DoneStatuses, x.To) || at.Equal(r.updated) && r.Status == "closed" {
				kind = "ticket.closed"
			} else if slices.Contains(s.DoneStatuses, x.From) {
				kind = "ticket.reopened"
			}
		}
	}
	return
}

func (s session) decide(r record, id string, h native.Hint) (source.Change, bool, error) {
	kind, actor, body := s.evidence(r, h)
	if kind == "" || actor == "" {
		return source.Change{}, false, source.Hidden
	}
	c := source.Change{EventID: id, Kind: kind, TicketID: r.TicketID, SourceRevision: revision(h.OccurredAt), OccurredAt: h.OccurredAt, CommentID: h.CommentID}
	b := s.Binding
	matched, e := match(b, r)
	if e != nil || !matched {
		return c, false, e
	}
	if actor == s.ServiceActor || !r.Writable() || kind == "ticket.closed" || c.SourceRevision != r.Version || c.OccurredAt.Before(b.Enabled) || s.policy.Trigger == nil {
		return c, false, nil
	}
	if _, ok := b.Filters["query"]; ok {
		ids, e := s.search(time.Time{}, &r.Snapshot)
		if e != nil || !slices.Contains(ids, r.TicketID) {
			return c, false, e
		}
	}
	switch b.Trigger {
	case "automatic":
	case "label":
		if b.Value == "" || !slices.Contains(r.Labels, b.Value) {
			return c, false, nil
		}
	case "command":
		if c.CommentID == "" || strings.TrimSpace(b.Value) == "" || b.Value != body {
			return c, false, nil
		}
	default:
		return c, false, nil
	}
	allowed, e := s.policy.Trigger(s.ctx, b, c, actor)
	if e != nil || !allowed {
		return c, false, e
	}
	if b.Trigger == "command" {
		c.Kind = "analysis.requested"
		c.CommentID = ""
	}
	return c, true, nil
}

func (a *Adapter) Resolve(ctx context.Context, b source.Binding, id string, h native.Hint) ([]byte, bool, error) {
	if a.route.VerifySecretRef == "" || strings.TrimSpace(id) == "" || len(id) > 256 || strings.ContainsRune(id, 0) {
		return nil, false, source.Hidden
	}
	if b.ExternalID == "" {
		b.ExternalID = h.ExternalID
	}
	s, e := a.open(ctx, b.Reference, "webhook")
	if e != nil {
		return nil, false, e
	}
	if !reflect.DeepEqual(s.Binding, b) || b.ExternalID != h.ExternalID {
		return nil, false, source.Hidden
	}
	r, e := s.load()
	if e != nil {
		return nil, false, e
	}
	c, ok, e := s.decide(r, id, h)
	if e != nil {
		return nil, false, e
	}
	if e = s.recheck("webhook"); e != nil {
		return nil, false, e
	}
	v := map[string]any{"schema_version": "1.0", "connection_id": a.route.Binding, "event_id": id, "type": c.Kind, "external_id": c.TicketID, "source_revision": c.SourceRevision, "occurred_at": c.OccurredAt}
	if c.CommentID != "" {
		v["comment_id"] = c.CommentID
	}
	raw, e := json.Marshal(v)
	return raw, ok, e
}
