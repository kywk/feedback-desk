// Package native exposes only the read side of R5 to management and analysis.
package native

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/objectstore"
	"collie/internal/source"
	route "collie/internal/source/native"
	"collie/internal/source/worker"
	"github.com/jackc/pgx/v5"
)

type Reader struct {
	airedale source.Reader
	routes   map[source.Reference]target
}

type target struct {
	reader  source.Reader
	binding string
	epoch   int64
	service bool
}

func New(s source.Scope, path string, airedale source.Reader) (*Reader, error) {
	return build(s, path, airedale, &http.Transport{IdleConnTimeout: time.Minute, TLSHandshakeTimeout: 10 * time.Second})
}

func build(s source.Scope, path string, fallback source.Reader, tr http.RoundTripper) (*Reader, error) {
	out := &Reader{fallback, make(map[source.Reference]target)}
	// R5 owns canonical field names, delegate validation and route uniqueness.
	// Validate the same private file we parse. Never start its delivery loop here.
	f, err := os.Open(path)
	if err != nil {
		return nil, source.Hidden
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 {
		return nil, source.Hidden
	}
	if _, err = worker.New(s, path); err != nil {
		return nil, err
	}
	var configs []worker.Config
	if json.NewDecoder(f).Decode(&configs) != nil {
		return nil, source.Hidden
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() || before.Size() != after.Size() {
		return nil, source.Hidden
	}
	client := &http.Client{Transport: tr}
	for _, c := range configs {
		for actor, d := range c.Delegates {
			p := access{c, s, d.CredentialFile}
			p.scope.User = d.User
			key := source.Reference{Kind: c.Provider, Connection: c.Connection, Endpoint: c.Endpoint, Project: c.Project, Actor: actor}
			var reader source.Reader
			switch c.Provider {
			case "jira":
				reader, err = jira.New(client, c.Route, jira.Policy{Access: p.jira})
			case "gitlab":
				reader, err = gitlab.New(client, c.Route, p)
			default:
				return nil, source.Hidden
			}
			if err != nil {
				return nil, err
			}
			out.routes[key] = target{reader, c.Binding, c.Epoch, actor == c.ServiceActor}
		}
	}
	return out, nil
}

func (r *Reader) Read(ctx context.Context, ref source.Reference) (source.Snapshot, error) {
	key := ref
	key.ExternalID = ""
	reader := r.routes[key].reader
	if ref.Kind == "airedale" {
		reader = r.airedale
	}
	if reader == nil {
		return source.Snapshot{}, source.Hidden
	}
	return reader.Read(ctx, ref)
}

var _ objectstore.ExternalReader = (*Reader)(nil)

func (r *Reader) OpenAttachment(ctx context.Context, a objectstore.Attachment) (io.ReadCloser, string, error) {
	key := a.Source
	key.ExternalID = ""
	t := r.routes[key]
	reader, ok := t.reader.(objectstore.ExternalReader)
	if !ok || t.service {
		return nil, "", source.Hidden
	}
	return reader.OpenAttachment(ctx, a)
}

type access struct {
	worker.Config
	scope source.Scope
	file  string
}

func (p access) live(ctx context.Context, r source.Reference) (b source.Binding, err error) {
	err = p.scope.Within(ctx, func(tx pgx.Tx) error {
		var e error
		b, e = p.scope.Access(ctx, tx, p.Binding, r.ExternalID, "read")
		if e != nil {
			return e
		}
		if !b.Staff || b.Reference != r || b.Instance != p.Instance || b.Epoch != p.Epoch {
			return source.Hidden
		}
		var ok bool
		e = tx.QueryRow(ctx, `select exists(select from source_bindings b join connection_grants g on g.id=b.grant_id join connections c on c.id=g.connection_id
 where b.id=$1 and g.id=$2 and c.secret_id=$3 and b.sync_mode=$4 and b.filters#>>'{native,deployment}'=$5
 and coalesce(b.filters#>>'{native,ingress}','')=$6 and coalesce(b.webhook_secret_id::text,'')=$7
 and coalesce(b.filters#>>'{native,verifySecretRef}','')=$7)`, p.Binding, p.Grant, p.SecretRef, p.Mode, p.Deployment, p.Ingress, p.VerifySecretRef).Scan(&ok)
		if e != nil {
			return e
		}
		if !ok {
			return source.Hidden
		}
		return nil
	})
	return
}

func (p access) session(ctx context.Context, r source.Reference) (source.Binding, string, error) {
	b, err := p.live(ctx, r)
	if err != nil {
		return b, "", err
	}
	f, err := os.Open(p.file)
	if err != nil {
		return b, "", source.Hidden
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return b, "", source.Hidden
	}
	raw, err := io.ReadAll(io.LimitReader(f, 16385))
	token := strings.TrimSuffix(string(raw), "\n")
	if err != nil || len(raw) > 16384 || strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n\x00") {
		return b, "", source.Hidden
	}
	return b, token, nil
}

func (p access) jira(ctx context.Context, id string, r source.Reference, action string) (jira.Grant, error) {
	if id != p.Binding || action != "read" {
		return jira.Grant{}, source.Hidden
	}
	b, t, e := p.session(ctx, r)
	return jira.Grant{Binding: b, Authorization: t, ServiceActor: p.ServiceActor, Permissions: jira.Permissions{Level: "read"}, DoneStatuses: p.DoneStatuses}, e
}
func (p access) Resolve(ctx context.Context, c route.Route, r source.Reference) (gitlab.Session, error) {
	if c != p.Route {
		return gitlab.Session{}, source.Hidden
	}
	b, t, e := p.session(ctx, r)
	return gitlab.Session{Binding: b, Token: t, ServiceID: p.ServiceActor, Rights: gitlab.Capabilities{Level: "read"}}, e
}
func (p access) Secret(context.Context, route.Route) (string, error) { return "", source.Hidden }
func (p access) Check(ctx context.Context, b source.Binding, c gitlab.Check) (gitlab.Decision, error) {
	if c.Action != "read" {
		return gitlab.Decision{}, source.Hidden
	}
	live, e := p.live(ctx, b.Reference)
	if e == nil && !reflect.DeepEqual(live, b) {
		e = source.Hidden
	}
	return gitlab.Decision{}, e
}

// Analysis never borrows another delegate, including during recovery.
func (r *Reader) Analysis() *Reader {
	out := &Reader{r.airedale, make(map[source.Reference]target)}
	for k, t := range r.routes {
		if t.service {
			out.routes[k] = t
		}
	}
	return out
}

func (r *Reader) Supports(binding string, b source.Binding) bool {
	if b.Kind == "airedale" {
		return r.airedale != nil
	}
	b.ExternalID = ""
	t, ok := r.routes[b.Reference]
	return ok && t.service && t.binding == binding && t.epoch == b.Epoch
}
