// Package invitation consumes case.invite events under the original engineer's scope.
package invitation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"collie/internal/cases"
	"collie/internal/platform"
	"collie/internal/source"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const Topic = "case.invite"

// Refresh returns request-local Gate, Access, Observe and Approved callbacks.
// The returned approval must come from independent, current policy records.
type Handler struct {
	DB      platform.Beginner
	Refresh func(context.Context, platform.Scope, v.Subject) (cases.Store, Approval, error)
	Writer  func(context.Context, platform.Scope, source.Binding) (source.Writer, error)
	// Airedale reads all matching public messages by authenticated receipt or
	// original operation key. Never implement this with airedale.Reader.Lookup.
	Airedale func(context.Context, source.Reference, string, string) ([]Message, error)
}

type Message struct {
	Operation, Receipt, Ticket, Author, Body string
	Public                                   bool
}

// Approval binds the exact public text to one recipient and evidence set.
type Approval struct {
	Clearance v.Clearance
	Public    cases.Public
}

func (a Approval) Matches(c v.Clearance, in cases.Invitation) bool {
	return c.TicketID != "" && c.VersionID != "" && c.RunID != "" && c.EvidenceDigest != "" &&
		reflect.DeepEqual(a.Clearance, c) && in.TicketID == c.TicketID && in.PlanID == c.PlanID &&
		in.EnvironmentID == c.EnvironmentID && in.EvidenceDigest == c.EvidenceDigest &&
		a.Public.Summary == in.Summary && a.Public.Version == in.Version && slices.Equal(a.Public.Steps, in.Steps)
}

type job struct {
	Clearance  v.Clearance
	Invitation cases.Invitation
	binding    source.Binding
	state      string
	token      int64
}

func (j job) public() cases.Public {
	i := j.Invitation
	return cases.Public{Summary: i.Summary, Version: i.Version, Steps: i.Steps}
}

func (j job) body() string {
	p := j.public()
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n版本：%s\n驗收步驟", p.Summary, p.Version)
	for i, s := range p.Steps {
		fmt.Fprintf(&b, "\n%d. %s", i+1, s)
	}
	return b.String()
}

// load is repeated inside the locked Claim/Confirm transaction. The event
// carries no authority, routing data or public text.
func load(ctx context.Context, tx pgx.Tx, sc platform.Scope, op string) (job, error) {
	var j job
	var binding, external, instance, hash, pinned string
	err := tx.QueryRow(ctx, `select r.result,coalesce(r.result->>'InvitationRoute',''),r.state,r.request_digest,o.lease_token,t.binding_id::text,t.external_id,t.instance_key
 from outbox_events o join operation_receipts r on r.id::text=o.event_key and r.action=o.topic
 join tickets t on t.id::text=r.target_ref
 join ticket_events e on e.ticket_id=t.id and e.binding_id=t.binding_id and e.event_id=o.event_key and e.kind=o.topic and e.digest=r.request_digest
 join ticket_versions v on v.id=e.version_id and v.ticket_id=t.id and v.revision=t.current_revision
 where o.topic='case.invite' and o.event_key=$1 and r.actor_ref=$2
 and o.payload=jsonb_build_object('operationId',o.event_key) and o.delivered_at is null
 and o.available_at<=clock_timestamp() and (o.lease_until is null or o.lease_until<=clock_timestamp())
 and r.state in ('accepted','reconciling') and r.external_ref is null
 and t.closed_at is null and t.deleted_at is null and t.phase='verification' and t.control='active'
 and r.result->'Clearance'->>'TicketID'=r.target_ref and r.result->'Clearance'->>'VersionID'=v.id::text
 and r.result->'Invitation'->>'IdempotencyKey'=r.operation_key and r.result->'Invitation'->>'IfMatch'=r.expected_revision
 for share of o,r,t`, op, sc.UserID.String()).Scan(&j, &pinned, &j.state, &hash, &j.token, &binding, &external, &instance)
	if err != nil {
		return job{}, err
	}
	raw, err := json.Marshal([]any{cases.Link{}, j.Invitation})
	if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != hash ||
		!(Approval{j.Clearance, j.public()}).Matches(j.Clearance, j.Invitation) {
		return job{}, cases.Invalid
	}
	s := source.Scope{Org: sc.OrganizationID.String(), Workspace: sc.WorkspaceID.String(), User: sc.UserID.String()}
	j.binding, err = s.Access(ctx, tx, binding, external, "comment")
	if err != nil {
		return job{}, err
	}
	if !j.binding.Staff || instance != j.binding.Instance || external == "" {
		return job{}, cases.Denied
	}
	if j.state == "reconciling" && pinned != j.route() || j.state == "accepted" && pinned != "" {
		return job{}, cases.Stale
	}
	return j, nil
}

// Only a digest is stored, never the endpoint or delegated account details.
func (j job) route() string {
	raw, _ := json.Marshal([]any{j.binding.Reference, j.binding.Instance, j.binding.Epoch, j.Clearance, j.public()})
	return fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
}

// Handle takes an operation ID from the trusted scoped dispatcher. Only a
// successful accepted -> reconciling transition authorizes a single Post.
func (h Handler) Handle(ctx context.Context, sc platform.Scope, op string) error {
	if h.DB == nil || h.Refresh == nil || uuid.Validate(op) != nil {
		return cases.Invalid
	}
	var j job
	err := platform.WithScope(ctx, h.DB, sc, func(tx pgx.Tx) error {
		var err error
		j, err = load(ctx, tx, sc, op)
		return err
	})
	if err != nil {
		return err
	}
	m := source.Comment{Reference: j.binding.Reference, Operation: op, Version: j.Clearance.SourceRevision, Staff: true, Body: j.body()}
	var w source.Writer
	if m.Kind != "builtin" {
		if h.Writer == nil || m.Kind == "airedale" && h.Airedale == nil {
			return cases.Denied
		}
		w, err = h.Writer(ctx, sc, j.binding)
		if err != nil {
			return err
		}
		if w == nil || w.Kind() != m.Kind {
			return cases.Denied
		}
	}
	fresh := func() (cases.Store, error) {
		if w != nil {
			snap, e := w.Read(ctx, m.Reference)
			if e != nil {
				return cases.Store{}, e
			}
			if !snap.Writable() || snap.TicketID != m.ExternalID || snap.Version != m.Version || m.Kind == "airedale" && !source.StrongETag(snap.ETag) {
				return cases.Store{}, cases.Stale
			}
			m.ETag = snap.ETag
		}
		s, approval, e := h.Refresh(ctx, sc, j.Clearance.Subject)
		if e != nil {
			return cases.Store{}, e
		}
		if e == nil && !approval.Matches(j.Clearance, j.Invitation) {
			return cases.Store{}, cases.Denied
		}
		s.DB = h.DB
		return s, nil
	}
	s, err := fresh()
	if err != nil {
		return err
	}
	sending := j.state == "accepted"
	var ref string
	checked := false
	// The final disclosure check runs after Gate, under the cases locks.
	// Builtin publication shares Claim's commit and cannot survive rollback.
	guard := func(s cases.Store, claim bool) cases.Store {
		approved := s.Approved
		s.Approved = func(c context.Context, tx pgx.Tx, scope platform.Scope, clear v.Clearance, in cases.Invitation) bool {
			current, e := load(c, tx, scope, op)
			if e != nil || !reflect.DeepEqual(current, j) || !(Approval{j.Clearance, j.public()}).Matches(clear, in) ||
				approved == nil || !approved(c, tx, scope, clear, in) {
				return false
			}
			if claim && sending {
				tag, err := tx.Exec(c, `update operation_receipts set result=jsonb_set(result,'{InvitationRoute}',to_jsonb($2::text)) where id=$1 and state='accepted'`, op, j.route())
				if err != nil || tag.RowsAffected() != 1 {
					return false
				}
			}
			if w == nil {
				if claim && sending {
					_, e = tx.Exec(c, `insert into ticket_comments(id,organization_id,workspace_id,ticket_id,comment_ref,author_ref,visibility,revision,body)
 values($1,$2,$3,$4,$5,$6,'public','v1',$7)`, uuid.Must(uuid.NewV7()).String(), scope.OrganizationID, scope.WorkspaceID, in.TicketID, op, scope.UserID.String(), m.Body)
					if e != nil {
						return false
					}
				}
				var id string
				e = tx.QueryRow(c, `select id::text from ticket_comments where ticket_id=$1 and comment_ref=$2 and author_ref=$3 and visibility='public' and revision='v1' and body=$4 and deleted_at is null for share`, in.TicketID, op, scope.UserID.String(), m.Body).Scan(&id)
				if e != nil || !claim && id != ref {
					return false
				}
				ref = id
			}
			checked = true
			return true
		}
		return s
	}
	p, err := guard(s, true).Claim(ctx, sc, op)
	if sending {
		if err != nil {
			return err
		}
		if !checked || !reflect.DeepEqual(p, j.public()) {
			return cases.Denied
		}
		j.state = "reconciling"
		j.token++
	} else {
		// Claim rechecks Gate before rejecting a second claim. A conflict
		// elsewhere (before Approved) is never permission to look up.
		if !checked || !errors.Is(err, cases.Conflict) {
			return source.Unknown
		}
	}
	if w != nil {
		ref, err = h.deliver(ctx, w, m, sending)
		if err != nil {
			return err
		}
	}
	s, err = fresh()
	if err != nil {
		return err
	}
	return guard(s, false).Confirm(ctx, sc, op, ref)
}

func (h Handler) deliver(ctx context.Context, w source.Writer, m source.Comment, send bool) (string, error) {
	var posted, ref string
	var err error
	if send {
		posted, err = w.Post(ctx, m)
		if err != nil || strings.TrimSpace(posted) == "" {
			return "", source.Unknown
		}
	}
	switch m.Kind {
	case "airedale":
		rows, e := h.Airedale(ctx, m.Reference, m.Operation, posted)
		if e != nil || len(rows) != 1 {
			return "", source.Unknown
		}
		r := rows[0]
		if !r.Public || r.Author != m.Actor || r.Ticket != m.ExternalID || r.Body != m.Body ||
			(posted == "" && r.Operation != m.Operation) || (r.Operation != "" && r.Operation != m.Operation) || uuid.Validate(r.Receipt) != nil {
			return "", source.Unknown
		}
		ref = r.Receipt
	case "gitlab", "jira":
		ref, err = w.Lookup(ctx, m)
	default:
		return "", cases.Denied
	}
	if err != nil || strings.TrimSpace(ref) == "" || send && posted != ref {
		return "", source.Unknown
	}
	return ref, nil
}
