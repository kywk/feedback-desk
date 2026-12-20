// Package gitlab implements a binding-scoped GitLab REST v4 adapter.
package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
)

var _ native.Adapter = (*Adapter)(nil)
var Unavailable = errors.New("gitlab unavailable")

type Capabilities struct {
	Level               string
	Fields, Transitions []string
}

// Session is resolved afresh from trusted configuration. Rights is the
// intersection of binding, grant, workspace, token scopes and last probe.
type Session struct {
	Binding          source.Binding
	Token, ServiceID string
	Rights           Capabilities
	Confidential     bool
}

// Check is the host's live object/receipt policy. For writes it must fence
// epoch, takeover, operation and exact outbound content. For events supply
// the verified editor (GitLab author alone does not identify an editor).
type Check struct {
	Action, Operation, Version, Body, Field string
	Change                                  source.Change
	Author                                  string
}
type Decision struct {
	Rights        Capabilities
	Editor        string
	Trigger, Echo bool
}
type Access interface {
	Resolve(context.Context, native.Route, source.Reference) (Session, error)
	Secret(context.Context, native.Route) (string, error)
	Check(context.Context, source.Binding, Check) (Decision, error)
}
type Adapter struct {
	client http.Client
	route  native.Route
	access Access
}

func (*Adapter) Kind() string { return "gitlab" }
func number(s string) bool {
	n, e := strconv.ParseInt(s, 10, 64)
	return e == nil && n > 0 && strconv.FormatInt(n, 10) == s
}
func New(client *http.Client, r native.Route, access Access) (*Adapter, error) {
	u, e := url.Parse(r.Endpoint)
	if client == nil || access == nil || e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(r.Endpoint, "#%\\") || strings.Contains(u.Path, "..") || r.Provider != "gitlab" || !number(r.Project) || uuid.Validate(r.Binding) != nil ||
		!(r.Deployment == "gitlab_com" && strings.TrimSuffix(r.Endpoint, "/") == "https://gitlab.com" || r.Deployment == "gitlab_self_managed") {
		return nil, source.Hidden
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Timeout <= 0 {
		c.Timeout = 15 * time.Second
	}
	return &Adapter{c, r, access}, nil
}

type api struct {
	*Adapter
	Session
	ctx context.Context
}

func (a *Adapter) connect(ctx context.Context, r source.Reference) (*api, error) {
	if r.Kind != "gitlab" || r.Endpoint != a.route.Endpoint || r.Project != a.route.Project || !number(r.Actor) || uuid.Validate(r.Connection) != nil || r.ExternalID != "" && !number(r.ExternalID) {
		return nil, source.Hidden
	}
	s, e := a.access.Resolve(ctx, a.route, r)
	if e != nil {
		return nil, e
	}
	if s.Binding.Reference != r || s.Token == "" || !number(s.ServiceID) || s.Binding.Enabled.IsZero() || rank(s.Rights.Level) == 0 {
		return nil, source.Hidden
	}
	g := &api{a, s, ctx}
	var user person
	if e = g.call("GET", "/user", nil, &user); e != nil {
		return nil, e
	}
	if user.ID.String() != r.Actor || user.State != "active" {
		return nil, source.Hidden
	}
	return g, nil
}
func (g *api) project() string { return "/projects/" + g.route.Project }
func (g *api) call(method, path string, payload any, out any) error {
	var body []byte
	if payload != nil {
		var e error
		body, e = json.Marshal(payload)
		if e != nil {
			return source.Hidden
		}
	}
	req, e := http.NewRequestWithContext(g.ctx, method, strings.TrimSuffix(g.route.Endpoint, "/")+"/api/v4"+path, bytes.NewReader(body))
	if e != nil {
		return source.Hidden
	}
	req.Header.Set("PRIVATE-TOKEN", g.Token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := g.client.Do(req)
	if e != nil {
		return Unavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403, 404:
		return source.Hidden
	case 200, 201:
	default:
		return Unavailable
	}
	const limit = 8 << 20
	raw, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return Unavailable
	}
	return nil
}

// Use numbered pages, never an upstream Link target carrying credentials.
func pages[T any](g *api, path string, q url.Values) ([]T, error) {
	var all []T
	q.Set("per_page", "100")
	for i := 1; i <= 1000; i++ {
		q.Set("page", strconv.Itoa(i))
		var items []T
		if e := g.call("GET", path+"?"+q.Encode(), nil, &items); e != nil {
			return nil, e
		}
		if items == nil {
			return nil, Unavailable
		}
		all = append(all, items...)
		if len(items) < 100 {
			return all, nil
		}
	}
	return nil, Unavailable
}

type person struct {
	ID    json.Number
	State string
}
type issue struct {
	ID, IID                   json.Number
	Project                   json.Number `json:"project_id"`
	Author                    person
	Title, Description, State string
	Attachments               json.RawMessage
	Type                      string `json:"issue_type"`
	Confidential              *bool
	Labels                    []string
	Updated                   time.Time `json:"updated_at"`
	Created                   time.Time `json:"created_at"`
}
type note struct {
	ID               json.Number
	Target           json.Number `json:"noteable_id"`
	Type             string      `json:"noteable_type"`
	Author           person
	Body             string
	System, Internal *bool
	Confidential     bool
	Created          time.Time `json:"created_at"`
	Updated          time.Time `json:"updated_at"`
}
type record struct {
	issue
	notes []note
	snap  source.Snapshot
	path  string
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func (g *api) read(id string) (record, error) {
	var r record
	if !number(id) {
		return r, source.Hidden
	}
	// Stable global issue ID locates the project IID, never trust a webhook IID.
	var locator issue
	if e := g.call("GET", "/issues/"+id, nil, &locator); e != nil {
		return r, e
	}
	if locator.ID.String() != id || locator.Project.String() != g.route.Project || !number(locator.IID.String()) {
		return r, source.Hidden
	}
	r.path = g.project() + "/issues/" + locator.IID.String()
	if e := g.call("GET", r.path, nil, &r.issue); e != nil {
		return r, e
	}
	if r.ID != locator.ID || r.Project != locator.Project || r.IID != locator.IID || r.Confidential == nil || *r.Confidential && !g.Confidential || !number(r.Author.ID.String()) || r.Updated.IsZero() || r.State != "opened" && r.State != "closed" {
		return r, source.Hidden
	}
	b := g.Binding
	b.ExternalID = id
	if _, e := g.access.Check(g.ctx, b, Check{Action: "read", Version: stamp(r.Updated)}); e != nil {
		return r, e
	}
	notes, e := pages[note](g, r.path+"/notes", url.Values{"order_by": {"created_at"}, "sort": {"asc"}})
	if e != nil {
		return r, e
	}
	status := "open"
	if r.State == "closed" {
		status = "closed"
	}
	r.snap = source.Snapshot{TicketID: id, Summary: r.Title, Description: r.Description, SourceState: r.State, Version: stamp(r.Updated), Control: "active", ReporterRef: r.Author.ID.String(), Status: status, IssueType: r.Type, Labels: r.Labels}
	// Intake requires nonblank text even when GitLab has a null description.
	if strings.TrimSpace(r.snap.Description) == "" {
		r.snap.Description = r.Title
	}
	latest := r.Updated
	for _, n := range notes {
		if n.Type != "Issue" || n.Confidential || n.Internal != nil && *n.Internal || n.System != nil && *n.System {
			continue
		}
		if n.Target != r.ID || n.Internal == nil || n.System == nil || !number(n.ID.String()) || !number(n.Author.ID.String()) || n.Updated.IsZero() {
			return r, source.Hidden
		}
		if n.Updated.After(latest) {
			latest = n.Updated
		}
		r.notes = append(r.notes, n)
	}
	r.snap.Version = stamp(latest)
	return r, nil
}
func (a *Adapter) Read(ctx context.Context, ref source.Reference) (source.Snapshot, error) {
	g, e := a.connect(ctx, ref)
	if e != nil {
		return source.Snapshot{}, e
	}
	r, e := g.read(ref.ExternalID)
	if e != nil {
		return source.Snapshot{}, e
	}
	return r.snap, nil
}
