package gitlab

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"collie/internal/source"
	"collie/internal/source/native"
)

// MatchesQuery proves membership under the same delegated identity, binding
// and revision that intake used for Read. Never trust an inbound search hit.
func (a *Adapter) MatchesQuery(ctx context.Context, b source.Binding, snap source.Snapshot, q string) (bool, error) {
	if !b.Staff || b.Filters["query"] != q || strings.TrimSpace(q) == "" || strings.ContainsRune(q, 0) || b.ExternalID != snap.TicketID || snap.Version == "" {
		return false, source.Hidden
	}
	g, err := a.connect(ctx, b.Reference)
	if err != nil {
		return false, err
	}
	if !reflect.DeepEqual(g.Binding, b) {
		return false, source.Hidden
	}
	r, err := g.read(b.ExternalID)
	if err != nil {
		return false, err
	}
	if r.snap.Version != snap.Version {
		return false, source.Hidden
	}
	return g.search(r, q)
}

// Only an empty successful search is a definitive miss. The exact IID
// constraint makes any other object, duplicate or stale hit ambiguous.
func (g *api) search(r record, q string) (bool, error) {
	hits, err := pages[issue](g, g.project()+"/issues", url.Values{"scope": {"all"}, "iids[]": {r.IID.String()}, "search": {q}})
	if err != nil {
		return false, err
	}
	if len(hits) == 0 {
		return false, nil
	}
	hit := hits[0]
	if len(hits) != 1 || hit.Project != r.Project || hit.ID != r.ID || hit.IID != r.IID || hit.Confidential == nil || *hit.Confidential != *r.Confidential || !hit.Updated.Equal(r.Updated) || stamp(hit.Updated) != r.snap.Version {
		return false, source.Hidden
	}
	return true, nil
}

func (g *api) matches(r record) (bool, error) {
	s := r.snap
	fields := map[string][]string{"issueTypes": {s.IssueType}, "statuses": {s.Status, s.SourceState}, "labels": s.Labels, "priorities": {s.Priority}, "components": {s.Component}}
	for key, val := range g.Binding.Filters {
		if key == "query" {
			continue
		}
		options, exists := fields[key]
		raw, e := json.Marshal(val)
		var list []string
		if !exists || e != nil || json.Unmarshal(raw, &list) != nil || list == nil {
			return false, source.Hidden
		}
		if len(list) > 0 && !slices.ContainsFunc(list, func(v string) bool { return strings.TrimSpace(v) != "" && slices.Contains(options, v) }) {
			return false, nil
		}
	}
	if val, ok := g.Binding.Filters["query"]; ok {
		q, ok := val.(string)
		if !ok || strings.TrimSpace(q) == "" {
			return false, source.Hidden
		}
		return g.search(r, q)
	}
	return true, nil
}
func (g *api) evaluate(r record, id string, h native.Hint) (source.Change, bool, error) {
	c := source.Change{EventID: id, TicketID: r.ID.String(), SourceRevision: stamp(h.OccurredAt), Kind: h.ChangeRef, CommentID: h.CommentID, OccurredAt: h.OccurredAt}
	author, body := "", ""
	switch h.Kind {
	case "issue":
		if h.CommentID != "" || !r.Updated.Equal(h.OccurredAt) {
			return c, false, source.Hidden
		}
		switch c.Kind {
		case "ticket.created":
			if !r.Created.Equal(r.Updated) || r.State != "opened" {
				return c, false, source.Hidden
			}
			author = r.Author.ID.String()
		case "ticket.reopened":
			if r.State != "opened" {
				return c, false, source.Hidden
			}
		case "ticket.closed":
			if r.State != "closed" {
				return c, false, source.Hidden
			}
		case "ticket.updated":
		default:
			return c, false, source.Hidden
		}
	case "comment":
		for _, n := range r.notes {
			if n.ID.String() != h.CommentID || !n.Updated.Equal(h.OccurredAt) {
				continue
			}
			if c.Kind != "comment.created" && c.Kind != "comment.updated" || n.Created.IsZero() || (c.Kind == "comment.created") != n.Created.Equal(n.Updated) {
				return c, false, source.Hidden
			}
			author, body = n.Author.ID.String(), n.Body
		}
		if author == "" {
			return c, false, source.Hidden
		}
	default:
		return c, false, source.Hidden
	}
	b := g.Binding
	b.ExternalID = c.TicketID
	d, e := g.access.Check(g.ctx, b, Check{Action: "event", Change: c, Author: author})
	if e != nil {
		return c, false, e
	}
	if !number(d.Editor) || strings.HasSuffix(c.Kind, ".created") && d.Editor != author {
		return c, false, source.Hidden
	}
	if !d.Trigger || d.Echo || author == g.ServiceID || d.Editor == g.ServiceID || strings.Contains(body, marker) || !r.snap.Writable() || h.OccurredAt.Before(b.Enabled) || c.SourceRevision != r.snap.Version {
		return c, false, nil
	}
	// Posting a note can also advance the issue timestamp. The delegated
	// editor may be human even when Collie posted the note.
	if c.Kind == "ticket.updated" && slices.ContainsFunc(r.notes, func(n note) bool {
		return n.Updated.Equal(h.OccurredAt) && (n.Author.ID.String() == g.ServiceID || strings.Contains(n.Body, marker))
	}) {
		return c, false, nil
	}
	match, e := g.matches(r)
	if e != nil || !match {
		return c, false, e
	}
	switch b.Trigger {
	case "automatic":
		return c, true, nil
	case "label":
		return c, b.Value != "" && slices.Contains(r.Labels, b.Value), nil
	case "command":
		if d.Trigger && d.Editor == author && h.Kind == "comment" && strings.TrimSpace(b.Value) != "" && body == b.Value {
			c.Kind = "analysis.requested"
			c.CommentID = ""
			return c, true, nil
		}
	}
	return c, false, nil
}

type Event struct {
	Change     source.Change
	Authorized bool
}

// Poll returns decisions separately because source.Page has no authorization
// bit. Commit NextCursor only after every Receive and a fresh epoch check.
func (a *Adapter) Poll(ctx context.Context, ref source.Reference, cursor string) ([]Event, string, error) {
	g, e := a.connect(ctx, ref)
	if e != nil {
		return nil, "", e
	}
	if ref.ExternalID != "" || !g.Binding.Staff {
		return nil, "", source.Hidden
	}
	until := time.Now().UTC()
	var after time.Time
	scope := a.key(native.Hint{ExternalID: a.route.Binding, ChangeRef: ref.Connection})
	if cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(cursor)
		prefix, t, ok := strings.Cut(string(raw), "|")
		after, err := time.Parse(time.RFC3339Nano, t)
		if e != nil || err != nil || !ok || scope != prefix || !after.Before(until) {
			return nil, "", source.Hidden
		}
		after = after.Add(-2 * time.Minute)
	}
	q := url.Values{"scope": {"all"}, "order_by": {"updated_at"}, "sort": {"asc"}, "updated_before": {stamp(until)}}
	if !after.IsZero() {
		q.Set("updated_after", stamp(after))
	}
	issues, e := pages[issue](g, g.project()+"/issues", q)
	if e != nil {
		return nil, "", e
	}
	var events []Event
	seen := map[string]bool{}
	for _, i := range issues {
		if i.Project.String() != ref.Project {
			return nil, "", source.Hidden
		}
		r, e := g.read(i.ID.String())
		if e != nil {
			return nil, "", e
		}
		if !r.Updated.Equal(i.Updated) {
			return nil, "", source.Unknown
		}
		kind := "ticket.updated"
		if r.State == "closed" {
			kind = "ticket.closed"
		} else if r.Created.Equal(r.Updated) {
			kind = "ticket.created"
		}
		hints := []native.Hint{{Kind: "issue", ExternalID: r.ID.String(), OccurredAt: r.Updated, ChangeRef: kind}}
		for _, n := range r.notes {
			k := "comment.created"
			if !n.Created.Equal(n.Updated) {
				k = "comment.updated"
			}
			hints = append(hints, native.Hint{Kind: "comment", ExternalID: r.ID.String(), CommentID: n.ID.String(), OccurredAt: n.Updated, ChangeRef: k})
		}
		for _, h := range hints {
			id := a.key(h)
			if seen[id] || h.OccurredAt.Before(after) || !h.OccurredAt.Before(until) {
				continue
			}
			seen[id] = true
			c, ok, e := g.evaluate(r, id, h)
			if e != nil {
				return nil, "", e
			}
			events = append(events, Event{c, ok})
		}
	}
	return events, base64.RawURLEncoding.EncodeToString([]byte(scope + "|" + stamp(until))), nil
}
func (a *Adapter) Changes(ctx context.Context, ref source.Reference, cursor string) (source.Page, error) {
	events, next, e := a.Poll(ctx, ref, cursor)
	p := source.Page{NextCursor: next}
	for _, v := range events {
		p.Changes = append(p.Changes, v.Change)
	}
	return p, e
}
