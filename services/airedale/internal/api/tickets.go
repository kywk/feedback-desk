package api

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"airedale/internal/intake"
)

func registerTickets(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/public/sessions", "startPublicReport", startPublicReport)
	add("POST /api/v1/workspaces/{workspaceId}/public/tickets", "createPublicTicket", createTicket)
	add("POST /api/v1/workspaces/{workspaceId}/tickets", "createTicket", createTicket)
	add("GET /api/v1/workspaces/{workspaceId}/tickets", "listTickets", tickets)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}", "readTicket", detail)
	add("PATCH /api/v1/workspaces/{workspaceId}/tickets/{ticketId}", "updateTicket", detail)
	add("DELETE /api/v1/workspaces/{workspaceId}/tickets/{ticketId}", "deleteTicket", detail)
	add("GET /api/v1/workspaces/{workspaceId}/operations/{operationId}", "readOperation", readOperation)
}

func report(m object) {
	fields(m, "summary description", "priority labels environment category reporterName pageUrl attachmentIds issueType productId sourceSystem externalRef occurredAt steps expectedResult impact")
	if v, ok := m["occurredAt"].(string); ok {
		_, err := time.Parse(time.RFC3339Nano, v)
		require(err == nil, 400)
	}
	if v, ok := m["productId"].(string); ok {
		require(uuid7.MatchString(v), 400)
	}
	if env, ok := m["environment"].(object); ok {
		fields(env, "name version", "")
	}
	if raw, ok := m["pageUrl"].(string); ok {
		u, err := url.Parse(raw)
		require(err == nil && u.Hostname() != "" && (strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://")) && !strings.ContainsAny(raw, " \t\r\n"), 400)
	}
	ids, _ := m["attachmentIds"].([]string)
	for i, v := range ids {
		require(uuid7.MatchString(v) && !slices.Contains(ids[:i], v), 400)
	}
}

func (q *request) event(tid string, rev int64, kind string, message any, payload object) {
	q.exec(`INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,message_id,payload,snapshot)
 SELECT $1,$2,$3,$4,$5,$6,$7,clock_timestamp(),$8,$9,jsonb_strip_nulls(jsonb_build_object(
 'inputRevision',input_revision,'control',control,'progress',progress,'controlVersion',control_version,'round',round,
 'operationId',(SELECT operation_id FROM operation_receipts WHERE id=nullif($10,'')::uuid)))
 FROM tickets WHERE id=$4`, id(), q.org, q.ws, tid, rev, kind, q.actor, message, payload, q.receipt)
	q.exec("UPDATE tickets SET source_revision=$2 WHERE id=$1", tid, strconv.FormatInt(rev, 10))
	q.enqueueNotifications(tid, rev, kind)
}

// Upload IDs become attachment IDs. V1's trigger consumes the upload in
// the same transaction. Anonymous owners keep their opaque actor reference.
func (q *request) claim(tid string, rev int64) { q.attach(tid, rev, nil, nil, "public") }
func (q *request) attach(tid string, rev int64, message, draft any, visibility string) {
	ids, _ := q.input["attachmentIds"].([]string)
	for i, attachment := range ids {
		attachment = strings.ToLower(attachment)
		require(uuid7.MatchString(attachment) && !slices.Contains(ids[:i], attachment), 400)
		ids[i] = attachment
		if draft != nil {
			var retained bool
			check(q.row("SELECT EXISTS(SELECT FROM attachments a JOIN objects o ON o.id=a.object_id WHERE a.id=$1 AND a.draft_id=$2 AND a.report_id=$3 AND o.deleted_at IS NULL AND o.state='available')", attachment, draft, tid).Scan(&retained))
			if retained {
				continue
			}
		}
		var found string
		check(q.row(`INSERT INTO attachments(id,organization_id,workspace_id,report_id,object_id,caption,author_ref,revision,visibility,message_id,draft_id)
 SELECT u.id,u.organization_id,u.workspace_id,$1,u.object_id,'',u.owner_ref,$2,$5,$6,$7
 FROM uploads u JOIN objects o ON o.id=u.object_id
 WHERE u.id=$3 AND u.owner_ref=$4 AND u.claimed_at IS NULL AND u.expires_at>clock_timestamp() AND o.state='available' AND o.deleted_at IS NULL
 RETURNING id`, tid, rev, attachment, q.actor, visibility, message, draft).Scan(&found))
		q.exec("UPDATE objects SET expires_at=NULL WHERE id=(SELECT object_id FROM uploads WHERE id=$1)", attachment)
	}
}

func createTicket(q *request) {
	public := q.op == "createPublicTicket"
	q.authorize("tickets:write")
	q.status = 202
	if q.input["connectionId"] != nil {
		q.acceptExternal()
		return
	}
	report(q.input)
	if v, ok := q.input["productId"].(string); ok {
		require(strings.ToLower(v) == q.product, 403)
	}
	if q.boundTicket != "" {
		q.visible(q.boundTicket)
	}
	if q.replay(q.ws) {
		return
	}
	require(q.boundTicket == "", 409)
	var key string
	check(q.row("UPDATE workspaces SET next_number=next_number+1 WHERE id=$1 RETURNING key_prefix||'-'||(next_number-1)::text", q.ws).Scan(&key))
	tid, ref := id(), q.member
	var raw string
	var secret any
	if public {
		raw = strings.Join([]string{"ticket", q.org, q.ws, q.actor, tid, token()}, ".")
		secret = digest(raw)
		ref = q.actor
	}
	var expires time.Time
	check(q.row(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_id,reporter_ref,reporter_token_hash,
 title,description,reporter_name,issue_type,priority,labels,environment_name,environment_version,page_url,category,
 status,shared,takeover,revision,latest_activity_at,product_id)
 SELECT $1,$2,$3,$4,nullif($5,'')::uuid,$6,$7,m->>'summary',m->>'description',m->>'reporterName',m->>'issueType',m->>'priority',
 ARRAY(SELECT jsonb_array_elements_text(m->'labels')),m#>>'{environment,name}',m#>>'{environment,version}',m->>'pageUrl',m->>'category',
 'open',false,false,1,now(),nullif($9,'')::uuid FROM (SELECT $8::jsonb m) input RETURNING created_at+interval '30 days'`, tid, q.org, q.ws, key, q.member, ref, secret, q.input, q.product).Scan(&expires))
	q.exec(`INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id)
 VALUES($1,$2,$3,$4,'native',$5,$3)`, q.org, q.ws, tid, q.binding, tid)
	priority, _ := q.input["priority"].(string)
	check(intake.Create(q.ctx, q.tx, q.org, q.ws, intake.Ticket{
		ID: tid, SourceRef: tid, Receipt: q.receipt, DisplayKey: key, Revision: "1",
		Title: q.input["summary"].(string), Priority: priority,
	}))
	q.claim(tid, 1)
	q.event(tid, 1, "ticket.created", nil, q.input)
	q.enqueuePM(tid)
	q.record(tid)
	q.finish(false)
	if public {
		q.exec("UPDATE public_sessions SET report_id=$2 WHERE id=$1", q.actor, tid)
		q.output["ticketToken"] = raw
		q.output["expiresAt"] = expires
	}
}

func detail(q *request) {
	tid := q.r.PathValue("ticketId")
	if q.op == "readTicket" {
		q.authorize("tickets:read")
		q.output = q.present(q.readTicket(tid), true)
		return
	}
	q.authorize("tickets:write")
	deleting := q.op == "deleteTicket"
	if deleting {
		require(q.admin() && q.editor(), 403)
		var deleted bool
		check(q.row(`SELECT deleted_at IS NOT NULL FROM reports r JOIN source_refs s ON s.report_id=r.id
 JOIN source_bindings b ON b.id=s.binding_id WHERE r.id=$1 AND b.enabled AND b.kind='native' FOR SHARE OF b`, tid).Scan(&deleted))
		if q.replay(tid) {
			return
		}
		require(!deleted, 404)
	}
	current := q.readTicket(tid)
	if !deleting {
		require(q.editor() || current["reporterRef"] == q.actor, 403)
		report(q.input)
		if v, ok := q.input["productId"].(string); ok {
			require(strings.ToLower(v) == current["productId"], 403)
		}
		if q.replay(tid) {
			return
		}
	}
	q.precondition()
	require(current["sourceState"] != "closed" && (q.kind != "service" || current["control"] == "active"), 409)
	var revision int64
	if deleting {
		check(q.row("UPDATE reports SET deleted_at=clock_timestamp(),status='deleted',confirmation_started_at=NULL,revision=revision+1 WHERE id=$1 RETURNING revision", tid).Scan(&revision))
		q.exec("UPDATE tickets SET control='paused',write_blocked=true,control_version=control_version+1 WHERE id=$1", tid)
		q.stopTasks(tid)
		q.event(tid, revision, "ticket.deleted", nil, object{})
	} else {
		require(hash(current["latest"]) != hash(q.input), 422)
		check(q.row(`UPDATE reports SET issue_type=m->>'issueType',priority=m->>'priority',labels=ARRAY(SELECT jsonb_array_elements_text(m->'labels')),
 reporter_name=m->>'reporterName',environment_name=m#>>'{environment,name}',environment_version=m#>>'{environment,version}',
 confirmation_started_at=NULL,status=CASE WHEN status='waiting' THEN 'in_progress' ELSE status END,
 page_url=m->>'pageUrl',category=m->>'category',revision=revision+1,latest_activity_at=clock_timestamp()
 FROM (SELECT $2::jsonb m) input WHERE id=$1 RETURNING revision`, tid, q.input).Scan(&revision))
		q.claim(tid, revision)
		q.confirmationControl(tid, "supplement", inputProgress(current))
		q.event(tid, revision, "ticket.updated", nil, q.input)
		if current["control"] == "active" {
			q.enqueuePM(tid)
		}
	}
	q.record(tid)
	q.finish(false)
}
