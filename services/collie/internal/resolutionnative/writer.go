// Package resolutionnative supplies per-engineer writers only to the invitation worker.
package resolutionnative

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"

	"collie/internal/cases"
	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/source/native"
	"collie/internal/source/worker"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Attach retains the separately authenticated Airedale lookup and writer.
func Attach(h *invitation.Handler, pool *pgxpool.Pool, service platform.Scope, path string) error {
	client := &http.Client{Transport: &http.Transport{IdleConnTimeout: time.Minute, TLSHandshakeTimeout: 10 * time.Second}}
	return attach(h, pool, service, path, client, verify)
}

type verifier func(context.Context, source.Scope, worker.Config, source.Binding, *source.Comment) error

func attach(h *invitation.Handler, pool *pgxpool.Pool, service platform.Scope, path string, client *http.Client, check verifier) error {
	scope := source.Scope{Pool: pool, Org: service.OrganizationID.String(), Workspace: service.WorkspaceID.String(), User: service.UserID.String()}
	// Validate the private R5 configuration without starting its delivery loop.
	f, err := os.Open(path)
	if err != nil {
		return source.Hidden
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil || !before.Mode().IsRegular() || before.Mode().Perm()&0077 != 0 {
		return source.Hidden
	}
	if _, err = worker.New(scope, path); err != nil {
		return source.Hidden
	}
	var configs []worker.Config
	if json.NewDecoder(f).Decode(&configs) != nil {
		return source.Hidden
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) || before.ModTime() != after.ModTime() || before.Size() != after.Size() {
		return source.Hidden
	}

	previous := h.Writer
	h.Writer = func(ctx context.Context, s platform.Scope, b source.Binding) (source.Writer, error) {
		if b.Kind == "airedale" && previous != nil {
			return previous(ctx, s, b)
		}
		c, err := selectRoute(configs, service, s, b)
		if err != nil {
			return nil, err
		}
		actor := scope
		actor.User = s.UserID.String()
		p := policy{Config: c, b: b, check: func(ctx context.Context, m *source.Comment) error { return check(ctx, actor, c, b, m) }}
		if err = p.check(ctx, nil); err != nil {
			return nil, err
		}
		return p.writer(client)
	}
	return nil
}

func selectRoute(configs []worker.Config, service, s platform.Scope, b source.Binding) (worker.Config, error) {
	if s.OrganizationID != service.OrganizationID || s.WorkspaceID != service.WorkspaceID || s.UserID == service.UserID ||
		!b.Staff || b.ExternalID == "" || (b.Kind != "gitlab" && b.Kind != "jira") {
		return worker.Config{}, source.Hidden
	}
	for _, c := range configs {
		d, ok := c.Delegates[b.Actor]
		if !ok || d.User != s.UserID.String() || b.Actor == c.ServiceActor {
			continue
		}
		if c.Provider == b.Kind && c.Connection == b.Connection && c.Endpoint == b.Endpoint &&
			c.Project == b.Project && c.Instance == b.Instance && c.Epoch == b.Epoch {
			return c, nil
		}
	}
	return worker.Config{}, source.Hidden
}

type policy struct {
	worker.Config
	b     source.Binding
	check func(context.Context, *source.Comment) error
}

// Check the remote comment ceiling before Claim and again on recovery.
// Post itself performs the provider's write-time probe.
type writer struct {
	source.Writer
	probe func(context.Context, source.Reference) error
}

func (w writer) Read(ctx context.Context, r source.Reference) (source.Snapshot, error) {
	if err := w.probe(ctx, r); err != nil {
		return source.Snapshot{}, err
	}
	return w.Writer.Read(ctx, r)
}

func (w writer) Lookup(ctx context.Context, m source.Comment) (string, error) {
	if err := w.probe(ctx, m.Reference); err != nil {
		return "", err
	}
	return w.Writer.Lookup(ctx, m)
}

func (p policy) writer(client *http.Client) (source.Writer, error) {
	switch p.Provider {
	case "jira":
		a, err := jira.New(client, p.Route, jira.Policy{Access: p.access, Release: func(ctx context.Context, b source.Binding, m jira.Mutation) error {
			if !reflect.DeepEqual(b, p.b) || m.Reference != b.Reference || m.Field != "" || m.Transition != "" || m.Value != nil {
				return source.Hidden
			}
			return p.check(ctx, &m.Comment)
		}})
		if err != nil {
			return nil, err
		}
		return writer{a, func(ctx context.Context, r source.Reference) error {
			h, e := a.Probe(ctx, r)
			if e != nil || h.Effective.Level != "comment" {
				return source.Hidden
			}
			return nil
		}}, nil
	case "gitlab":
		a, err := gitlab.New(client, p.Route, p)
		if err != nil {
			return nil, err
		}
		return writer{a, func(ctx context.Context, r source.Reference) error {
			h, e := a.Probe(ctx, r)
			if e != nil || h.Level != "comment" {
				return source.Hidden
			}
			return nil
		}}, nil
	}
	return nil, source.Hidden
}

func (p policy) token(ctx context.Context, r source.Reference) (string, error) {
	if r != p.b.Reference || p.check(ctx, nil) != nil {
		return "", source.Hidden
	}
	f, e := os.Open(p.Delegates[r.Actor].CredentialFile)
	if e != nil {
		return "", source.Hidden
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", source.Hidden
	}
	raw, e := io.ReadAll(io.LimitReader(f, 16385))
	token := strings.TrimSuffix(string(raw), "\n")
	if e != nil || len(raw) > 16384 || strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n\x00") {
		return "", source.Hidden
	}
	return token, nil
}

func (p policy) access(ctx context.Context, id string, r source.Reference, action string) (jira.Grant, error) {
	if id != p.Binding || action != "read" && action != "comment" {
		return jira.Grant{}, source.Hidden
	}
	t, e := p.token(ctx, r)
	return jira.Grant{Binding: p.b, Authorization: t, ServiceActor: p.ServiceActor, Permissions: jira.Permissions{Level: "comment"}, DoneStatuses: p.DoneStatuses}, e
}

func (p policy) Resolve(ctx context.Context, r native.Route, ref source.Reference) (gitlab.Session, error) {
	if r != p.Route {
		return gitlab.Session{}, source.Hidden
	}
	t, e := p.token(ctx, ref)
	return gitlab.Session{Binding: p.b, Token: t, ServiceID: p.ServiceActor, Rights: gitlab.Capabilities{Level: "comment"}}, e
}

func (p policy) Secret(context.Context, native.Route) (string, error) { return "", source.Hidden }
func (p policy) Check(ctx context.Context, b source.Binding, c gitlab.Check) (gitlab.Decision, error) {
	var d gitlab.Decision
	if !reflect.DeepEqual(b, p.b) {
		return d, source.Hidden
	}
	if c.Action == "read" {
		return d, p.check(ctx, nil)
	}
	if c.Action != "comment" || c.Field != "" {
		return d, source.Hidden
	}
	prefix, suffix := "[AI] ", "\n\n<!-- collie:"+c.Operation+" -->"
	body, ok := strings.CutPrefix(c.Body, prefix)
	if !ok || !strings.HasSuffix(body, suffix) {
		return d, source.Hidden
	}
	m := source.Comment{Reference: b.Reference, Operation: c.Operation, Version: c.Version, Staff: true, Body: strings.TrimSuffix(body, suffix)}
	if err := p.check(ctx, &m); err != nil {
		return d, err
	}
	d.Rights.Level = "comment"
	return d, nil
}

// Recheck R5's comment ceiling on every session, including lookup. At the
// adapter's last write boundary require the exact disclosure claimed by Handler.
func verify(ctx context.Context, s source.Scope, c worker.Config, b source.Binding, m *source.Comment) error {
	return s.Within(ctx, func(tx pgx.Tx) error {
		live, e := s.Access(ctx, tx, c.Binding, b.ExternalID, "comment")
		if e != nil || !reflect.DeepEqual(live, b) {
			return source.Hidden
		}
		var ok bool
		e = tx.QueryRow(ctx, `select true from source_bindings b join connection_grants g on g.id=b.grant_id join connections c on c.id=g.connection_id
 where b.id=$1 and g.id=$2 and c.secret_id=$3 and b.sync_mode=$4 and b.filters#>>'{native,deployment}'=$5
 and coalesce(b.filters#>>'{native,ingress}','')=$6 and coalesce(b.webhook_secret_id::text,'')=$7
 and coalesce(b.filters#>>'{native,verifySecretRef}','')=$7
 and b.filters#>>'{permissions,level}' in ('comment','update','transition')
 and b.filters#>>'{capabilities,level}' in ('comment','update','transition') for share`, c.Binding, c.Grant, c.SecretRef, c.Mode, c.Deployment, c.Ingress, c.VerifySecretRef).Scan(&ok)
		if e != nil || !ok {
			return source.Hidden
		}
		if m == nil {
			return nil
		}
		var public cases.Public
		e = tx.QueryRow(ctx, `select r.result->'Invitation' from operation_receipts r join outbox_events o on o.event_key=r.id::text and o.topic=r.action
 join tickets t on t.id::text=r.target_ref join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where r.id=$1 and r.actor_ref=$2 and r.action='case.invite' and r.state='reconciling' and r.external_ref is null
 and o.delivered_at is null and r.result->>'InvitationRoute'<>''
 and t.binding_id=$3 and t.external_id=$4 and t.instance_key=$5 and v.source_revision=$6
 and r.result->'Clearance'->>'VersionID'=v.id::text and t.phase='verification' and t.control='active'
 and t.closed_at is null and t.deleted_at is null for share of r,o,t`, m.Operation, s.User, c.Binding, b.ExternalID, b.Instance, m.Version).Scan(&public)
		if e != nil {
			return source.Hidden
		}
		var text strings.Builder
		fmt.Fprintf(&text, "%s\n版本：%s\n驗收步驟", public.Summary, public.Version)
		for i, step := range public.Steps {
			fmt.Fprintf(&text, "\n%d. %s", i+1, step)
		}
		if !m.Staff || m.Body != text.String() {
			return source.Hidden
		}
		return nil
	})
}
