package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type attempt struct {
	Operation, Workspace, User          string
	Binding, Actor, Ticket              string
	ExternalID, InputID, SourceRevision string
	Epoch, TicketVersion                int64
	Field, Transition                   string
	Value                               json.RawMessage `json:",omitempty"`
	digest, text                        string
	reserved                            bool
}

func readAttempt(file string) (*attempt, error) {
	f, e := private(file)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 65537))
	if e != nil || len(raw) > 65536 || !jira.UnambiguousJSON(raw) {
		return nil, source.Hidden
	}
	var a attempt
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || d.Decode(new(any)) != io.EOF ||
		!validID(a.Operation) || uuid.MustParse(a.Operation).Version() != 7 ||
		!validID(a.Ticket) || !validID(a.InputID) || !number.MatchString(a.ExternalID) ||
		a.SourceRevision == "" || (a.Field == "") == (a.Transition == "") ||
		(a.Field == "") != (a.Value == nil) {
		return nil, source.Hidden
	}
	a.digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return &a, nil
}

func (a *attempt) rights() gitlab.Capabilities {
	if a.Field != "" {
		return gitlab.Capabilities{Level: "update", Fields: []string{a.Field}}
	}
	return gitlab.Capabilities{Level: "transition", Transitions: []string{a.Transition}}
}

func (a *attempt) check() gitlab.Check {
	c := gitlab.Check{Action: a.rights().Level, Version: a.SourceRevision, Operation: a.Operation, Field: a.Field, Body: a.text}
	if a.Transition != "" {
		c.Field = "state_event"
		c.Body = a.Transition
	}
	return c
}

// Lock the ticket before inspecting other dispatches. Re-run after the
// provider's live checks, committing the receipt before any mutating HTTP.
func (p policy) gate(ctx context.Context, live *source.Binding) (string, error) {
	a := p.write
	var state string
	err := p.scope.Within(ctx, func(tx pgx.Tx) error {
		b, e := p.check(ctx, tx, p.ref(a.ExternalID), "update")
		if e != nil {
			return e
		}
		if live != nil && !reflect.DeepEqual(*live, b) {
			return source.Hidden
		}
		var ev Evidence
		if decode(p.EvidenceFile, &ev) != nil || ev.Writes[a.Operation] != a.digest {
			return source.Hidden
		}
		var ok bool
		e = tx.QueryRow(ctx, `select bool_and(
 case when $2::text<>'' then rights->>'level' in ('update','transition') and rights->'fields' @> jsonb_build_array($2::text)
 else rights->>'level'='transition' and rights->'transitions' @> jsonb_build_array($3::text) end is true)
 from source_bindings b cross join lateral (values(b.filters->'permissions'),(b.filters->'capabilities')) x(rights)
 where b.id=$1`, p.Binding, a.Field, a.Transition).Scan(&ok)
		if e != nil || !ok {
			return source.Hidden
		}
		e = tx.QueryRow(ctx, `select state from operation_receipts where id=$1 and actor_ref=$2 and operation_key=$3 and target_ref=$4 and request_digest=$5 and action=$6`, a.Operation, p.scope.User, a.Operation, a.Ticket, a.digest, "native."+a.rights().Level).Scan(&state)
		if e == nil {
			if live != nil {
				return source.Hidden
			}
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		e = tx.QueryRow(ctx, `select true from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where t.id=$1 and t.binding_id=$2 and t.instance_key=$3 and t.external_id=$4 and t.row_version=$5
 and v.id=$6 and v.source_revision=$7 and t.control='active' and t.closed_at is null
 and t.status not in ('closed','cancelled') and t.deleted_at is null for update of t`,
			a.Ticket, p.Binding, p.Instance, a.ExternalID, a.TicketVersion, a.InputID, a.SourceRevision).Scan(&ok)
		if e != nil {
			return source.Hidden
		}
		e = tx.QueryRow(ctx, `select not exists(select from operation_receipts where target_ref=$1 and action in ('native.update','native.transition')
 and (state='reconciling' or state='recorded' and expected_revision=$2))`, a.Ticket, a.SourceRevision).Scan(&ok)
		if e != nil || !ok {
			return source.Hidden
		}
		if live == nil {
			return nil
		}
		_, e = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,'reconciling',jsonb_build_object('ticketId',$7::text,'bindingId',$10::text,'inputId',$11::text,'field',$12::text,'transition',$13::text,'writerEpoch',$14::bigint))`,
			a.Operation, p.scope.Org, p.scope.Workspace, p.scope.User, a.Operation, "native."+a.rights().Level, a.Ticket, a.digest, a.SourceRevision, p.Binding, a.InputID, a.Field, a.Transition, a.Epoch)
		return e
	})
	return state, err
}
func (p policy) reserve(ctx context.Context, b source.Binding) error {
	_, e := p.gate(ctx, &b)
	p.write.reserved = e == nil
	return e
}

// Write runs one independently approved operation as the verified service
// actor. The long-running worker never consumes or retries these commands.
func (w *Worker) Write(ctx context.Context, file string) (string, error) {
	a, e := readAttempt(file)
	if e != nil {
		return "", e
	}
	for _, b := range w.bindings {
		if b.Binding != a.Binding || b.scope.Workspace != a.Workspace || b.scope.User != a.User || b.actor != a.Actor || b.Epoch != a.Epoch {
			continue
		}
		p := b.policy
		p.write = a
		state, e := p.gate(ctx, nil)
		if e != nil {
			return "", e
		}
		if state == "recorded" {
			return state, nil
		}
		if state != "" {
			return state, source.Unknown
		}
		ref, e := p.send(ctx, &http.Client{Transport: w.transport})
		if !a.reserved {
			return "", source.Hidden
		}
		if e != nil || ref == "" {
			return "reconciling", source.Unknown
		}
		e = p.scope.Within(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `update operation_receipts set state='recorded',external_ref=$2,checked_at=clock_timestamp()
 where id=$1 and state='reconciling' and request_digest=$3 returning state`, a.Operation, ref, a.digest).Scan(&state)
		})
		if e != nil {
			return "reconciling", source.Unknown
		}
		return state, nil
	}
	return "", source.Hidden
}

func (p policy) send(ctx context.Context, client *http.Client) (string, error) {
	a := p.write
	m := source.Comment{Reference: p.ref(a.ExternalID), Staff: true, Operation: a.Operation, Version: a.SourceRevision}
	switch p.Provider {
	case "jira":
		j, e := jira.New(client, p.Route, jira.Policy{Access: p.jiraAccess, Release: p.jiraRelease})
		if e != nil {
			return "", e
		}
		if a.Field != "" {
			if strings.TrimSpace(a.Field) != a.Field {
				return "", source.Hidden
			}
			e = j.Update(ctx, m, a.Field, a.Value)
		} else {
			e = j.Transition(ctx, m, a.Transition)
		}
		return a.ExternalID, e
	case "gitlab":
		g, e := gitlab.New(client, p.Route, p)
		if e != nil {
			return "", e
		}
		// The adapter also supports reopening. This command must never
		// override a terminal source state or a closed local ticket.
		if a.Transition == "reopen" {
			return "", source.Hidden
		}
		if a.Field != "" {
			if json.Unmarshal(a.Value, &a.text) != nil {
				return "", source.Hidden
			}
			m.Body = a.text
			return g.Update(ctx, m, a.Field)
		}
		m.Body = a.Transition
		return g.Transition(ctx, m)
	}
	return "", source.Hidden
}
