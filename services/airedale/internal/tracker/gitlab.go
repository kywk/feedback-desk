package tracker

import (
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

type gitlabIssue struct {
	ID, IID                   json.Number
	Project                   json.Number `json:"project_id"`
	Title, Description, State string
	IssueType                 string    `json:"issue_type"`
	Created                   time.Time `json:"created_at"`
	Updated                   time.Time `json:"updated_at"`
	Author                    struct{ ID json.Number }
	Confidential              *bool
	Labels                    []string
	Attachments               []file
}

type note struct {
	ID               json.Number
	Target           json.Number `json:"noteable_id"`
	Type             string      `json:"noteable_type"`
	Author           struct{ ID json.Number }
	Body             string
	System, Internal *bool
	Confidential     bool
	Created          time.Time `json:"created_at"`
	Updated          time.Time `json:"updated_at"`
}

func (s *session) projectPath() string { return "/projects/" + s.Project }

func pages[T any](s *session, path string, q url.Values, visit func(T) error) error {
	q.Set("per_page", "100")
	for page := 1; page <= maxPages; page++ {
		q.Set("page", strconv.Itoa(page))
		b, h, e := s.request(path+"?"+q.Encode(), nil, 8<<20)
		if e != nil {
			return e
		}
		var rows []T
		if json.Unmarshal(b, &rows) != nil || rows == nil || len(rows) > 100 {
			return ErrUnavailable
		}
		for _, r := range rows {
			if e := visit(r); e != nil {
				return e
			}
		}
		next := h.Get("X-Next-Page")
		if next == "" && len(rows) < 100 {
			return nil
		}
		if next != "" && (next != strconv.Itoa(page+1) || len(rows) == 0) {
			return ErrUnavailable
		}
	}
	return ErrUnavailable
}

func (s *session) gitlabIssue(id string) (Issue, error) {
	var locator, r gitlabIssue
	if e := s.get("/issues/"+id, &locator); e != nil {
		return Issue{}, e
	}
	if locator.ID.String() != id || locator.Project.String() != s.Project || !decimal.MatchString(locator.IID.String()) {
		return Issue{}, ErrDenied
	}
	path := s.projectPath() + "/issues/" + locator.IID.String()
	if e := s.get(path, &r); e != nil {
		return Issue{}, e
	}
	if r.ID != locator.ID || r.Project != locator.Project || r.IID != locator.IID || r.Confidential == nil || *r.Confidential || r.State != "opened" && r.State != "closed" || !decimal.MatchString(r.Author.ID.String()) {
		return Issue{}, ErrDenied
	}
	i := Issue{ID: id, Key: r.IID.String(), Title: r.Title, Description: r.Description, ReporterID: r.Author.ID.String(), Status: r.State, Closed: r.State == "closed", CreatedAt: r.Created, UpdatedAt: r.Updated, Labels: r.Labels, IssueType: r.IssueType}
	if e := i.files(r.Attachments); e != nil {
		return Issue{}, e
	}
	e := pages(s, path+"/notes", url.Values{"order_by": {"created_at"}, "sort": {"asc"}}, func(n note) error {
		if n.Type != "Issue" || n.Confidential || n.Internal != nil && *n.Internal || n.System != nil && *n.System {
			return nil
		}
		if n.Internal == nil || n.System == nil || n.Target != r.ID || !decimal.MatchString(n.Author.ID.String()) {
			return ErrDenied
		}
		i.Messages = append(i.Messages, Message{ID: n.ID.String(), AuthorID: n.Author.ID.String(), Body: n.Body, CreatedAt: n.Created, UpdatedAt: n.Updated})
		return nil
	})
	return i, e
}
