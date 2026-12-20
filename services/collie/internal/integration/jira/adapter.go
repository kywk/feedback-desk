// Package jira connects a trusted Collie binding to Jira REST v3 or v2.
package jira

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"time"

	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
)

const (
	Cloud      = "jira_cloud"
	DataCenter = "jira_data_center"
)

var (
	_           native.Adapter = (*Adapter)(nil)
	decimal                    = regexp.MustCompile("^[1-9][0-9]*$")
	unavailable                = errors.New("jira unavailable")
)

// Access must obtain a fresh scope.Access result for this binding/action,
// a delegated Authorization header, and the intersection of grant, configured
// and last probed capabilities. End the transaction before returning.
type Access func(context.Context, string, source.Reference, string) (Grant, error)
type Grant struct {
	Binding       source.Binding
	Authorization string
	ServiceActor  string
	Permissions   Permissions
	// DoneStatuses maps Jira status IDs to closed states for changelog replay.
	DoneStatuses []string
}
type Permissions struct {
	Level               string
	Fields, Transitions []string
}
type Policy struct {
	Access Access
	Secret func(context.Context, native.Route) ([]byte, error)
	// Trigger checks author rights and excludes recorded outbound operations.
	Trigger func(context.Context, source.Binding, source.Change, string) (bool, error)
	// Release must check the live receipt, epoch, takeover and egress policy
	// for this exact mutation. It must reject unapproved content.
	Release func(context.Context, source.Binding, Mutation) error
}
type Adapter struct {
	route  native.Route
	policy Policy
	client http.Client
	base   string
}

func New(client *http.Client, r native.Route, p Policy) (*Adapter, error) {
	u, e := url.Parse(r.Endpoint)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery || strings.Contains(u.Path, "..") || r.Provider != "jira" || uuid.Validate(r.Binding) != nil || strings.TrimSpace(r.Project) == "" || client == nil || p.Access == nil {
		return nil, source.Hidden
	}
	version := map[string]string{Cloud: "3", DataCenter: "2"}[r.Deployment]
	if version == "" {
		return nil, source.Hidden
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Timeout <= 0 {
		c.Timeout = 15 * time.Second
	}
	return &Adapter{r, p, c, strings.TrimRight(r.Endpoint, "/") + "/rest/api/" + version}, nil
}
func (*Adapter) Kind() string { return "jira" }

type session struct {
	*Adapter
	Grant
	ctx context.Context
}

func (a *Adapter) open(ctx context.Context, r source.Reference, action string) (session, error) {
	if r.Kind != "jira" || r.Project != a.route.Project || r.Endpoint != a.route.Endpoint || r.Actor == "" || r.Connection == "" || (!decimal.MatchString(r.ExternalID) && !(action == "sync" && r.ExternalID == "")) {
		return session{}, source.Hidden
	}
	g, e := a.policy.Access(ctx, a.route.Binding, r, action)
	if e != nil {
		return session{}, e
	}
	if g.Binding.Reference != r || !g.Binding.Staff || g.Authorization == "" || g.ServiceActor == "" {
		return session{}, source.Hidden
	}
	s := session{a, g, ctx}
	var me user
	if e = s.call("GET", "/myself", nil, &me); e != nil {
		return session{}, e
	}
	if s.actor(me) != r.Actor || !me.Active {
		return session{}, source.Hidden
	}
	return s, nil
}
func (s session) recheck(action string) error {
	g, e := s.policy.Access(s.ctx, s.route.Binding, s.Binding.Reference, action)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(s.Grant, g) {
		return source.Hidden
	}
	return nil
}
func (s session) call(method, path string, in, out any) error {
	var body bytes.Buffer
	if in != nil && json.NewEncoder(&body).Encode(in) != nil {
		return source.Hidden
	}
	req, e := http.NewRequestWithContext(s.ctx, method, s.base+path, &body)
	if e != nil {
		return source.Hidden
	}
	req.Header.Set("Authorization", s.Authorization)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := s.client.Do(req)
	failure := unavailable
	if method != "GET" {
		failure = source.Unknown
	}
	if e != nil {
		return failure
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403, 404:
		return source.Hidden
	case 200, 201, 204:
	default:
		return failure
	}
	if out != nil {
		const limit = 8 << 20
		b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if e != nil || len(b) > limit || json.Unmarshal(b, out) != nil {
			return failure
		}
	}
	return nil
}
func (s session) issuePath() string { return "/issue/" + s.Binding.ExternalID }

type user struct {
	AccountID, Key, Name string
	Active               bool
}

func (s session) actor(u user) string {
	if s.route.Deployment == Cloud {
		return u.AccountID
	}
	return u.Key
}
