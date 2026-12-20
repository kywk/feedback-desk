package worker

import (
	"context"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"collie/internal/intake"
	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/source/native"
	"collie/internal/source/receiver"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type binding struct {
	policy
	poller intake.NativePoller
	probe  func(context.Context, source.Reference) (string, error)
}

func connect(p policy, client *http.Client) (*binding, error) {
	b := &binding{policy: p}
	switch p.Provider {
	case "jira":
		a, e := jira.New(client, p.Route, jira.Policy{Access: p.jiraAccess, Secret: func(ctx context.Context, r native.Route) ([]byte, error) {
			v, e := p.Secret(ctx, r)
			return []byte(v), e
		}, Trigger: p.trigger, Release: p.jiraRelease})
		if e != nil {
			return nil, e
		}
		b.poller = intake.WithPoll(a)
		b.probe = func(ctx context.Context, r source.Reference) (string, error) {
			h, e := a.Probe(ctx, r)
			return h.Effective.Level, e
		}
	case "gitlab":
		a, e := gitlab.New(client, p.Route, p)
		if e != nil {
			return nil, e
		}
		b.poller = intake.WithPoll(a)
		b.probe = func(ctx context.Context, r source.Reference) (string, error) {
			h, e := a.Probe(ctx, r)
			return h.Level, e
		}
	default:
		return nil, source.Hidden
	}
	return b, nil
}
func (b *binding) intake() intake.Sync {
	return intake.Sync{Scope: b.scope, Binding: b.Binding, Reader: b.poller}
}

// Store.Deliver claims by provider, so dispatch by the full reference, never
// by the order of bindings. Each grant is unique per connection/project.
type writer struct {
	kind   string
	routes map[source.Reference]*binding
}

func (w writer) Kind() string { return w.kind }
func (w writer) route(r source.Reference) (*binding, error) {
	r.ExternalID = ""
	b := w.routes[r]
	if b == nil {
		return nil, source.Unknown
	}
	return b, nil
}
func (w writer) Read(ctx context.Context, r source.Reference) (source.Snapshot, error) {
	b, e := w.route(r)
	if e != nil {
		return source.Snapshot{}, e
	}
	return b.poller.Read(ctx, r)
}
func (w writer) Post(ctx context.Context, m source.Comment) (string, error) {
	b, e := w.route(m.Reference)
	if e != nil {
		return "", e
	}
	return b.poller.Post(ctx, m)
}
func (w writer) Lookup(ctx context.Context, m source.Comment) (string, error) {
	b, e := w.route(m.Reference)
	if e != nil {
		return "", e
	}
	if _, e = b.live(ctx, m.Reference, "comment"); e != nil {
		return "", e
	}
	return b.poller.Lookup(ctx, m)
}

type Worker struct {
	scope     source.Scope
	bindings  []*binding
	writers   map[string]writer
	direct    map[string]http.Handler
	transport http.RoundTripper
}

func New(s source.Scope, file string) (*Worker, error) {
	var configs []Config
	if !validID(s.Org) || !validID(s.Workspace) || s.Pool == nil || decode(file, &configs) != nil || len(configs) == 0 {
		return nil, source.Hidden
	}
	return build(s, configs, &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: time.Minute, TLSHandshakeTimeout: 10 * time.Second})
}
func build(s source.Scope, configs []Config, tr http.RoundTripper) (*Worker, error) {
	w := &Worker{scope: s, writers: map[string]writer{}, direct: map[string]http.Handler{}, transport: tr}
	ids := map[string]bool{}
	for _, c := range configs {
		ids[c.SecretRef] = true
	}
	for _, c := range configs {
		if !c.valid(s.User) || ids[c.Binding] || ids[c.Grant] || ids[c.VerifySecretRef] {
			return nil, source.Hidden
		}
		ids[c.Binding] = true
		ids[c.Grant] = true
		if c.VerifySecretRef != "" {
			ids[c.VerifySecretRef] = true
		}
		out, ok := w.writers[c.Provider]
		if !ok {
			out = writer{c.Provider, map[source.Reference]*binding{}}
			w.writers[c.Provider] = out
		}
		for actor, d := range c.Delegates {
			p := policy{Config: c, scope: s, actor: actor}
			p.scope.User = d.User
			b, e := connect(p, &http.Client{Transport: tr})
			if e != nil || out.routes[p.ref("")] != nil {
				return nil, source.Hidden
			}
			out.routes[p.ref("")] = b
			if actor != c.ServiceActor {
				continue
			}
			w.bindings = append(w.bindings, b)
			if c.Ingress == "direct" {
				w.direct["/webhooks/"+c.Provider+"/"+c.Binding] = receiver.Direct(b.intake(), b.poller, c.Route)
			}
		}
	}
	return w, nil
}
func (w *Worker) Direct() bool { return len(w.direct) > 0 }
func (w *Worker) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	h := w.direct[r.URL.Path]
	if h == nil || r.URL.RawPath != "" || r.URL.RawQuery != "" {
		http.NotFound(rw, r)
		return
	}
	h.ServeHTTP(rw, r)
}

type relay struct {
	b    *binding
	base http.RoundTripper
}

func (t relay) RoundTrip(r *http.Request) (*http.Response, error) {
	b := t.b
	if _, e := b.live(r.Context(), b.ref(""), "webhook"); e != nil {
		return nil, e
	}
	token, e := secret(b.PullFile)
	if e != nil {
		return nil, e
	}
	return (receiver.ServiceTransport{Origin: b.ReceiverOrigin, Binding: b.Binding, Token: token, Base: t.base}).RoundTrip(r)
}
func (b *binding) health(ctx context.Context) error {
	ref := b.ref(b.ProbeIssue)
	level, err := b.probe(ctx, ref)
	state := "healthy"
	if err != nil {
		state = "unhealthy"
		level = ""
	}
	e := b.scope.Within(ctx, func(tx pgx.Tx) error {
		if _, e := b.check(ctx, tx, ref, "read"); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `insert into source_cursors(id,organization_id,workspace_id,binding_id,stream,cursor,error_code)
 values($1,$2,$3,$4,'native:probe',nullif($5,''),nullif($6,'healthy'))
 on conflict(organization_id,workspace_id,binding_id,stream) do update set cursor=excluded.cursor,error_code=excluded.error_code`, uuid.Must(uuid.NewV7()), b.scope.Org, b.scope.Workspace, b.Binding, level, state)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, "update connections set health=$2,checked_at=clock_timestamp() where id=$1", b.Connection, state)
		return e
	})
	return errors.Join(err, e)
}
func (w *Worker) Run(ctx context.Context) {
	var group sync.WaitGroup
	start := func(name string, interval, timeout time.Duration, fn func(context.Context) error) {
		group.Go(func() {
			for ctx.Err() == nil {
				run, cancel := context.WithTimeout(ctx, timeout)
				e := fn(run)
				cancel()
				if e != nil && ctx.Err() == nil {
					log.Print(name + " pending or blocked")
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(interval):
				}
			}
		})
	}
	for _, b := range w.bindings {
		start("probe", time.Minute, time.Minute, b.health)
		if b.Mode != "webhook" {
			start("sync", 5*time.Second, 10*time.Minute, b.intake().Due)
		}
		if b.Ingress == "receiver" {
			client := &http.Client{Transport: relay{b, w.transport}}
			start("receiver", 5*time.Second, 2*time.Minute, func(ctx context.Context) error {
				return receiver.Pull(ctx, b.intake(), b.poller, client, b.ReceiverOrigin)
			})
		}
	}
	q := queue.Store{Scope: w.scope, TTL: 2 * time.Minute, MaxAttempts: 5}
	for _, out := range w.writers {
		start("outbox", time.Second, 90*time.Second, func(ctx context.Context) error {
			e := q.Deliver(ctx, out)
			if errors.Is(e, pgx.ErrNoRows) {
				return nil
			}
			return e
		})
	}
	group.Wait()
}
