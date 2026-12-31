// Package tracker reads native issues under a single, caller-authorized grant.
// Callers hold workspace, binding and credential locks through each operation.
package tracker

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrDenied      = errors.New("tracker: access denied")
	ErrConflict    = errors.New("tracker: revision conflict")
	ErrUnavailable = errors.New("tracker: unavailable")
	ErrUnknown     = errors.New("tracker: write outcome unknown")
	decimal        = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
	projectKey     = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,127}$`)
)

type Config struct {
	Org, Kind, BaseURL, Project, Deployment, Token, Username, ActorID string
	ExpectedRevision                                                  string
	roots                                                             *x509.CertPool
	reuse                                                             bool
}

type Issue struct {
	ID, Key, Title, Description, ReporterID, Status, IssueType, Priority, Revision string
	Closed                                                                         bool
	CreatedAt, UpdatedAt                                                           time.Time
	nativeUpdated                                                                  time.Time
	Labels, Components                                                             []string
	Messages                                                                       []Message
	Attachments                                                                    []Attachment
}

type Message struct {
	ID, AuthorID, Body, Operation string
	Formatted                     bool
	CreatedAt, UpdatedAt          time.Time
}

type Attachment struct {
	ID, Name, ContentType string
	Size                  int64
	digest                string
}

func ValidDeployment(kind, endpoint, deployment string) bool {
	return endpoint != "" && (kind == "jira" && (deployment == "jira_cloud" || deployment == "jira_data_center") ||
		kind == "gitlab" && (deployment == "gitlab_com" || deployment == "gitlab_self_managed"))
}

func NewConfig(org, kind, endpoint, project string, bindingConfig json.RawMessage, token []byte) (Config, error) {
	var b struct{ Native struct{ Deployment string } }
	if json.Unmarshal(bindingConfig, &b) != nil || !ValidDeployment(kind, endpoint, b.Native.Deployment) || len(token) == 0 {
		return Config{}, ErrDenied
	}
	c := Config{Org: org, Kind: kind, BaseURL: endpoint, Project: project, Deployment: b.Native.Deployment, Token: string(token)}
	if !c.ValidProject() {
		return Config{}, ErrDenied
	}
	return c, nil
}

func (c Config) ValidProject() bool {
	return (c.Kind == "gitlab" || c.Kind == "jira") && decimal.MatchString(c.Project) || c.Kind == "jira" && projectKey.MatchString(c.Project)
}

// Resolve only a unique exact allowlist entry. Never resolve a hostname from
// provider data, use a proxy, or follow redirects with delegated credentials.
func (c Config) address() (string, error) {
	u, e := url.Parse(c.BaseURL)
	var list []struct{ OrganizationID, Kind, Endpoint, IP string }
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(c.BaseURL, "?#%\\") ||
		(u.Path != "" && u.Path != "/" && path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/")) ||
		c.Org == "" || json.Unmarshal([]byte(os.Getenv("AIREDALE_CONNECTION_ENDPOINTS")), &list) != nil {
		return "", ErrDenied
	}
	var addr string
	for _, v := range list {
		if v.OrganizationID != c.Org || v.Kind != c.Kind || v.Endpoint != c.BaseURL {
			continue
		}
		ip, e := netip.ParseAddr(v.IP)
		if e != nil || ip.Zone() != "" || addr != "" || (!ip.Unmap().IsGlobalUnicast() && !ip.Unmap().IsLoopback()) {
			return "", ErrDenied
		}
		port := u.Port()
		if port == "" {
			port = "443"
		}
		addr = net.JoinHostPort(ip.Unmap().String(), port)
	}
	if addr == "" {
		return "", ErrDenied
	}
	return addr, nil
}

type session struct {
	Config
	ctx                     context.Context
	base, actor, addressPin string
	transport               *http.Transport
	timezone                string
	received                int64
}

func (s *session) request(route string, in any, limit int64) ([]byte, http.Header, error) {
	addr, e := s.address()
	if e != nil || addr != s.addressPin {
		return nil, nil, ErrDenied
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	method, failure := "GET", ErrUnavailable
	var buf bytes.Buffer
	if in != nil {
		method, failure = "POST", ErrUnknown
		if json.NewEncoder(&buf).Encode(in) != nil {
			return nil, nil, ErrDenied
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, s.base+route, &buf)
	if e != nil {
		return nil, nil, ErrDenied
	}
	if s.Kind == "gitlab" {
		req.Header.Set("PRIVATE-TOKEN", s.Token)
	} else if s.Username != "" {
		req.SetBasicAuth(s.Username, s.Token)
	} else {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, e := s.transport.RoundTrip(req)
	if e != nil {
		return nil, nil, failure
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403, 404:
		return nil, nil, ErrDenied
	case 409, 412:
		return nil, nil, ErrConflict
	case 200, 201:
	default:
		return nil, nil, failure
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || int64(len(data)) > limit {
		return nil, nil, failure
	}
	// Bound the aggregate size as well as each response in a paginated read.
	s.received += int64(len(data))
	if s.received > 64<<20 {
		return nil, nil, failure
	}
	return data, res.Header, nil
}

func (s *session) get(route string, out any) error {
	b, _, e := s.request(route, nil, 8<<20)
	if e != nil {
		return e
	}
	if json.Unmarshal(b, out) != nil {
		return ErrUnavailable
	}
	return nil
}

func connect(ctx context.Context, c Config, project bool) (*session, error) {
	if !ValidDeployment(c.Kind, c.BaseURL, c.Deployment) || strings.TrimSpace(c.Token) == "" || project && !c.ValidProject() {
		return nil, ErrDenied
	}
	addr, e := c.address()
	if e != nil {
		return nil, e
	}
	s := &session{Config: c, ctx: ctx, addressPin: addr, base: strings.TrimSuffix(c.BaseURL, "/")}
	s.transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: c.roots}, DisableKeepAlives: !c.reuse, MaxIdleConnsPerHost: readers, IdleConnTimeout: 10 * time.Second, DisableCompression: true, MaxResponseHeaderBytes: 32768,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		}}
	switch c.Deployment {
	case "jira_cloud":
		s.base += "/rest/api/3"
	case "jira_data_center":
		s.base += "/rest/api/2"
	default:
		s.base += "/api/v4"
	}
	if c.Kind == "jira" {
		var me jiraUser
		if e = s.get("/myself", &me); e != nil {
			return nil, e
		}
		if !me.Active {
			return nil, ErrDenied
		}
		s.actor = s.userID(me)
		s.timezone = me.TimeZone
	} else {
		var me struct {
			ID    json.Number
			State string
		}
		if e = s.get("/user", &me); e != nil {
			return nil, e
		}
		if me.State != "active" || !decimal.MatchString(me.ID.String()) {
			return nil, ErrDenied
		}
		s.actor = me.ID.String()
	}
	if strings.TrimSpace(s.actor) == "" || c.ActorID != "" && c.ActorID != s.actor {
		return nil, ErrDenied
	}
	if project {
		if e = s.projectAccess(); e != nil {
			return nil, e
		}
	}
	return s, nil
}

func (s *session) projectAccess() error {
	if s.Kind == "jira" {
		var p named
		if e := s.get("/project/"+s.Project, &p); e != nil {
			return e
		}
		if !s.matchesProject(p) {
			return ErrDenied
		}
	} else {
		var p struct{ ID json.Number }
		if e := s.get(s.projectPath(), &p); e != nil {
			return e
		}
		if p.ID.String() != s.Project {
			return ErrDenied
		}
	}
	return nil
}

func Probe(ctx context.Context, c Config) (string, error) {
	s, e := connect(ctx, c, false)
	if e != nil {
		return "", e
	}
	return s.actor, nil
}

func Check(ctx context.Context, c Config, id string) error {
	if id == "" {
		_, e := connect(ctx, c, true)
		return e
	}
	_, e := Read(ctx, c, id)
	return e
}

func Read(ctx context.Context, c Config, id string) (Issue, error) {
	s, e := connect(ctx, c, true)
	if e != nil {
		return Issue{}, e
	}
	return s.read(id)
}

// readers bounds simultaneous issue reads so a listing cannot flood a source.
const readers = 6

// ReadMatching reads the listed issues that satisfy the binding filters. The
// account and project are verified once, then every issue is read live. A
// denied or filtered issue is omitted. Unavailability returns partial results
// and an error so callers requiring a complete snapshot can fail closed.
func ReadMatching(ctx context.Context, c Config, ids []string, binding json.RawMessage) (map[string]Issue, error) {
	// Connections are shared within this call only.
	c.reuse = true
	s, e := connect(ctx, c, true)
	if e != nil {
		return nil, e
	}
	defer s.transport.CloseIdleConnections()
	result := make(map[string]Issue, len(ids))
	var mu sync.Mutex
	var unavailable bool
	var wg sync.WaitGroup
	queue := make(chan string)
	for range min(readers, len(ids)) {
		wg.Go(func() {
			for id := range queue {
				one := *s // the size limit applies to each issue
				one.received = 0
				i, e := one.read(id)
				ok := false
				if e == nil {
					if i.ID != id || i.Revision == "" {
						e = ErrUnavailable
					} else {
						ok, e = one.matches(i, binding)
					}
				}
				mu.Lock()
				if e != nil && !errors.Is(e, ErrDenied) {
					unavailable = true
				}
				if e == nil && ok {
					result[id] = i
				}
				mu.Unlock()
			}
		})
	}
	for _, id := range ids {
		queue <- id
	}
	close(queue)
	wg.Wait()
	if unavailable {
		return result, ErrUnavailable
	}
	return result, nil
}

func (s *session) read(id string) (Issue, error) {
	if !decimal.MatchString(id) {
		return Issue{}, ErrDenied
	}
	var i Issue
	var e error
	if s.Kind == "jira" {
		i, e = s.jiraIssue(id)
	} else {
		i, e = s.gitlabIssue(id)
	}
	if e != nil {
		return Issue{}, e
	}
	if i.CreatedAt.IsZero() || i.UpdatedAt.IsZero() || strings.TrimSpace(i.Title) == "" || i.ReporterID == "" {
		return Issue{}, ErrUnavailable
	}
	i.nativeUpdated = i.UpdatedAt
	seen := map[string]bool{}
	for j := range i.Messages {
		m := &i.Messages[j]
		if !decimal.MatchString(m.ID) || seen[m.ID] || m.AuthorID == "" || m.UpdatedAt.IsZero() || m.CreatedAt.IsZero() {
			return Issue{}, ErrUnavailable
		}
		seen[m.ID] = true
		if m.UpdatedAt.After(i.UpdatedAt) {
			i.UpdatedAt = m.UpdatedAt
		}
		if m.AuthorID == s.actor && !m.Formatted {
			m.Operation, m.Body = unmark(m.Body)
		}
	}
	i.Revision = i.UpdatedAt.UTC().Format(time.RFC3339Nano)
	return i, nil
}
