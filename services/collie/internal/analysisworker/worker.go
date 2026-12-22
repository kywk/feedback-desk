package analysisworker

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/analysis"
	"collie/internal/cases"
	"collie/internal/integration/mcp"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/queue"
	"collie/internal/repository"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Worker struct {
	// Set before Run. Recheck history and evidence access for this service identity.
	AuthorizeComparison func(context.Context, pgx.Tx, platform.Scope, cases.Comparison) bool
	engine              analysis.Engine
	cfg                 config
	owner               string
}

func New(ctx context.Context, q queue.Store, writer source.Writer, path string) (*Worker, error) {
	if q.Pool == nil || (writer != nil && (q.Reader == nil || writer.Kind() != "airedale")) || q.TTL < time.Second || q.Limit < 1 || q.MaxAttempts < 1 || !validID(q.Org) || !validID(q.Workspace) || !validID(q.User) {
		return nil, agent.ErrInvalid
	}
	c, err := load(path)
	if err != nil {
		return nil, err
	}
	w := &Worker{cfg: c, owner: uuid.Must(uuid.NewV7()).String(), engine: analysis.Engine{Queue: q, Currency: c.Currency, Instance: c.instance(), Writer: writer}}
	w.engine.Conversation = review{worker: w}
	w.engine.SelectRepositories = repository.Select
	w.engine.Decision = policy.Service{Select: repository.Select, Inspect: w.inspect, Visible: w.visible}
	if c.RD != nil {
		w.engine.RDInstance = c.RD.instance()
		w.engine.Evidence = w.evidence
	}
	s := &w.engine.Scope
	if s.OrganizationID.Scan(q.Org) != nil || s.WorkspaceID.Scan(q.Workspace) != nil || s.UserID.Scan(q.User) != nil {
		return nil, agent.ErrInvalid
	}
	err = q.Within(ctx, func(tx pgx.Tx) error {
		var ok bool
		return tx.QueryRow(ctx, `select true from users u join organization_members o on o.user_id=u.id
 join workspace_members m on m.member_id=o.id join member_roles r on r.member_id=m.id
 where u.id=$1 and u.kind='service' and u.disabled_at is null and o.organization_id=$2 and m.workspace_id=$3
 and o.state='active' and m.state='active' and r.role='developer'`, q.User, q.Org, q.Workspace).Scan(&ok)
	})
	if err != nil {
		return nil, err
	}
	auth, err := authority.New(w.check, w.authenticate)
	if err != nil {
		return nil, err
	}
	w.engine.Agents = agent.Store{DB: q.Pool, Auth: auth}
	w.engine.Executor = &executor{Worker: w}
	return w, nil
}

func (w *Worker) handler() http.Handler { return w.pullHandler(w.cfg.Protocol) }
func (w *Worker) pullHandler(protocol string) http.Handler {
	mux := http.NewServeMux()
	store := w.engine.Agents
	store.Auth, _ = mcp.NewAuthority(w.check, w.authenticate)
	external := mcp.Server{Store: store, Scope: w.engine.Scope}
	switch protocol {
	case "bridge":
		mux.Handle("/bridge", external)
		mux.Handle("/bridge/report", external)
	case "mcp":
		mux.Handle("/mcp", external)
	}
	return mux
}

func (w *Worker) Run(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	listeners := map[string]string{}
	for _, base := range []*config{&w.cfg, w.cfg.RD} {
		if base != nil {
			for _, c := range base.options() {
				if c.Listen != "" {
					listeners[c.Listen] = c.Protocol
				}
			}
		}
	}
	for addr, protocol := range listeners {
		l, err := net.Listen("tcp4", addr)
		if err != nil {
			return err
		}
		server := &http.Server{Handler: w.pullHandler(protocol), ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute, BaseContext: func(net.Listener) context.Context { return ctx }}
		defer server.Close()
		go func() {
			if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
				cancel()
			}
		}()
	}
	for ctx.Err() == nil {
		if err := w.engine.Reconcile(ctx); err != nil {
			log.Print("analysis reconciliation pending")
		}
		j, err := w.claim(ctx)
		if err == nil {
			e := w.engine
			e.Executor = &executor{Worker: w, job: j}
			err = e.Process(ctx, j)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			log.Print("analysis pending or blocked")
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
	if parent.Err() == nil {
		return errors.New("external listener stopped")
	}
	return parent.Err()
}
