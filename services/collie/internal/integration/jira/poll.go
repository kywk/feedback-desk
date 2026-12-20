package jira

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"

	"collie/internal/source"
	"collie/internal/source/native"
)

// MatchesQuery checks the configured JQL under a fresh read grant. Jira's
// search index can lag, so require the matching row and a subsequent live
// issue read to agree with the revision supplied by intake.
func (a *Adapter) MatchesQuery(ctx context.Context, b source.Binding, snapshot source.Snapshot, query string) (bool, error) {
	configured, ok := b.Filters["query"].(string)
	if !ok || configured != query || strings.TrimSpace(query) == "" || strings.ContainsRune(query, 0) ||
		snapshot.TicketID != b.ExternalID || snapshot.Version == "" {
		return false, source.Hidden
	}
	s, err := a.open(ctx, b.Reference, "read")
	if err != nil {
		return false, err
	}
	if !reflect.DeepEqual(s.Binding, b) {
		return false, source.Hidden
	}
	ids, err := s.search(time.Time{}, &snapshot)
	if err != nil {
		return false, err
	}
	current, err := s.load()
	if err != nil {
		return false, err
	}
	if current.Version != snapshot.Version {
		return false, source.Hidden
	}
	if err = s.recheck("read"); err != nil {
		return false, err
	}
	return len(ids) == 1, nil
}

// The delegated user's Jira timezone must be UTC for JQL date literals.
func (s session) search(from time.Time, target *source.Snapshot) ([]string, error) {
	jql := "project = " + strconv.Quote(s.route.Project)
	fields := "id"
	if target != nil {
		if !decimal.MatchString(target.TicketID) || target.TicketID != s.Binding.ExternalID {
			return nil, source.Hidden
		}
		fields = "project,updated"
		jql += " AND id = " + target.TicketID
	}
	if !from.IsZero() {
		jql += " AND updated >= " + strconv.Quote(from.UTC().Format("2006-01-02 15:04"))
	}
	if q, exists := s.Binding.Filters["query"]; exists {
		expr, ok := q.(string)
		if !ok || strings.TrimSpace(expr) == "" {
			return nil, source.Hidden
		}
		jql += " AND (" + expr + ")"
	}
	jql += " ORDER BY id ASC"
	q := url.Values{"jql": {jql}, "fields": {fields}, "maxResults": {"100"}}
	path := "/search"
	cloud := s.route.Deployment == Cloud
	if cloud {
		path += "/jql"
	}
	var ids []string
	seen := map[string]bool{}
	total := -1
	for {
		if !cloud {
			q.Set("startAt", strconv.Itoa(len(ids)))
		}
		var p struct {
			Issues []struct {
				ID     string
				Fields struct {
					Project named
					Updated string
				}
			}
			WarningMessages []string
			StartAt, Total  *int
			NextPageToken   string
			IsLast          *bool
		}
		if e := s.call("GET", path+"?"+q.Encode(), nil, &p); e != nil {
			return nil, e
		}
		if len(p.WarningMessages) > 0 || p.Issues == nil || !cloud && (p.StartAt == nil || *p.StartAt != len(ids) || p.Total == nil) {
			return nil, unavailable
		}
		if !cloud {
			if total != -1 && total != *p.Total || len(ids)+len(p.Issues) > *p.Total {
				return nil, unavailable
			}
			total = *p.Total
		}
		for _, item := range p.Issues {
			if !decimal.MatchString(item.ID) || seen[item.ID] {
				return nil, source.Hidden
			}
			if target != nil {
				project := item.Fields.Project
				updated := date(item.Fields.Updated)
				if item.ID != target.TicketID || project.ID != s.route.Project && project.Key != s.route.Project || updated.IsZero() || revision(updated) != target.Version {
					return nil, source.Hidden
				}
			}
			seen[item.ID] = true
			ids = append(ids, item.ID)
		}
		if cloud {
			if p.NextPageToken == "" {
				if p.IsLast != nil && !*p.IsLast {
					return nil, unavailable
				}
				return ids, nil
			}
			if q.Get("nextPageToken") == p.NextPageToken {
				return nil, unavailable
			}
			q.Set("nextPageToken", p.NextPageToken)
		} else if len(ids) == *p.Total {
			return ids, nil
		}
		if len(p.Issues) == 0 {
			return nil, unavailable
		}
	}
}

type watermark struct {
	Binding string
	Epoch   int64
	Until   time.Time
}
type Decision struct {
	Change     source.Change
	Authorized bool
}

// Poll returns a whole verified window. The caller must commit every receipt
// through Sync.Receive(Poll, ...) before persisting the returned cursor.
func (a *Adapter) Poll(ctx context.Context, ref source.Reference, cursor string) ([]Decision, string, error) {
	s, e := a.open(ctx, ref, "sync")
	if e != nil {
		return nil, "", e
	}
	if ref.ExternalID != "" {
		return nil, "", source.Hidden
	}
	next := watermark{a.route.Binding, s.Binding.Epoch, time.Now().UTC()}
	var from time.Time
	if cursor != "" {
		data, e := base64.RawURLEncoding.DecodeString(cursor)
		var w watermark
		if e != nil || json.Unmarshal(data, &w) != nil || w.Binding != next.Binding || w.Epoch != next.Epoch || w.Until.IsZero() || !w.Until.Before(next.Until) {
			return nil, "", source.Hidden
		}
		from = w.Until.Add(-2 * time.Minute)
	}
	ids, e := s.search(from, nil)
	if e != nil {
		return nil, "", e
	}
	var result []Decision
	for _, id := range ids {
		obj := ref
		obj.ExternalID = id
		item, e := a.open(ctx, obj, "sync")
		if e != nil {
			return nil, "", e
		}
		expected := s.Binding
		expected.ExternalID = id
		if !reflect.DeepEqual(expected, item.Binding) {
			return nil, "", source.Hidden
		}
		r, e := item.load()
		if e != nil {
			return nil, "", e
		}
		hints := []native.Hint{}
		add := func(at time.Time, action, commentID string) {
			h := native.Hint{Kind: "issue", ExternalID: id, OccurredAt: at, ChangeRef: action + "-" + revision(at)}
			if commentID != "" {
				h.Kind = "comment"
				h.CommentID = commentID
			}
			hints = append(hints, h)
		}
		if !r.created.Before(from) {
			add(r.created, "created", "")
		}
		for _, change := range r.issue.Changelog.Histories {
			at := date(change.Created)
			if at.IsZero() {
				return nil, "", unavailable
			}
			if !at.Before(from) && !at.Equal(r.created) {
				add(at, "updated", "")
			}
		}
		for _, c := range r.comments {
			at := date(c.Updated)
			if at.Before(from) {
				continue
			}
			action := "updated"
			if date(c.Created).Equal(at) {
				action = "created"
			}
			add(at, action, c.ID)
		}
		current := false
		for _, h := range hints {
			if h.OccurredAt.Equal(r.updated) {
				current = true
			}
		}
		if !current && !r.updated.Before(from) {
			add(r.updated, "updated", "")
		}
		for _, h := range hints {
			c, ok, e := item.decide(r, eventKey(a.route, h), h)
			if e != nil {
				return nil, "", e
			}
			result = append(result, Decision{c, ok})
		}
		if e = item.recheck("sync"); e != nil {
			return nil, "", e
		}
	}
	if e = s.recheck("sync"); e != nil {
		return nil, "", e
	}
	data, _ := json.Marshal(next)
	return result, base64.RawURLEncoding.EncodeToString(data), nil
}

func (a *Adapter) Changes(ctx context.Context, r source.Reference, cursor string) (source.Page, error) {
	events, next, e := a.Poll(ctx, r, cursor)
	if e != nil {
		return source.Page{}, e
	}
	p := source.Page{NextCursor: next}
	for _, event := range events {
		p.Changes = append(p.Changes, event.Change)
	}
	return p, nil
}
