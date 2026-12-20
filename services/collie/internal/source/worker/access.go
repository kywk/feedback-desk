package worker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"reflect"
	"strings"

	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/jackc/pgx/v5"
)

type policy struct {
	Config
	scope source.Scope
	actor string
	write *attempt
}

func (p policy) ref(ext string) source.Reference {
	return source.Reference{Kind: p.Provider, Connection: p.Connection, Endpoint: p.Endpoint, Project: p.Project, Actor: p.actor, ExternalID: ext}
}

// Pin the management record and credential references as well as the live
// delegated identity. A binding edit requires a new operator-approved epoch.
func (p policy) check(ctx context.Context, tx pgx.Tx, r source.Reference, action string) (source.Binding, error) {
	b, e := p.scope.Access(ctx, tx, p.Binding, r.ExternalID, action)
	if e != nil {
		return b, e
	}
	if r != p.ref(r.ExternalID) || b.Reference != r || b.Epoch != p.Epoch || b.Instance != p.Instance || !b.Staff {
		return b, source.Hidden
	}
	var ok bool
	e = tx.QueryRow(ctx, `select exists(select from source_bindings b join connection_grants g on g.id=b.grant_id join connections c on c.id=g.connection_id
 where b.id=$1 and g.id=$2 and c.secret_id=$3 and b.sync_mode=$4 and b.filters#>>'{native,deployment}'=$5
 and coalesce(b.filters#>>'{native,ingress}','')=$6 and coalesce(b.webhook_secret_id::text,'')=$7
 and coalesce(b.filters#>>'{native,verifySecretRef}','')=$7
 and ($8::text<>'comment' or (b.filters#>>'{permissions,level}' in ('comment','update','transition')
 and b.filters#>>'{capabilities,level}' in ('comment','update','transition'))))`, p.Binding, p.Grant, p.SecretRef, p.Mode, p.Deployment, p.Ingress, p.VerifySecretRef, action).Scan(&ok)
	if e != nil {
		return b, e
	}
	if !ok {
		return b, source.Hidden
	}
	return b, nil
}
func (p policy) live(ctx context.Context, r source.Reference, action string) (b source.Binding, e error) {
	e = p.scope.Within(ctx, func(tx pgx.Tx) error { var err error; b, err = p.check(ctx, tx, r, action); return err })
	return
}
func (p policy) Secret(ctx context.Context, r native.Route) (string, error) {
	if r != p.Route || p.Ingress != "direct" {
		return "", source.Hidden
	}
	if _, e := p.live(ctx, p.ref(""), "webhook"); e != nil {
		return "", e
	}
	return secret(p.VerifyFile)
}
func (p policy) session(ctx context.Context, r source.Reference, action string) (source.Binding, string, error) {
	b, e := p.live(ctx, r, action)
	if e != nil {
		return b, "", e
	}
	token, e := secret(p.Delegates[p.actor].CredentialFile)
	return b, token, e
}
func (p policy) jiraAccess(ctx context.Context, id string, r source.Reference, action string) (jira.Grant, error) {
	if id != p.Binding {
		return jira.Grant{}, source.Hidden
	}
	b, t, e := p.session(ctx, r, action)
	if p.write != nil && action == "update" {
		return jira.Grant{Binding: b, Authorization: t, ServiceActor: p.ServiceActor, Permissions: jira.Permissions(p.write.rights()), DoneStatuses: p.DoneStatuses}, e
	}
	level := "read"
	if action == "comment" {
		level = "comment"
	} else if action == "read" {
		if _, err := p.live(ctx, r, "comment"); err == nil {
			level = "comment"
		}
	}
	return jira.Grant{Binding: b, Authorization: t, ServiceActor: p.ServiceActor, Permissions: jira.Permissions{Level: level}, DoneStatuses: p.DoneStatuses}, e
}
func (p policy) Resolve(ctx context.Context, route native.Route, r source.Reference) (gitlab.Session, error) {
	if route != p.Route {
		return gitlab.Session{}, source.Hidden
	}
	b, t, e := p.session(ctx, r, "read")
	level := "read"
	if p.write != nil {
		return gitlab.Session{Binding: b, Token: t, ServiceID: p.ServiceActor, Rights: p.write.rights()}, e
	}
	if e == nil {
		if _, err := p.live(ctx, r, "comment"); err == nil {
			level = "comment"
		}
	}
	return gitlab.Session{Binding: b, Token: t, ServiceID: p.ServiceActor, Rights: gitlab.Capabilities{Level: level}}, e
}

// A verified external editor must still be an active workspace staff member.
func (p policy) trigger(ctx context.Context, b source.Binding, c source.Change, editor string) (bool, error) {
	if editor == "" || editor == p.ServiceActor || c.TicketID != b.ExternalID {
		return false, nil
	}
	var allowed bool
	e := p.scope.Within(ctx, func(tx pgx.Tx) error {
		current, e := p.check(ctx, tx, b.Reference, "read")
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, b) {
			return source.Hidden
		}
		return tx.QueryRow(ctx, `select exists(select from external_accounts a join workspace_members w on w.id=a.member_id
 join organization_members m on m.id=w.member_id join users u on u.id=m.user_id join member_roles r on r.member_id=w.id
 where a.instance_key=$1 and a.external_user_id=$2 and a.verified_at is not null and w.state='active' and m.state='active'
 and u.disabled_at is null and (r.role='developer' or r.role='admin' and u.kind='human'))
 and not exists(select from tickets t join operation_receipts op on op.result->>'ticketId'=t.id::text
 where t.instance_key=$1 and t.binding_id=$4 and t.external_id=$5
 and op.action='postMessage' and op.state='recorded' and op.external_ref=$3 and $3::text<>'')`, b.Instance, editor, c.CommentID, p.Binding, c.TicketID).Scan(&allowed)
	})
	return allowed, e
}

func (p policy) Check(ctx context.Context, b source.Binding, c gitlab.Check) (gitlab.Decision, error) {
	var d gitlab.Decision
	switch c.Action {
	case "read":
		current, e := p.live(ctx, b.Reference, "read")
		if e != nil {
			return d, e
		}
		if !reflect.DeepEqual(current, b) {
			return d, source.Hidden
		}
	case "event":
		d.Editor = c.Author
		if !strings.HasSuffix(c.Change.Kind, ".created") {
			var ev Evidence
			key := strings.Join([]string{p.Binding, c.Change.TicketID, c.Change.CommentID, c.Change.Kind, c.Change.SourceRevision}, "/")
			if decode(p.EvidenceFile, &ev) != nil || ev.Editors[key] == "" {
				return d, source.Hidden
			}
			d.Editor = ev.Editors[key]
		}
		var e error
		d.Trigger, e = p.trigger(ctx, b, c.Change, d.Editor)
		return d, e
	case "update", "transition":
		if p.write == nil || c != p.write.check() {
			return d, source.Hidden
		}
		d.Rights = p.write.rights()
		return d, p.reserve(ctx, b)
	case "comment":
		if e := p.release(ctx, b, c.Operation, c.Version, c.Body); e != nil {
			return d, e
		}
		d.Rights.Level = "comment"
	default:
		return d, source.Hidden
	}
	return d, nil
}

func (p policy) jiraRelease(ctx context.Context, b source.Binding, m jira.Mutation) error {
	if m.Reference != b.Reference || !m.Staff {
		return source.Hidden
	}
	if p.write != nil {
		a := p.write
		if m.Operation != a.Operation || m.Version != a.SourceRevision || m.Field != a.Field || m.Transition != a.Transition || string(m.Value) != string(a.Value) || m.Body != "" {
			return source.Hidden
		}
		return p.reserve(ctx, b)
	}
	if m.Field != "" || m.Transition != "" {
		return source.Hidden
	}
	return p.release(ctx, b, m.Operation, m.Version, m.Body)
}

func (p policy) release(ctx context.Context, b source.Binding, op, version, body string) error {
	var ev Evidence
	if !validID(op) || decode(p.EvidenceFile, &ev) != nil {
		return source.Hidden
	}
	return p.scope.Within(ctx, func(tx pgx.Tx) error {
		current, e := p.check(ctx, tx, b.Reference, "comment")
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, b) {
			return source.Hidden
		}
		var text string
		e = tx.QueryRow(ctx, `select c.body from outbox_events o join operation_receipts r on r.id::text=o.event_key
 join tickets t on t.id::text=o.payload->>'ticketId'
 join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join ticket_comments c on c.ticket_id=t.id and c.id::text=o.payload->>'commentId'
 where o.topic='ticket.comment' and o.event_key=$1 and o.payload->>'operationId'=$1 and c.comment_ref=$1
 and o.delivered_at is null and o.lease_until>clock_timestamp() and r.state='reconciling' and r.action='postMessage'
 and r.result->>'ticketId'=t.id::text and r.actor_ref=$2 and c.author_ref=$2 and o.payload->>'actorRef'=$2
 and t.binding_id::text=$3 and o.payload->>'connectionId'=$3 and t.external_id=$4 and t.instance_key=$5
 and o.payload->>'writerEpoch'=$6 and v.source_revision=$7 and o.payload->>'sourceRevision'=$7
 and 'i'||t.current_revision=o.payload->>'inputRevision' and t.control='active' and t.closed_at is null
 and t.status not in ('closed','cancelled') and t.deleted_at is null and c.visibility='public' and c.deleted_at is null and c.revision='v1'
 and not exists(select from ticket_attachments a where a.comment_id=c.id) for share of o,r,t,c`, op, p.scope.User, p.Binding, b.ExternalID, b.Instance, fmt.Sprint(b.Epoch), version).Scan(&text)
		if e != nil {
			return e
		}
		if !approved(p.Provider, op, text, body, ev.Approved[op]) {
			return source.Hidden
		}
		return nil
	})
}
func approved(provider, op, text, body, digest string) bool {
	if strings.TrimSpace(text) == "" || fmt.Sprintf("%x", sha256.Sum256([]byte(text))) != digest {
		return false
	}
	return provider == "jira" && body == text || provider == "gitlab" && body == "[AI] "+text+"\n\n<!-- collie:"+op+" -->"
}
