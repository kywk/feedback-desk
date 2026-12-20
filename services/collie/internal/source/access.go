package source

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Scope struct {
	Pool                 *pgxpool.Pool
	Org, Workspace, User string
}

type readerTxKey struct{}
type readerTx struct {
	scope Scope
	tx    pgx.Tx
}

// ReadInTx lets synchronous native access checks share the caller's workspace
// lock. A second connection would wait for the caller to finish the read.
func (s Scope) ReadInTx(ctx context.Context, tx pgx.Tx, reader Reader, ref Reference) (Snapshot, error) {
	return reader.Read(s.ReaderContext(ctx, tx), ref)
}

// ReaderContext also scopes synchronous attachment reads to the caller's transaction.
func (s Scope) ReaderContext(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, readerTxKey{}, readerTx{s, tx})
}

func (s Scope) Within(ctx context.Context, f func(pgx.Tx) error) error {
	if parent, ok := ctx.Value(readerTxKey{}).(readerTx); ok {
		// Never lend the caller's RLS settings to a different delegate.
		if parent.scope != s {
			return Hidden
		}
		// A savepoint isolates failed probes and retains successful row locks.
		return pgx.BeginFunc(ctx, parent.tx, f)
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)`, s.Org, s.Workspace, s.User)
		if err != nil {
			return err
		}
		return f(tx)
	})
}

type Binding struct {
	Reference
	Instance, Trigger, Value string
	Enabled                  time.Time
	Epoch                    int64
	Filters                  map[string]any
	Staff                    bool
}

// Access holds the same workspace lock used by management mutations.
// Never carry a transaction across a network call.
func (s Scope) Access(ctx context.Context, tx pgx.Tx, id, external, action string) (Binding, error) {
	var b Binding
	b.ExternalID = external
	var member string
	err := tx.QueryRow(ctx, `select wm.id::text,exists(select from member_roles where member_id=wm.id and (role='developer' or role='admin' and u.kind='human'))
 from workspace_members wm join organization_members m on m.id=wm.member_id
 join organizations o on o.id=m.organization_id join users u on u.id=m.user_id join workspaces w on w.id=wm.workspace_id
 where w.id=$1 and u.id=$2 and u.disabled_at is null and w.state='active' and o.state='active' and m.state='active' and wm.state='active'
 for share`, s.Workspace, s.User).Scan(&member, &b.Staff)
	if err != nil {
		return b, deny(err)
	}
	if !b.Staff {
		if action != "comment" {
			return b, Hidden
		}
		var ok bool
		if err = tx.QueryRow(ctx, "select exists(select from member_roles where member_id=$1 and role='reporter')", member).Scan(&ok); err != nil {
			return b, err
		}
		if !ok {
			return b, Hidden
		}
	}
	var grant *string
	err = tx.QueryRow(ctx, `select kind,grant_id::text,enabled_at,writer_epoch,trigger_mode,coalesce(filters#>>'{trigger,value}',''),coalesce(filters->'filters','{}')
 from source_bindings where id=$1 and enabled_at is not null and not filters?'_deleted' and $2=any(allowed_actions) and 'read'=any(allowed_actions) for share`, id, action).Scan(&b.Kind, &grant, &b.Enabled, &b.Epoch, &b.Trigger, &b.Value, &b.Filters)
	if err != nil {
		return b, deny(err)
	}
	if b.Kind == "builtin" {
		b.Instance = "builtin"
		return b, nil
	}
	err = tx.QueryRow(ctx, `select c.id::text,c.endpoint,c.instance_key,g.resource_ref,a.external_user_id
 from connection_grants g join connections c on c.id=g.connection_id join external_accounts a on a.instance_key=c.instance_key
 where g.id=$1 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id) and c.kind=$2 and c.enabled and g.revoked_at is null and (select allowed_actions from source_bindings where id=$3)<@g.actions
 and a.member_id=$4 and a.verified_at is not null for share`, grant, b.Kind, id, member).Scan(&b.Connection, &b.Endpoint, &b.Instance, &b.Project, &b.Actor)
	return b, deny(err)
}
func deny(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return Hidden
	}
	return err
}

type Comment struct {
	Reference
	Operation, Version, ETag, Body string
	Staff                          bool
}
type Writer interface {
	Kind() string
	Reader
	Post(context.Context, Comment) (string, error)
	Lookup(context.Context, Comment) (string, error)
}

var Unknown = errors.New("source result unconfirmed")

type Change struct {
	EventID, TicketID, SourceRevision, Kind, CommentID string
	OccurredAt                                         time.Time
}
type Page struct {
	Changes    []Change
	NextCursor string
}
type Stream interface {
	Reader
	Changes(context.Context, Reference, string) (Page, error)
}

// Writable fails closed for unknown source status values.
func (s Snapshot) Writable() bool {
	if s.Control != "active" || s.Version == "" || s.SourceState == "closed" || s.SourceState == "cancelled" {
		return false
	}
	switch s.Status {
	case "new", "open", "waiting", "in_progress", "resolved":
		return true
	}
	return false
}
