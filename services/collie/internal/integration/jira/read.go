package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"collie/internal/source"
)

type named struct{ ID, Name, Key string }
type history struct {
	ID, Created string
	Author      user
	Items       []struct{ Field, From, To string }
}
type comment struct {
	ID, Created, Updated string
	Author, UpdateAuthor user
	Body                 json.RawMessage
	Visibility           json.RawMessage
	JsdPublic            *bool
	Properties           []struct{ Key string }
}
type issue struct {
	ID     string
	Fields struct {
		Summary, Created, Updated    string
		Description                  json.RawMessage
		Reporter, Creator            user
		Project, Priority, IssueType named
		Labels                       []string
		Components                   []named
		Status                       struct {
			ID, Name       string
			StatusCategory named
		}
	}
	Changelog struct{ Histories []history }
}
type record struct {
	source.Snapshot
	issue            issue
	comments         []comment
	transitions      []string
	created, updated time.Time
}

func date(v string) time.Time {
	t, e := time.Parse(time.RFC3339Nano, v)
	if e != nil {
		t, _ = time.Parse("2006-01-02T15:04:05Z0700", v)
	}
	return t.UTC()
}
func revision(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

type node struct {
	Type, Text string
	Content    []node
	Marks      []json.RawMessage
}

func (n node) plain() string {
	switch n.Type {
	case "text":
		return n.Text
	case "hardBreak":
		return "\n"
	case "doc", "paragraph", "bulletList", "orderedList", "listItem", "heading", "blockquote", "codeBlock":
		var b strings.Builder
		for _, c := range n.Content {
			b.WriteString(c.plain())
		}
		if n.Type == "paragraph" || n.Type == "heading" {
			b.WriteByte('\n')
		}
		return b.String()
	}
	return "\uFFFC"
}
func content(raw json.RawMessage) string {
	var v string
	if json.Unmarshal(raw, &v) == nil {
		return v
	}
	var n node
	if json.Unmarshal(raw, &n) != nil {
		return ""
	}
	return strings.TrimSuffix(n.plain(), "\n")
}

// Only an unformatted standalone text paragraph can be a command.
// Rendering quoted or linked ADF as plain text would lose that distinction.
func commandText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var doc node
	if json.Unmarshal(raw, &doc) != nil || doc.Type != "doc" || len(doc.Content) != 1 {
		return ""
	}
	p := doc.Content[0]
	if p.Type != "paragraph" || len(p.Content) != 1 {
		return ""
	}
	leaf := p.Content[0]
	if leaf.Type != "text" || len(leaf.Marks) != 0 || len(leaf.Content) != 0 {
		return ""
	}
	return leaf.Text
}

func (c comment) public() bool {
	if len(c.Visibility) > 0 && string(c.Visibility) != "null" || c.JsdPublic != nil && !*c.JsdPublic {
		return false
	}
	for _, p := range c.Properties {
		if p.Key == "sd.public.comment" {
			return false
		}
	}
	return true
}
func (s session) comments() ([]comment, error) {
	var result []comment
	total := -1
	seen := map[string]bool{}
	for start := 0; ; {
		var p struct {
			StartAt, Total *int
			Comments       []comment
		}
		if e := s.call("GET", s.issuePath()+fmt.Sprintf("/comment?expand=properties&startAt=%d&maxResults=100", start), nil, &p); e != nil {
			return nil, e
		}
		if p.StartAt == nil || *p.StartAt != start || p.Total == nil || start+len(p.Comments) > *p.Total {
			return nil, unavailable
		}
		if total != -1 && total != *p.Total {
			return nil, unavailable
		}
		total = *p.Total
		for _, c := range p.Comments {
			if seen[c.ID] {
				return nil, unavailable
			}
			seen[c.ID] = true
			if !c.public() {
				continue
			}
			if !decimal.MatchString(c.ID) || date(c.Updated).IsZero() || date(c.Created).IsZero() || s.actor(c.Author) == "" {
				return nil, source.Hidden
			}
			result = append(result, c)
		}
		start += len(p.Comments)
		if start == *p.Total {
			return result, nil
		}
		if len(p.Comments) == 0 {
			return nil, unavailable
		}
	}
}
func (s session) load() (record, error) {
	var r record
	if e := s.call("GET", s.issuePath()+"?expand=changelog&fields=project,summary,description,created,updated,reporter,creator,status,labels,priority,issuetype,components", nil, &r.issue); e != nil {
		return record{}, e
	}
	f := r.issue.Fields
	r.created, r.updated = date(f.Created), date(f.Updated)
	if r.issue.ID != s.Binding.ExternalID || s.Binding.Project != f.Project.ID && s.Binding.Project != f.Project.Key || r.created.IsZero() || r.updated.Before(r.created) || s.actor(f.Reporter) == "" || strings.TrimSpace(f.Summary) == "" || f.Status.Name == "" {
		return record{}, source.Hidden
	}
	status := map[string]string{"new": "open", "indeterminate": "in_progress", "done": "closed"}[f.Status.StatusCategory.Key]
	if status == "" {
		return record{}, source.Hidden
	}
	r.Snapshot = source.Snapshot{TicketID: r.issue.ID, Summary: f.Summary, Description: content(f.Description), SourceState: f.Status.Name, Version: revision(r.updated), Control: "active", ReporterRef: s.actor(f.Reporter), Status: status, IssueType: f.IssueType.Name, Priority: f.Priority.Name, Labels: f.Labels}
	if len(f.Components) > 0 {
		r.Component = f.Components[0].Name
	}
	var e error
	if r.comments, e = s.comments(); e != nil {
		return record{}, e
	}
	var p struct{ Transitions []named }
	if e = s.call("GET", s.issuePath()+"/transitions", nil, &p); e != nil {
		return record{}, e
	}
	for _, t := range p.Transitions {
		if decimal.MatchString(t.ID) {
			r.transitions = append(r.transitions, t.ID)
		}
	}
	return r, nil
}

func (a *Adapter) Read(ctx context.Context, ref source.Reference) (source.Snapshot, error) {
	s, e := a.open(ctx, ref, "read")
	if e != nil {
		return source.Snapshot{}, e
	}
	r, e := s.load()
	if e == nil {
		e = s.recheck("read")
	}
	if e != nil {
		return source.Snapshot{}, e
	}
	return r.Snapshot, nil
}
