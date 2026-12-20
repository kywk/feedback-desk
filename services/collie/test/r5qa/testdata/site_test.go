package worker

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"collie/internal/integration/jira"
	"github.com/google/uuid"
)

type object = map[string]any

const (
	projectID = "7"
	actorID   = "11"
	serviceID = "99"
	query     = "qa-ready"
	jiraQuery = "priority = High"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func stamp(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
func recent() time.Time         { return time.Now().UTC().Add(-time.Second).Truncate(time.Millisecond) }
func newID() string             { return uuid.Must(uuid.NewV7()).String() }
func stringID(n int) string     { return strconv.Itoa(n) }
func person(id string) object {
	n, _ := strconv.Atoi(id)
	return object{"accountId": id, "key": id, "name": id, "id": n, "active": true, "state": "active"}
}

type testNote struct {
	id      int
	at      time.Time
	body    any
	private bool
	actor   string
}

type testIssue struct {
	id                   int
	created, updated     time.Time
	title                string
	author               string
	labels               []string
	closed, confidential bool
	matches              bool
	notes                []testNote
	histories            []object
}

func issueAt(id int, at time.Time) *testIssue {
	return &testIssue{id: id, created: at, updated: at, title: "QA synthetic issue", author: actorID, labels: []string{"ready"}, matches: true}
}

func (i *testIssue) note(at time.Time, body any, private bool) {
	i.notes = append(i.notes, testNote{id: 9000 + len(i.notes), at: at, body: body, private: private, actor: actorID})
	i.updated = at
}

func (i *testIssue) change(at time.Time, closed bool) {
	from, to := "1", "1"
	if i.closed {
		from = "2"
	}
	if closed {
		to = "2"
	}
	items := []object{{"field": "summary"}}
	if from != to {
		items = []object{{"field": "status", "from": from, "to": to}}
	}
	i.histories = append(i.histories, object{"id": stringID(len(i.histories) + 1), "created": stamp(at), "author": person(actorID), "items": items})
	i.updated, i.closed = at, closed
}

func (i *testIssue) jiraRow(cloud bool) object {
	state, category, status := "Open", "new", "1"
	if i.closed {
		state, category, status = "Done", "done", "2"
	}
	var description any = "synthetic description"
	if cloud {
		description = adf("synthetic description")
	}
	return object{"id": stringID(i.id), "fields": object{
		"project": object{"id": projectID, "key": "QA"}, "created": stamp(i.created), "updated": stamp(i.updated),
		"summary": i.title, "description": description, "reporter": person(i.author), "creator": person(i.author),
		"labels": i.labels, "status": object{"id": status, "name": state, "statusCategory": object{"key": category}},
		"issuetype": object{"name": "Bug"}, "priority": object{"name": "High"}, "components": []object{{"name": "core"}},
	}, "changelog": object{"histories": i.histories}}
}

func (i *testIssue) gitlabRow() object {
	state := "opened"
	if i.closed {
		state = "closed"
	}
	return object{"id": i.id, "iid": i.id - 100, "project_id": 7, "author": person(i.author), "title": i.title,
		"description": "synthetic description", "state": state, "issue_type": "issue", "confidential": i.confidential,
		"labels": i.labels, "created_at": stamp(i.created), "updated_at": stamp(i.updated)}
}

func (n testNote) jiraRow() object {
	row := object{"id": stringID(n.id), "created": stamp(n.at), "updated": stamp(n.at), "author": person(n.actor), "updateAuthor": person(n.actor), "body": n.body}
	if n.private {
		row["visibility"] = object{"type": "role", "value": "QA-private"}
	}
	return row
}

func (n testNote) gitlabRow(id int) object {
	return object{"id": n.id, "noteable_id": id, "noteable_type": "Issue", "author": person(n.actor), "body": n.body,
		"system": false, "internal": n.private, "confidential": n.private, "created_at": stamp(n.at), "updated_at": stamp(n.at)}
}

func adf(body string) object {
	return object{"type": "doc", "version": 1, "content": []object{{"type": "paragraph", "content": []object{{"type": "text", "text": body}}}}}
}

// Each deployment has a separate TLS listener and credential. Even gitlab.com
// is resolved solely by this dialer. It never performs DNS or a real-site dial.
func certificate(t *testing.T) ([]byte, []byte, tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: newID()}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"gitlab.com", "localhost"}, IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
		BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	must(t, err)
	secret, err := x509.MarshalECPrivateKey(key)
	must(t, err)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: secret})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	must(t, err)
	return certPEM, keyPEM, pair
}

func confinedClient(t *testing.T, origin, address string, cert []byte) *http.Client {
	t.Helper()
	u, err := url.Parse(origin)
	must(t, err)
	expected := u.Host
	if u.Port() == "" {
		expected += ":443"
	}
	host, _, err := net.SplitHostPort(address)
	must(t, err)
	if host != "127.0.0.1" {
		t.Fatal("loopback fixture required")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(cert) {
		t.Fatal("fixture certificate")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != expected {
				return nil, fmt.Errorf("unapproved fixture address")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", address)
		}}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type site struct {
	mu                                                    sync.Mutex
	t                                                     *testing.T
	deployment, endpoint, token, serviceToken, hookSecret string
	cert                                                  []byte
	client                                                *http.Client
	issues                                                map[int]*testIssue
	offline, staleProof, noWrite, loseReply               bool
	requests, writes, posts                               int
}

func newSite(t *testing.T, deployment string) *site {
	t.Helper()
	s := &site{t: t, deployment: deployment, token: newID(), serviceToken: newID(), hookSecret: newID(), issues: map[int]*testIssue{}}
	cert, _, pair := certificate(t)
	s.cert = cert
	server := httptest.NewUnstartedServer(http.HandlerFunc(s.serve))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	s.endpoint = server.URL
	if deployment == "gitlab_com" {
		s.endpoint = "https://gitlab.com"
	}
	s.client = confinedClient(t, s.endpoint, server.Listener.Addr().String(), cert)
	return s
}

func (s *site) jira() bool { return strings.HasPrefix(s.deployment, "jira_") }
func (s *site) inventory(issues ...*testIssue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.issues = map[int]*testIssue{}
	for _, issue := range issues {
		s.issues[issue.id] = issue
	}
	s.offline, s.staleProof, s.noWrite, s.loseReply = false, false, false, false
}
func (s *site) counts() (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests, s.writes, s.posts
}

func (s *site) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	origin, _ := url.Parse(s.endpoint)
	token := r.Header.Get("PRIVATE-TOKEN")
	if s.jira() {
		token = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	actor := actorID
	if token == s.serviceToken {
		actor = serviceID
	}
	if r.TLS == nil || r.Host != origin.Host || (token != s.token && token != s.serviceToken) {
		s.t.Error("request lacked expected TLS, origin or delegated credential")
		w.WriteHeader(401)
		return
	}
	if s.offline {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if s.jira() {
		s.serveJira(w, r, actor)
		return
	}
	s.serveGitLab(w, r, actor)
}

func reply(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }

func (s *site) readPayload(w http.ResponseWriter, r *http.Request) object {
	var body object
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		s.t.Error("invalid outbound JSON")
		w.WriteHeader(400)
		return nil
	}
	return body
}

var exactJQL = regexp.MustCompile(`\bid = (\d+)\b`)

func (s *site) serveJira(w http.ResponseWriter, r *http.Request, caller string) {
	cloud := s.deployment == jira.Cloud
	prefix := "/rest/api/2"
	if cloud {
		prefix = "/rest/api/3"
	}
	path, ok := strings.CutPrefix(r.URL.Path, prefix)
	if !ok {
		s.t.Error("wrong Jira REST version")
		w.WriteHeader(404)
		return
	}
	q := r.URL.Query()
	switch path {
	case "/myself":
		reply(w, person(caller))
		return
	case "/mypermissions":
		p := object{}
		for _, name := range []string{"BROWSE_PROJECTS", "ADD_COMMENTS", "EDIT_ISSUES", "TRANSITION_ISSUES"} {
			p[name] = object{"havePermission": name == "BROWSE_PROJECTS" || !s.noWrite}
		}
		reply(w, object{"permissions": p})
		return
	case "/search", "/search/jql":
		jql := q.Get("jql")
		if (path == "/search/jql") != cloud || !strings.HasPrefix(jql, `project = "7"`) || !strings.HasSuffix(jql, "ORDER BY id ASC") {
			s.t.Error("Jira query lacked project/version scope")
			w.WriteHeader(400)
			return
		}
		var target string
		if m := exactJQL.FindStringSubmatch(jql); len(m) == 2 {
			target = m[1]
		}
		rows := []object{}
		for _, i := range s.issues {
			if target != "" && target != stringID(i.id) || strings.Contains(jql, "("+jiraQuery+")") && !i.matches {
				continue
			}
			row := i.jiraRow(cloud)
			if target != "" && s.staleProof {
				row["fields"].(object)["updated"] = stamp(i.updated.Add(-time.Minute))
			}
			rows = append(rows, row)
		}
		slices.SortFunc(rows, func(a, b object) int { return strings.Compare(a["id"].(string), b["id"].(string)) })
		reply(w, object{"issues": rows, "startAt": 0, "total": len(rows), "isLast": true})
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) < 2 || parts[0] != "issue" {
		w.WriteHeader(404)
		return
	}
	id, _ := strconv.Atoi(parts[1])
	i := s.issues[id]
	if i == nil {
		w.WriteHeader(404)
		return
	}
	tail := strings.Join(parts[2:], "/")
	if r.Method == "GET" {
		switch tail {
		case "":
			reply(w, i.jiraRow(cloud))
		case "comment":
			rows := []object{}
			for _, n := range i.notes {
				rows = append(rows, n.jiraRow())
			}
			reply(w, object{"startAt": 0, "total": len(rows), "comments": rows})
		case "transitions":
			reply(w, object{"transitions": []object{{"id": "7"}, {"id": "8"}}})
		case "editmeta":
			reply(w, object{"fields": object{"summary": object{"operations": []string{"set"}}, "description": object{"operations": []string{"set"}}}})
		default:
			w.WriteHeader(404)
		}
		return
	}
	if s.noWrite {
		w.WriteHeader(403)
		return
	}
	body := s.readPayload(w, r)
	if body == nil {
		return
	}
	s.writes++
	now := time.Now().UTC().Truncate(time.Millisecond)
	if !now.After(i.updated) {
		now = i.updated.Add(time.Millisecond)
	}
	switch {
	case tail == "comment" && r.Method == "POST":
		s.posts++
		if _, ok := body["body"].(object); ok != cloud {
			s.t.Error("wrong Jira comment representation")
		}
		i.note(now, body["body"], false)
		i.notes[len(i.notes)-1].actor = caller
		if s.loseReply {
			s.loseReply = false
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(201)
		reply(w, object{"id": stringID(i.notes[len(i.notes)-1].id)})
	case tail == "" && r.Method == "PUT":
		fields, _ := body["fields"].(object)
		i.title, _ = fields["summary"].(string)
		i.change(now, i.closed)
		w.WriteHeader(204)
	case tail == "transitions" && r.Method == "POST":
		i.change(now, true)
		w.WriteHeader(204)
	default:
		s.t.Error("unexpected Jira mutation")
		w.WriteHeader(400)
	}
}

func (s *site) serveGitLab(w http.ResponseWriter, r *http.Request, caller string) {
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v4")
	if !ok {
		s.t.Error("wrong GitLab API version")
		w.WriteHeader(404)
		return
	}
	if path == "/user" {
		reply(w, person(caller))
		return
	}
	if path == "/projects/7" {
		level := 30
		if s.noWrite {
			level = 0
		}
		reply(w, object{"id": 7, "archived": false, "issues_access_level": "enabled", "permissions": object{"project_access": object{"access_level": level}}})
		return
	}
	const list = "/projects/7/issues"
	if r.Method == "GET" && path == list {
		q := r.URL.Query()
		if q.Get("scope") != "all" || q.Get("per_page") != "100" || q.Get("page") != "1" {
			s.t.Error("GitLab query lacked scoped pagination")
			w.WriteHeader(400)
			return
		}
		rows := []object{}
		for _, i := range s.issues {
			if q.Get("iids[]") != "" && q.Get("iids[]") != stringID(i.id-100) || q.Get("search") != "" && !i.matches {
				continue
			}
			if since, err := time.Parse(time.RFC3339Nano, q.Get("updated_after")); err == nil && i.updated.Before(since) {
				continue
			}
			row := i.gitlabRow()
			if q.Get("search") != "" && s.staleProof {
				row["updated_at"] = stamp(i.updated.Add(-time.Minute))
			}
			rows = append(rows, row)
		}
		reply(w, rows)
		return
	}
	if id, ok := strings.CutPrefix(path, "/issues/"); ok {
		n, _ := strconv.Atoi(id)
		if i := s.issues[n]; i != nil {
			reply(w, i.gitlabRow())
			return
		}
		w.WriteHeader(404)
		return
	}
	tail, ok := strings.CutPrefix(path, list+"/")
	if !ok {
		w.WriteHeader(404)
		return
	}
	parts := strings.Split(tail, "/")
	iid, _ := strconv.Atoi(parts[0])
	i := s.issues[iid+100]
	if i == nil {
		w.WriteHeader(404)
		return
	}
	notes := len(parts) == 2 && parts[1] == "notes"
	if r.Method == "GET" {
		if notes {
			rows := []object{}
			for _, n := range i.notes {
				rows = append(rows, n.gitlabRow(i.id))
			}
			reply(w, rows)
		} else {
			reply(w, i.gitlabRow())
		}
		return
	}
	if s.noWrite {
		w.WriteHeader(403)
		return
	}
	body := s.readPayload(w, r)
	if body == nil {
		return
	}
	s.writes++
	now := time.Now().UTC().Truncate(time.Millisecond)
	if !now.After(i.updated) {
		now = i.updated.Add(time.Millisecond)
	}
	if notes && r.Method == "POST" {
		s.posts++
		i.note(now, body["body"], false)
		i.notes[len(i.notes)-1].actor = caller
		if s.loseReply {
			s.loseReply = false
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(201)
		reply(w, i.notes[len(i.notes)-1].gitlabRow(i.id))
		return
	}
	if !notes && r.Method == "PUT" {
		if title, ok := body["title"].(string); ok {
			i.title = title
		}
		if state, ok := body["state_event"].(string); ok {
			i.closed = state == "close"
		}
		i.change(now, i.closed)
		reply(w, i.gitlabRow())
		return
	}
	s.t.Error("unexpected GitLab mutation")
	w.WriteHeader(400)
}

func (s *site) hook(i *testIssue, action string, event string, note *testNote) ([]byte, http.Header) {
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	var payload object
	if s.jira() {
		kind := "jira:issue_" + action
		if note != nil {
			kind = "comment_" + action
		}
		payload = object{"webhookEvent": kind, "timestamp": i.updated.UnixMilli(), "issue": i.jiraRow(s.deployment == jira.Cloud)}
		if note != nil {
			payload["comment"] = note.jiraRow()
		}
		if s.deployment == jira.Cloud {
			h.Set("X-Atlassian-Webhook-Identifier", event)
		}
	} else {
		payload = object{"object_kind": "issue", "project": object{"id": 7}, "object_attributes": object{"id": i.id, "iid": i.id - 100, "action": action, "updated_at": stamp(i.updated), "title": "QA raw notification"}}
		h.Set("X-Gitlab-Event", "Issue Hook")
		if note != nil {
			payload["object_kind"] = "note"
			payload["issue"] = object{"id": i.id, "iid": i.id - 100}
			payload["object_attributes"] = object{"id": note.id, "noteable_id": i.id, "noteable_type": "Issue", "updated_at": stamp(note.at), "action": action, "note": note.body}
			h.Set("X-Gitlab-Event", "Note Hook")
		}
		h.Set("X-Gitlab-Event-UUID", event)
	}
	body, _ := json.Marshal(payload)
	s.sign(h, body)
	return body, h
}

func (s *site) sign(h http.Header, body []byte) {
	if s.jira() {
		mac := hmac.New(sha256.New, []byte(s.hookSecret))
		mac.Write(body)
		h.Set("X-Hub-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
	} else {
		h.Set("X-Gitlab-Token", s.hookSecret)
	}
}
