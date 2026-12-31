package api

import (
	"errors"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func startPublicReport(q *request) {
	check(q.row("SELECT organization_id FROM public_entry($1)", q.ws).Scan(&q.org))
	q.user = id()
	q.scope(q.user)
	q.publicWorkspace()
	q.nativeBinding()
	host, _, err := net.SplitHostPort(q.r.RemoteAddr)
	require(err == nil, 400)
	q.actor = digest(host)
	if q.replay(q.ws) {
		return
	}
	var count int
	check(q.row(`INSERT INTO rate_limits(id,organization_id,workspace_id,subject_hash,action,window_start,count)
 VALUES($1,$2,$3,$4,$5,date_trunc('minute',clock_timestamp()),1)
 ON CONFLICT(organization_id,workspace_id,subject_hash,action,window_start)
 DO UPDATE SET count=rate_limits.count+1 RETURNING count`, id(), q.org, q.ws, q.actor, q.op).Scan(&count))
	require(count <= 20, 429)
	raw := strings.Join([]string{"public", q.org, q.ws, q.user, q.product, token()}, ".")
	var expires time.Time
	check(q.row(`INSERT INTO public_sessions(id,organization_id,workspace_id,digest,expires_at)
 VALUES($1,$2,$3,$4,clock_timestamp()+interval '15 minutes') RETURNING expires_at`, q.user, q.org, q.ws, digest(raw)).Scan(&expires))
	q.output = object{"accessToken": raw, "expiresAt": expires}
	q.finish(true)
}

func (q *request) publicWorkspace() {
	check(q.row(`SELECT coalesce(w.default_product_id::text,'') FROM workspaces w JOIN organizations o ON o.id=w.organization_id
 WHERE w.id=$1 AND w.state='active' AND o.state='active' AND w.public_reporting AND w.default_product_id IS NOT NULL FOR SHARE OF o FOR UPDATE OF w`, q.ws).Scan(&q.product))
}

func (q *request) anonymous(raw string) {
	parts := strings.Split(raw, ".")
	require(len(parts) == 6 && uuid7.MatchString(parts[1]) && uuid7.MatchString(parts[2]) && uuid7.MatchString(parts[3]), 401)
	require(parts[2] == q.ws, 403)
	q.kind, q.org, q.actor = parts[0], parts[1], parts[3]
	q.user = q.actor
	q.scope(q.user)
	q.publicWorkspace()
	var err error
	if q.kind == "public" {
		err = q.row(`SELECT coalesce(report_id::text,'') FROM public_sessions WHERE id=$1 AND digest=$2 AND expires_at>clock_timestamp() FOR UPDATE`, q.actor, digest(raw)).Scan(&q.boundTicket)
	} else {
		require(uuid7.MatchString(parts[4]), 401)
		err = q.row(`SELECT id FROM reports WHERE id=$1 AND reporter_ref=$2 AND reporter_token_hash=$3 AND deleted_at IS NULL
 AND created_at+interval '30 days'>clock_timestamp()`, parts[4], q.actor, digest(raw)).Scan(&q.boundTicket)
	}
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
	if q.kind == "public" {
		require(parts[4] == q.product, 403)
		require(q.op == "createPublicTicket" || q.boundTicket == "" && uploadOperation(q.op), 403)
	} else {
		require(q.op == "readOperation" || uploadOperation(q.op) || q.r.PathValue("ticketId") != "", 403)
		if tid := q.r.PathValue("ticketId"); tid != "" {
			require(tid == q.boundTicket, 404)
		}
	}
}

func uploadOperation(op string) bool {
	return slices.Contains([]string{"startUpload", "readUpload", "uploadContent", "completeUpload"}, op)
}

// Resolve the workspace from the credential, then compare it with the
// requested workspace before reading a source or replaying any receipt.
func (q *request) authorize(scope string) {
	raw := strings.TrimPrefix(q.r.Header.Get("Authorization"), "Bearer ")
	switch {
	case q.rpcID != nil: // reportMCP has already locked the principal.
	case strings.HasPrefix(raw, "public.") || strings.HasPrefix(raw, "ticket."):
		require(strings.HasPrefix(q.r.Header.Get("Authorization"), "Bearer "), 401)
		q.anonymous(raw)
	case strings.Count(raw, ".") == 3:
		ws := q.ws
		q.tokenPrincipal()
		require(ws == q.ws, 403)
		q.output = nil
	default:
		q.authenticate()
		q.enter()
	}
	if q.op == "createPublicTicket" {
		require(q.kind == "public", 403)
	}
	if q.kind != "public" && q.kind != "ticket" {
		q.actor = q.member
		review := q.kind == "session" && (scope == "messages:write" || scope == "attachments:write") && slices.Contains(q.roles, "reviewer")
		if scope == "attachments:write" || scope == "messages:write" {
			scope = "tickets:write"
		}
		if q.kind != "session" {
			require(slices.Contains(q.scopes, scope), 403)
		}
		if q.op == "readOperation" {
			require(canIssue(q.roles, []string{scope}), 404)
		}
		require(review || canIssue(q.roles, []string{scope}), 403)
		check(q.row("SELECT coalesce(default_product_id::text,'') FROM workspaces WHERE id=$1", q.ws).Scan(&q.product))
	}
	// A disabled native source must not hide independent external bindings.
	switch q.op {
	case "createPublicTicket", "deleteTicket", "createSubscription", "readSubscription", "revokeSubscription", "listNotifications", "replayNotification":
		q.nativeBinding()
	default:
		if q.op == "createTicket" && q.input["connectionId"] == nil || uploadOperation(q.op) || q.kind == "inspection" {
			q.nativeBinding()
		}
	}
	if tid := q.r.PathValue("ticketId"); tid != "" && q.op != "deleteTicket" {
		q.visible(tid)
	}
}

func (q *request) nativeBinding() {
	// The native binding may already have been provisioned. Never create
	// another one to bypass a disabled or ambiguous source.
	bindings := collect[object](q, "SELECT jsonb_build_object('id',id,'enabled',enabled) FROM source_bindings WHERE kind='native' LIMIT 2 FOR SHARE")
	if len(bindings) == 0 {
		if q.op == "createTicket" || q.op == "createPublicTicket" {
			q.binding = q.ws
			q.exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind) VALUES($1,$2,$3,'native')", q.org, q.ws, q.binding)
		}
		return
	}
	require(len(bindings) == 1 && bindings[0]["enabled"] == true, 404)
	q.binding = bindings[0]["id"].(string)
}

func (q *request) visible(tid string) {
	e, ok := q.ticketAccess(tid)
	require(ok, 404)
	q.external = e
	if e == nil {
		q.nativeBinding()
		return
	}
	q.binding = e.binding.ID
	switch q.op {
	case "readDeliveries", "planDelivery", "actOnDelivery", "decideDelivery", "reportDeliveryEvidence", "changeCaseLink", "markRead", "readAnalysis", "readTicket", "readOperation", "createTicket", "listMessages", "postMessage", "listAttachments", "downloadAttachment", "controlTicket", "reconcileOperation", "listTicketReceipts", "listTicketEvents", "listTicketJobs", "readResolution":
	default:
		require(false, 403)
	}
}
