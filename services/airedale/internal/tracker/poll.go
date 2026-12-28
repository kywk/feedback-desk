package tracker

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const maxPages = 100

// Poll uses the caller's inclusive overlap boundary. No partial batch on
// incomplete pagination, stale search results or revoked issue access.
func Poll(ctx context.Context, c Config, from time.Time) ([]Issue, error) {
	s, e := connect(ctx, c, true)
	if e != nil {
		return nil, e
	}
	ids, e := s.search(from, nil, "")
	if e != nil {
		return nil, e
	}
	issues := make([]Issue, 0, len(ids))
	for _, id := range ids {
		i, e := s.read(id)
		if e != nil {
			return nil, e
		}
		if !i.UpdatedAt.Before(from) {
			issues = append(issues, i)
		}
	}
	return issues, nil
}

// Matches takes the entire locked binding configuration, not a caller query.
func Matches(ctx context.Context, c Config, i Issue, config json.RawMessage) (bool, error) {
	ok, query, e := matchFields(i, config)
	if !ok || e != nil || query == "" {
		return ok, e
	}
	s, e := connect(ctx, c, true)
	if e != nil {
		return false, e
	}
	return s.matchQuery(i, query)
}

func (s *session) matches(i Issue, config json.RawMessage) (bool, error) {
	ok, query, e := matchFields(i, config)
	if !ok || e != nil || query == "" {
		return ok, e
	}
	return s.matchQuery(i, query)
}

// matchFields checks local filters and returns the native query left to run.
func matchFields(i Issue, config json.RawMessage) (bool, string, error) {
	var b struct{ Filters map[string]json.RawMessage }
	if json.Unmarshal(config, &b) != nil || !decimal.MatchString(i.ID) || i.Revision == "" {
		return false, "", ErrDenied
	}
	fields := map[string][]string{"issueTypes": {i.IssueType}, "statuses": {i.Status}, "labels": i.Labels, "priorities": {i.Priority}, "components": i.Components}
	var query string
	for k, v := range b.Filters {
		if k == "query" {
			if json.Unmarshal(v, &query) != nil || strings.TrimSpace(query) == "" || strings.ContainsRune(query, 0) {
				return false, "", ErrDenied
			}
			continue
		}
		options, ok := fields[k]
		var values []string
		if !ok || json.Unmarshal(v, &values) != nil || values == nil {
			return false, "", ErrDenied
		}
		if len(values) > 0 && !slices.ContainsFunc(values, func(v string) bool { return strings.TrimSpace(v) != "" && slices.Contains(options, v) }) {
			return false, "", nil
		}
	}
	return true, query, nil
}

func (s *session) matchQuery(i Issue, query string) (bool, error) {
	ids, e := s.search(time.Time{}, &i, query)
	if e != nil {
		return false, e
	}
	current, e := s.read(i.ID)
	if e != nil {
		return false, e
	}
	if current.Revision != i.Revision || current.Key != i.Key {
		return false, ErrConflict
	}
	return len(ids) == 1, nil
}

func (s *session) search(from time.Time, target *Issue, query string) ([]string, error) {
	var ids []string
	seen := map[string]bool{}
	add := func(id string, updated time.Time) error {
		if !decimal.MatchString(id) || seen[id] || target != nil && target.ID != id {
			return ErrDenied
		}
		if target != nil && (updated.IsZero() || !updated.Equal(target.nativeUpdated)) {
			return ErrConflict
		}
		seen[id] = true
		ids = append(ids, id)
		return nil
	}
	if s.Kind == "gitlab" {
		q := url.Values{"scope": {"all"}, "order_by": {"updated_at"}, "sort": {"asc"}}
		if !from.IsZero() {
			q.Set("updated_after", from.UTC().Format(time.RFC3339Nano))
		}
		if target != nil {
			q.Set("iids[]", target.Key)
			q.Set("search", query)
		}
		e := pages(s, s.projectPath()+"/issues", q, func(r gitlabIssue) error {
			if r.Project.String() != s.Project || target != nil && r.IID.String() != target.Key {
				return ErrDenied
			}
			if r.Confidential != nil && *r.Confidential {
				return nil
			}
			return add(r.ID.String(), r.Updated)
		})
		return ids, e
	}
	// JQL date literals are interpreted in the polling account's timezone.
	jql := "project = " + strconv.Quote(s.Project)
	if !from.IsZero() {
		zone := time.UTC
		if s.timezone != "" {
			var e error
			zone, e = time.LoadLocation(s.timezone)
			if e != nil {
				return nil, ErrUnavailable
			}
		}
		jql += " AND updated >= " + strconv.Quote(from.In(zone).Format("2006-01-02 15:04"))
	}
	if target != nil {
		jql += " AND id = " + target.ID + " AND (" + query + ")"
	}
	q := url.Values{"jql": {jql + " ORDER BY id ASC"}, "fields": {"project,updated"}, "maxResults": {"100"}}
	path := "/search"
	cloud := s.Deployment == "jira_cloud"
	if cloud {
		path += "/jql"
	}
	total := -1
	for range maxPages {
		var p struct {
			offsetPage
			Issues []struct {
				ID     string
				Fields struct {
					Project named
					Updated string
				}
			}
			WarningMessages []string
			NextPageToken   string
			IsLast          *bool
		}
		if !cloud {
			q.Set("startAt", strconv.Itoa(len(ids)))
		}
		if e := s.get(path+"?"+q.Encode(), &p); e != nil {
			return nil, e
		}
		if p.Issues == nil || len(p.WarningMessages) > 0 {
			return nil, ErrUnavailable
		}
		if !cloud {
			var e error
			total, e = p.check(len(ids), len(p.Issues), total)
			if e != nil {
				return nil, e
			}
		}
		for _, r := range p.Issues {
			if !s.matchesProject(r.Fields.Project) {
				return nil, ErrDenied
			}
			if e := add(r.ID, jiraTime(r.Fields.Updated)); e != nil {
				return nil, e
			}
		}
		if !cloud {
			if total == len(ids) {
				return ids, nil
			}
			continue
		}
		if p.NextPageToken == "" {
			if p.IsLast != nil && !*p.IsLast {
				return nil, ErrUnavailable
			}
			return ids, nil
		}
		if len(p.Issues) == 0 || p.NextPageToken == q.Get("nextPageToken") || p.IsLast != nil && *p.IsLast {
			return nil, ErrUnavailable
		}
		q.Set("nextPageToken", p.NextPageToken)
	}
	return nil, ErrUnavailable
}
