package tracker

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type named struct{ ID, Key, Name string }

type jiraUser struct {
	AccountID, Key, TimeZone string
	Active                   bool
}

func (s *session) userID(u jiraUser) string {
	if s.Deployment == "jira_cloud" {
		return u.AccountID
	}
	return u.Key
}

func (s *session) matchesProject(p named) bool {
	return p.ID == s.Project || p.Key == s.Project
}

func jiraTime(v string) time.Time {
	t, e := time.Parse(time.RFC3339Nano, v)
	if e != nil {
		t, _ = time.Parse("2006-01-02T15:04:05Z0700", v)
	}
	return t.UTC()
}

type node struct {
	Type, Text string
	Content    []node
	Marks      []json.RawMessage
}

func (n node) render(b *strings.Builder) {
	switch n.Type {
	case "text":
		b.WriteString(n.Text)
	case "hardBreak":
		b.WriteByte('\n')
	case "doc", "paragraph", "heading", "listItem", "orderedList", "bulletList", "blockquote", "codeBlock":
		for _, child := range n.Content {
			child.render(b)
		}
		if n.Type == "paragraph" || n.Type == "heading" {
			b.WriteByte('\n')
		}
	default:
		b.WriteRune('\uFFFC')
	}
}

func plain(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var doc node
	if json.Unmarshal(raw, &doc) != nil || doc.Type != "doc" {
		return ""
	}
	var b strings.Builder
	doc.render(&b)
	return strings.TrimSuffix(b.String(), "\n")
}

// Only plain text paragraphs may contain a trigger or a receipt. Rendering a
// blockquote, code block or linked label loses its original semantics.
func formatted(raw json.RawMessage) bool {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return false
	}
	var doc node
	if json.Unmarshal(raw, &doc) != nil || doc.Type != "doc" || len(doc.Marks) != 0 {
		return true
	}
	for _, p := range doc.Content {
		if p.Type != "paragraph" || len(p.Marks) != 0 || len(p.Content) > 1 {
			return true
		}
		for _, leaf := range p.Content {
			if leaf.Type != "text" || len(leaf.Marks) != 0 || len(leaf.Content) != 0 {
				return true
			}
		}
	}
	return false
}

type jiraComment struct {
	ID, Created, Updated string
	Author, UpdateAuthor jiraUser
	Visibility, Body     json.RawMessage
	JsdPublic            *bool
	Properties           []struct{ Key string }
}

func (c jiraComment) public() bool {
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

type offsetPage struct{ StartAt, Total *int }

func (p offsetPage) check(start, count, previous int) (int, error) {
	if p.StartAt == nil || *p.StartAt != start || p.Total == nil || *p.Total < start+count || previous >= 0 && previous != *p.Total || count == 0 && start != *p.Total {
		return 0, ErrUnavailable
	}
	return *p.Total, nil
}

func (s *session) jiraIssue(id string) (Issue, error) {
	var r struct {
		ID, Key string
		Fields  struct {
			Project, Priority, IssueType named
			Status                       struct {
				Name           string
				StatusCategory named
			}
			Reporter                  jiraUser
			Created, Updated, Summary string
			Description               json.RawMessage
			Labels                    []string
			Components                []named
			Attachment                []file
		}
	}
	path := "/issue/" + id
	if e := s.get(path+"?fields=project,summary,description,reporter,issuetype,priority,status,created,updated,labels,components,attachment", &r); e != nil {
		return Issue{}, e
	}
	f := r.Fields
	cat := f.Status.StatusCategory.Key
	if r.ID != id || !s.matchesProject(f.Project) || f.Status.Name == "" || cat != "done" && cat != "new" && cat != "indeterminate" {
		return Issue{}, ErrDenied
	}
	i := Issue{ID: id, Key: r.Key, Title: f.Summary, Description: plain(f.Description), ReporterID: s.userID(f.Reporter), Status: f.Status.Name, Closed: cat == "done", CreatedAt: jiraTime(f.Created), UpdatedAt: jiraTime(f.Updated), Labels: f.Labels, Priority: f.Priority.Name, IssueType: f.IssueType.Name}
	for _, c := range f.Components {
		i.Components = append(i.Components, c.Name)
	}
	if e := i.files(f.Attachment); e != nil {
		return Issue{}, e
	}
	start, total := 0, -1
	for range maxPages {
		var p struct {
			offsetPage
			Comments []jiraComment
		}
		if e := s.get(path+fmt.Sprintf("/comment?expand=properties&startAt=%d&maxResults=100", start), &p); e != nil {
			return Issue{}, e
		}
		var e error
		if p.Comments == nil {
			return Issue{}, ErrUnavailable
		}
		total, e = p.check(start, len(p.Comments), total)
		if e != nil {
			return Issue{}, e
		}
		for _, c := range p.Comments {
			if !c.public() {
				continue
			}
			body := plain(c.Body)
			editor := s.userID(c.UpdateAuthor)
			rich := formatted(c.Body) || editor != "" && editor != s.userID(c.Author)
			i.Messages = append(i.Messages, Message{Formatted: rich, ID: c.ID, AuthorID: s.userID(c.Author), Body: body, CreatedAt: jiraTime(c.Created), UpdatedAt: jiraTime(c.Updated)})
		}
		start += len(p.Comments)
		if start == total {
			return i, nil
		}
	}
	return Issue{}, ErrUnavailable
}
