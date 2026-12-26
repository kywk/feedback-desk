package ticket

import (
	"collie/internal/source"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"slices"
	"strings"
)

func (s *request) create() (obj, error) {
	m := s.in
	s.id = newID()
	s.tid = s.id
	ext, reporter, state, control, rev := s.id, s.user, "open", "active", "v1"
	var b binding
	var e error
	if m["connectionId"] != nil {
		if !fields(m, "connectionId externalId sourceRevision", "") || !valid(str(m, "connectionId")) || str(m, "externalId") == "" || str(m, "sourceRevision") == "" {
			return nil, bad
		}
		b, e = s.active(str(m, "connectionId"))
		if e != nil {
			return nil, e
		}
		ext = str(m, "externalId")
		r, e := s.remote(b, ext)
		if e != nil {
			return nil, e
		}
		if r.Version != m["sourceRevision"] {
			return nil, conflict
		}
		var existing, bindingID, version string
		e = s.row(`select t.id::text,t.binding_id::text,v.source_revision from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision where t.instance_key=$1 and t.external_id=$2 and t.deleted_at is null`, b.instance, ext).Scan(&existing, &bindingID, &version)
		if e == nil {
			if bindingID != b.id || version != r.Version {
				return nil, conflict
			}
			s.id = existing
			s.tid = existing
			return s.receipt("recorded"), nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
		if !b.accepts(r) {
			return nil, hidden
		}
		reporter, state, control, rev = r.ReporterRef, r.Status, r.Control, r.Version
		m = obj{"summary": r.Summary, "description": r.Description, "sourceState": r.SourceState, "labels": r.Labels}
		if r.Environment != nil {
			m["environment"] = r.Environment
		}
		if r.IssueType != "" {
			m["issueType"] = r.IssueType
		}
		if r.Priority != "" {
			m["priority"] = r.Priority
		}
		if r.Component != "" {
			m["component"] = r.Component
		}
	} else {
		if !fields(m, "summary description", "labels priority issueType environment attachmentIds") || str(m, "summary") == "" || str(m, "description") == "" {
			return nil, bad
		}
		for _, k := range []string{"priority", "issueType"} {
			if m[k] != nil && str(m, k) == "" {
				return nil, bad
			}
		}
		if _, ok := m["labels"].([]string); !ok && m["labels"] != nil {
			return nil, bad
		}
		if m["environment"] != nil {
			env, _ := m["environment"].(obj)
			if !fields(env, "name version", "") || str(env, "name") == "" || str(env, "version") == "" {
				return nil, bad
			}
		}
		b, e = s.builtin()
		if e != nil {
			return nil, e
		}
		m["sourceState"] = state
	}
	var display string
	if e = s.row(`update workspaces set next_number=next_number+1 where id=$1 returning key_prefix||'-'||(next_number-1)`, s.ws).Scan(&display); e != nil {
		return nil, e
	}
	e = s.exec(`insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision,closed_at)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,'intake',$10,1,case when $9 in ('closed','cancelled') then now() end)`, s.id, s.org, s.ws, b.id, b.instance, ext, display, reporter, state, control)
	if e != nil {
		return nil, e
	}
	labels, _ := m["labels"].([]string)
	if labels == nil {
		labels = []string{}
		m["labels"] = labels
	}
	e = s.exec(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,issue_type,priority,labels,environment_name,environment_version,snapshot)
 values($1,$2,$3,$4,1,$5,$6,$7,$8,$9,$10,$11,$12::jsonb#>>'{environment,name}',$12::jsonb#>>'{environment,version}',$12)`, newID(), s.org, s.ws, s.id, rev, hash(m), m["summary"], m["description"], m["issueType"], m["priority"], labels, m)
	if e != nil {
		return nil, e
	}
	return s.receipt("recorded"), s.attach("", "public")
}
func (s *request) load(id string) error {
	var d obj
	var ext, instance string
	e := s.row(`select t.external_id,t.instance_key,jsonb_strip_nulls(jsonb_build_object(
 'ticketId',t.id,'displayKey',t.display_key,'summary',v.title,'description',v.description,
 'sourceState',coalesce(v.snapshot->>'sourceState',t.status),'status',t.status,'progress',t.phase,'control',t.control,
 'version','v'||t.row_version,'reporterRef',t.reporter_ref,'connectionId',t.binding_id,
 'sourceRevision',v.source_revision,'inputRevision','i'||t.current_revision,'updatedAt',t.updated_at,
 'assigneeId',om.user_id,'allowedActions','[]'::jsonb,'issueType',v.issue_type,'priority',v.priority,'labels',v.labels,
 'component',v.snapshot->'component','environment',v.snapshot->'environment',
 'attachmentIds',case when $3 then array(select a.id from ticket_attachments a join objects o on o.id=a.object_id where a.ticket_id=t.id and a.comment_id is null and a.withdrawn_at is null and (a.visibility='public' or $2) and o.state='available' order by a.id) end))
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 left join workspace_members w on w.id=t.assignee_id left join organization_members om on om.id=w.member_id
 where t.id=$1 and t.deleted_at is null for share of t`, id, s.team, s.action != "listTickets").Scan(&ext, &instance, &d)
	if e != nil {
		return e
	}
	b, e := s.active(str(d, "connectionId"))
	if e != nil {
		return e
	}
	if instance != b.instance {
		return hidden
	}
	d["sourceKind"] = b.kind
	if b.kind == "builtin" {
		if !s.team && d["reporterRef"] != s.user {
			return hidden
		}
		d["sourceState"] = d["status"]
	} else {
		r, e := s.remote(b, ext)
		if e != nil {
			return e
		}
		if r.Version != d["sourceRevision"] || r.ReporterRef != d["reporterRef"] {
			return hidden
		}
		s.sourceETag = r.ETag
		d["externalId"] = ext
		if s.write && !r.Writable() {
			return conflict
		}
	}
	s.detail = d
	s.binding = b
	if s.action != "controlTicket" && (s.staff && s.canPost || s.reviewer) {
		d["allowedActions"] = s.allowed()
	}
	if s.action == "readTicket" {
		s.etag = fmt.Sprintf("%q", d["version"])
		delete(d, "component")
	}
	return nil
}
func (s *request) tickets() (obj, error) {
	ids, e := s.ids("select id::text from tickets where deleted_at is null order by updated_at desc,id")
	if e != nil {
		return nil, e
	}
	var items []obj
	for _, id := range ids {
		e = s.load(id)
		if invisible(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		d := s.detail
		if !s.matches(d) {
			continue
		}
		for _, k := range []string{"description", "reporterRef", "environment", "attachmentIds"} {
			delete(d, k)
		}
		items = append(items, d)
	}
	return s.page(items, "ticketId")
}
func (s *request) matches(d obj) bool {
	for k, vs := range s.query {
		v := vs[0]
		switch k {
		case "cursor", "limit":
			continue
		case "projectRef":
			if s.binding.project != v {
				return false
			}
		case "keyword":
			if !strings.Contains(strings.ToLower(fmt.Sprint(d["displayKey"], " ", d["summary"], " ", d["description"], " ", str(d, "externalId"))), strings.ToLower(v)) {
				return false
			}
		case "label":
			a, _ := d["labels"].([]any)
			if !slices.Contains(a, any(v)) {
				return false
			}
		default:
			if str(d, k) != v {
				return false
			}
		}
	}
	return true
}
func (s *request) mayComment(vis string) bool {
	if !s.staff {
		if vis != "public" {
			return false
		}
		owner := s.user
		if s.binding.kind != "builtin" {
			owner = s.binding.actor
		}
		if s.detail["reporterRef"] != owner {
			return false
		}
	}
	return vis == "internal" || slices.Contains(s.binding.actions, "comment")
}
func (s *request) message() (obj, error) {
	m := s.in
	vis := str(m, "visibility")
	if !fields(m, "body visibility", "attachmentIds") || str(m, "body") == "" || !one(vis, "public internal") {
		return nil, bad
	}
	if !s.mayComment(vis) {
		return nil, denied
	}
	if e := s.check(str(s.detail, "version")); e != nil {
		return nil, e
	}
	if one(str(s.detail, "status"), "closed cancelled") || one(str(s.detail, "control"), "cancelled reconciling") {
		return nil, conflict
	}
	external := s.binding.kind != "builtin" && vis == "public"

	comment := newID()
	s.event = obj{"commentId": comment}
	e := s.exec(`insert into ticket_comments(id,organization_id,workspace_id,ticket_id,comment_ref,author_ref,visibility,revision,body)
 values($1,$2,$3,$4,$5,$6,$7,'v1',$8)`, comment, s.org, s.ws, s.tid, s.op, s.user, vis, m["body"])
	if e != nil {
		return nil, e
	}
	if e = s.attach(comment, vis); e != nil {
		return nil, e
	}
	if external {
		// T10 rechecks binding epoch, actor and revisions before delivery.
		if s.detail["control"] != "active" || (s.binding.kind == "airedale" && !source.StrongETag(s.sourceETag)) {
			return nil, conflict
		}
		e = s.exec(`insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token)
 select $1,$2,$3,$4,'ticket.comment',jsonb_build_object('operationId',$4::text,'ticketId',$5::text,'commentId',$6::text,'connectionId',id,'writerEpoch',writer_epoch,'sourceRevision',$7::text,'inputRevision',$8::text,'version',$9::text,'actorRef',$10::text,'sourceETag',$12::text),now(),0,0 from source_bindings where id=$11`, newID(), s.org, s.ws, s.op, s.tid, comment, s.detail["sourceRevision"], s.detail["inputRevision"], s.detail["version"], s.user, s.binding.id, s.sourceETag)
		return s.receipt("accepted"), e
	}
	// Internal discussion is not effective input. Immutable approvals stay
	// associated with the previous version when a public supplement arrives.
	if vis == "public" {
		version, err := s.currentVersion()
		if err != nil {
			return nil, err
		}
		if e = StopAnalysis(s, s.tx, version, "input_changed"); e != nil {
			return nil, e
		}
		return s.receipt("recorded"), s.advanceInput(comment, "commentId")
	}
	return s.receipt("recorded"), s.exec("update tickets set current_revision=current_revision where id=$1", s.tid)
}
func (s *request) advanceInput(ref, key string) error {
	e := s.exec(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,issue_type,priority,labels,environment_name,environment_version,snapshot)
 select $1,v.organization_id,v.workspace_id,t.id,v.revision+1,case when t.instance_key='builtin' then 'v'||(v.revision+1) else v.source_revision end,$2,v.title,v.description,v.issue_type,v.priority,v.labels,v.environment_name,v.environment_version,v.snapshot||jsonb_build_object($5::text,$3::text)
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision where t.id=$4`, newID(), hash([]any{s.tid, s.detail["inputRevision"], s.in, ref}), ref, s.tid, key)
	if e != nil {
		return e
	}
	return s.exec("update tickets set current_revision=current_revision+1 where id=$1", s.tid)
}
func (s *request) objects(sql, key string, args ...any) (obj, error) {
	rows, e := s.tx.Query(s, sql, args...)
	if e != nil {
		return nil, e
	}
	items, e := pgx.CollectRows(rows, pgx.RowTo[obj])
	if e != nil {
		return nil, e
	}
	return s.page(items, key)
}
func (s *request) messages() (obj, error) {
	return s.objects(`select jsonb_strip_nulls(jsonb_build_object('commentId',c.id,'revision',c.revision,'authorRef',c.author_ref,'visibility',c.visibility,'body',c.body,'occurredAt',c.created_at,'operationId',r.id,
 'attachmentIds',array(select a.id from ticket_attachments a join objects o on o.id=a.object_id where a.comment_id=c.id and a.withdrawn_at is null and o.state='available' and (a.visibility='public' or $2) order by a.id)))
 from ticket_comments c left join operation_receipts r on r.id::text=c.comment_ref and r.target_ref=c.ticket_id::text
 where c.ticket_id=$1 and c.deleted_at is null and (c.visibility='public' or $2)
 and (r.state is distinct from 'accepted' or c.author_ref=$3 or $2) order by c.created_at,c.id`, "commentId", s.tid, s.team, s.user)
}
