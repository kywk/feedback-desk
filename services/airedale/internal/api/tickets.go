package api

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

func registerTickets(add routes) {
	add("POST "+workspace+"/public/tickets", "createPublicTicket", createTicket)
	add("POST "+workspace+"/tickets", "createTicket", createTicket)
	add("GET "+workspace+"/tickets", "listTickets", tickets)
	add("GET "+ticket, "readTicket", detail)
	add("PATCH "+ticket, "updateTicket", detail)
	add("DELETE "+ticket, "deleteTicket", detail)
	add("GET "+workspace+"/changes", "readChanges", changes)
}

func report(m object) {
	fields(m, "summary description", "priority labels environment category reporterName pageUrl attachmentIds issueType")
	if env, ok := m["environment"].(object); ok {
		fields(env, "name version", "")
	}
	if raw, ok := m["pageUrl"].(string); ok {
		u, err := url.Parse(raw)
		require(err == nil && u.Hostname() != "" && (strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://")) && !strings.ContainsAny(raw, " \t\r\n"), 400)
	}
	ids, _ := m["attachmentIds"].([]string)
	for i, v := range ids {
		require(uuid.MatchString(v) && !slices.Contains(ids[:i], v), 400)
	}
}

func (q *request) event(tid string, rev int64, kind string, message any, payload object) {
	q.exec(`INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,message_id,payload)
 VALUES($1,$2,$3,$4,$5,$6,$7,clock_timestamp(),$8,$9)`, id(), q.org, q.ws, tid, rev, kind, q.actor, message, payload)
}

// Upload IDs become attachment IDs. V1's trigger consumes the upload in
// the same transaction. Anonymous owners keep their opaque actor reference.
func (q *request) claim(tid string, rev int64) { q.attach(tid, rev, nil, nil, "public") }
func (q *request) attach(tid string, rev int64, message, draft any, visibility string) {
	ids, _ := q.input["attachmentIds"].([]string)
	for i, attachment := range ids {
		attachment = strings.ToLower(attachment)
		require(uuid.MatchString(attachment) && !slices.Contains(ids[:i], attachment), 400)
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
	if public {
		q.publicSession(true)
	} else {
		q.authorize("tickets:write")
		require(q.editor() || slices.Contains(q.roles, "reporter"), 403)
		q.status = 202
	}
	report(q.input)
	if q.replay(q.ws) {
		return
	}
	var key string
	check(q.row("UPDATE workspaces SET next_number=next_number+1 WHERE id=$1 RETURNING key_prefix||'-'||(next_number-1)::text", q.ws).Scan(&key))
	tid, ref := id(), q.member
	var raw string
	var secret any
	if public {
		raw = token()
		secret = digest(raw)
		ref = q.actor
	}
	var expires time.Time
	check(q.row(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_id,reporter_ref,reporter_token_hash,
 title,description,reporter_name,issue_type,priority,labels,environment_name,environment_version,page_url,category,
 status,shared,takeover,revision,latest_activity_at)
 SELECT $1,$2,$3,$4,nullif($5,'')::uuid,$6,$7,m->>'summary',m->>'description',m->>'reporterName',m->>'issueType',m->>'priority',
 ARRAY(SELECT jsonb_array_elements_text(m->'labels')),m#>>'{environment,name}',m#>>'{environment,version}',m->>'pageUrl',m->>'category',
 'open',false,false,1,now() FROM (SELECT $8::jsonb m) input RETURNING created_at+interval '30 days'`, tid, q.org, q.ws, key, q.member, ref, secret, q.input).Scan(&expires))
	q.claim(tid, 1)
	q.event(tid, 1, "ticket.created", nil, q.input)
	if public {
		q.output = object{"ticketId": tid, "displayKey": key, "ticketToken": raw, "expiresAt": expires}
	} else {
		q.record(tid)
	}
	q.finish(public)
}

// Both list and detail use the same projection. Source credentials see
// only public children even when their service member has a team role.
const projection = `WITH visible AS (
 SELECT r.*,
 coalesce((SELECT jsonb_agg(a.id ORDER BY a.id) FROM attachments a JOIN objects o ON o.id=a.object_id WHERE o.deleted_at IS NULL AND o.state='available' AND a.report_id=r.id AND a.draft_id IS NULL AND ($3 OR a.visibility='public')),'[]') files,
 (SELECT count(*) FROM messages m WHERE m.report_id=r.id AND m.deleted_at IS NULL AND ($3 OR m.visibility='public')) messages_count,
 NOT EXISTS(SELECT FROM read_positions p WHERE p.report_id=r.id AND p.viewer_ref=$1 AND p.last_read_at>=coalesce(
 (SELECT max(m.created_at) FROM messages m WHERE m.report_id=r.id AND m.deleted_at IS NULL AND ($3 OR m.visibility='public')),r.created_at))
 AND coalesce((SELECT m.author_ref<>$1 FROM messages m WHERE m.report_id=r.id AND m.deleted_at IS NULL AND ($3 OR m.visibility='public') ORDER BY m.created_at DESC,m.id DESC LIMIT 1),r.reporter_ref<>$2) unread,
 CASE WHEN $3 THEN r.status IN ('open','reopened','in_progress') AND coalesce((SELECT m.author_kind='reporter' FROM messages m WHERE m.report_id=r.id AND m.visibility='public' AND m.deleted_at IS NULL ORDER BY m.created_at DESC,m.id DESC LIMIT 1),true)
 ELSE r.status='waiting' END reply
 FROM reports r WHERE ($4 OR r.reporter_ref=$2) AND r.deleted_at IS NULL
 ) SELECT jsonb_strip_nulls(jsonb_build_object('ticketId',id,'displayKey',display_key,'summary',title,'description',description,
 'sourceState',status,'progress',status,'status',status,'version',revision::text,
 'control',CASE WHEN takeover THEN 'manual_takeover' WHEN status IN ('resolved','closed') THEN 'cancelled' ELSE 'active' END,
 'reporterRef',reporter_ref,'reporterName',reporter_name,'issueType',issue_type,'priority',priority,'labels',labels,
 'environment',CASE WHEN environment_name IS NOT NULL THEN jsonb_build_object('name',environment_name,'version',environment_version) END,
 'pageUrl',page_url,'category',category,'assigneeId',assignee_id,'completedAt',completed_at,
 'createdAt',created_at,'updatedAt',updated_at,'latestActivityAt',CASE WHEN $3 THEN greatest(latest_activity_at,
 (SELECT max(m.created_at) FROM messages m WHERE m.report_id=visible.id AND m.visibility='internal')) ELSE latest_activity_at END,'shared',shared,
 'unread',unread,'replyNeeded',reply,'messageCount',messages_count,'attachmentCount',jsonb_array_length(files),'attachmentIds',files))
 FROM visible WHERE `

func (q *request) visibility() []any {
	ref := q.member
	if q.kind == "ticket" {
		ref = q.actor
	}
	return []any{q.actor, ref, q.team(), q.team() || q.kind == "service"}
}

func tickets(q *request) {
	q.authorize("tickets:read")
	v := q.query
	if v.Has("status") {
		choices([]string{v.Get("status")}, "open in_progress waiting resolved closed reopened")
	}
	if v.Has("assigneeId") {
		require(uuid.MatchString(v.Get("assigneeId")), 400)
	}
	for _, k := range []string{"unread", "replyNeeded"} {
		if v.Has(k) {
			choices([]string{v.Get(k)}, "true false")
		}
	}
	args := append(q.visibility(), q.cursor(), v.Get("status"), v.Get("keyword"), strings.ToLower(v.Get("assigneeId")), v.Get("unread"), v.Get("replyNeeded"), q.limit+1)
	items := collect[object](q, projection+`id::text>$5 AND ($6='' OR status=$6)
 AND strpos(lower(title||' '||description||' '||display_key),lower($7))>0 AND ($8='' OR assignee_id::text=$8)
 AND ($9='' OR unread::text=$9) AND ($10='' OR reply::text=$10) ORDER BY id LIMIT $11`, args...)
	for _, item := range items {
		q.presentReporter(item)
	}
	q.page(items, "ticketId")
}

// Only the reporter's own interactive session sees its session identity.
// Keep member references for authorization, storage and source clients.
func (q *request) presentReporter(item object) {
	if q.kind == "session" && item["reporterRef"] == q.member {
		item["reporterRef"] = q.user
	}
}

func (q *request) readTicket(tid string) object {
	m := q.one(projection+"id=$5", append(q.visibility(), tid)...)
	var version int64
	check(q.row("SELECT row_version FROM reports WHERE id=$1", tid).Scan(&version))
	q.tag(m, version, q.kind == "session" && m["reporterRef"] == q.member)
	return m
}

func detail(q *request) {
	tid := q.r.PathValue("ticketId")
	if q.op == "readTicket" {
		q.authorize("tickets:read")
		q.output = q.readTicket(tid)
		q.presentReporter(q.output)
		return
	}
	q.authorize("tickets:write")
	deleting := q.op == "deleteTicket"
	if deleting {
		require(q.admin(), 403)
		// Only administrators can replay a deletion against its tombstone.
		var deleted bool
		check(q.row("SELECT deleted_at IS NOT NULL FROM reports WHERE id=$1", tid).Scan(&deleted))
		if q.replay(tid) {
			return
		}
		require(!deleted, 404)
	}
	current := q.readTicket(tid)
	if !deleting {
		require(q.editor() || current["reporterRef"] == q.member, 403)
		report(q.input)
		if q.replay(tid) {
			q.etag = ""
			return
		}
	}
	q.precondition()
	var revision int64
	kind := "ticket.updated"
	if deleting {
		kind = "ticket.deleted"
		check(q.row("UPDATE reports SET deleted_at=clock_timestamp(),status='deleted',revision=revision+1 WHERE id=$1 RETURNING revision", tid).Scan(&revision))
	} else {
		require(current["completedAt"] == nil && current["status"] != "closed" && current["status"] != "resolved", 409)
		check(q.row(`UPDATE reports SET title=m->>'summary',description=m->>'description',reporter_name=coalesce(m->>'reporterName',reporter_name),
 issue_type=coalesce(m->>'issueType',issue_type),priority=coalesce(m->>'priority',priority),
 labels=CASE WHEN m?'labels' THEN ARRAY(SELECT jsonb_array_elements_text(m->'labels')) ELSE labels END,
 environment_name=coalesce(m#>>'{environment,name}',environment_name),environment_version=coalesce(m#>>'{environment,version}',environment_version),
 page_url=coalesce(m->>'pageUrl',page_url),category=coalesce(m->>'category',category),revision=revision+1
 FROM (SELECT $2::jsonb m) input WHERE id=$1 RETURNING revision`, tid, q.input).Scan(&revision))
		q.claim(tid, revision)
	}
	q.event(tid, revision, kind, nil, object{})
	q.record(tid)
	q.finish(false)
}

func changes(q *request) {
	q.authorize("changes:read")
	require(q.kind == "service", 403)
	var cursor int64
	if s := q.query.Get("cursor"); s != "" {
		n, e := strconv.ParseInt(s, 10, 64)
		require(e == nil && n >= 0, 400)
		cursor = n
	}
	rows, err := q.tx.Query(q.ctx, `SELECT sequence,jsonb_strip_nulls(jsonb_build_object('eventId',id,'ticketId',report_id,'sourceRevision',revision::text,'kind',kind,'occurredAt',occurred_at,'commentId',message_id))
 FROM report_events e WHERE sequence>$1 AND (message_id IS NULL OR EXISTS(SELECT FROM messages m WHERE m.id=e.message_id AND m.visibility='public'))
 ORDER BY sequence LIMIT 100`, cursor)
	check(err)
	defer rows.Close()
	items := []object{}
	for rows.Next() {
		var m object
		check(rows.Scan(&cursor, &m))
		items = append(items, m)
	}
	check(rows.Err())
	q.output = object{"changes": items, "nextCursor": strconv.FormatInt(cursor, 10)}
}
