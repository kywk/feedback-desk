package api

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var uuid7 = regexp.MustCompile("(?i)^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$")

const tokenSQL = `SELECT jsonb_strip_nulls(jsonb_build_object('tokenId',t.id,'workspaceId',t.workspace_id,
 'userId',u.id,'kind',t.kind,'scopes',t.scopes,'expiresAt',t.expires_at,'revokedAt',t.revoked_at))
 FROM api_tokens t JOIN workspace_members w ON t.member_id=w.id JOIN organization_members o ON w.member_id=o.id
 JOIN users u ON u.id=o.user_id WHERE (u.id=$1 OR ($2 AND u.kind='service'))`

func tokenEndpoint(q *request) {
	q.authenticate()
	q.enter()
	switch q.op {
	case "issueToken":
		q.issueToken()
	case "listTokens":
		q.page(collect[object](q, tokenSQL+" AND t.id::text>$3 ORDER BY t.id LIMIT $4", q.user, q.admin(), q.cursor(), q.limit+1), "tokenId")
	default:
		target := q.r.PathValue("tokenId")
		q.output = q.one(tokenSQL+" AND t.id=$3", q.user, q.admin(), target)
		q.tag(q.session, q.output)
		if q.op == "readToken" || q.replay(target) {
			return
		}
		q.precondition()
		require(q.output["revokedAt"] == nil, 409)
		q.exec("UPDATE api_tokens SET revoked_at=clock_timestamp() WHERE id=$1", target)
		q.record(target)
		q.finish(false)
	}
}
func (q *request) issueToken() {
	m := q.input
	fields(m, "kind scopes expiresAt userId", "")
	user := strings.ToLower(m["userId"].(string))
	require(uuid7.MatchString(user), 400)
	scopes := m["scopes"].([]string)
	kind := m["kind"].(string)
	choices([]string{kind}, "api cli inspection service")
	switch kind {
	case "inspection":
		choices(scopes, "inspection:read inspection:reply inspection:confirm")
	case "api", "cli":
		choices(scopes, "tickets:read tickets:write mcp")
	case "service":
		choices(scopes, "tickets:read tickets:write")
	}
	if kind == "service" {
		require(q.admin(), 403)
	} else {
		require(user == q.user, 403)
	}
	var member string
	var roles []string
	check(q.row(`SELECT w.id,ARRAY(SELECT role FROM member_roles WHERE member_id=w.id)
 FROM workspace_members w JOIN organization_members o ON w.member_id=o.id JOIN users u ON u.id=o.user_id
 WHERE u.id=$1 AND (u.kind='service')=$2 AND u.disabled_at IS NULL AND w.state='active' AND o.state='active' FOR SHARE OF w,o,u`, user, kind == "service").Scan(&member, &roles))
	require(canIssue(roles, scopes), 403)
	expires, err := time.Parse(time.RFC3339Nano, m["expiresAt"].(string))
	require(err == nil, 400)
	if q.replay(user) {
		return
	}
	raw := strings.Join([]string{q.org, q.ws, user, token()}, ".")
	tid := id()
	var valid bool
	check(q.row("SELECT $1::timestamptz>clock_timestamp()", expires).Scan(&valid))
	require(valid, 422)
	q.exec("INSERT INTO api_tokens(id,organization_id,workspace_id,member_id,kind,digest,scopes,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)", tid, q.org, q.ws, member, kind, digest(raw), scopes, expires)
	q.output = object{"metadata": q.one(tokenSQL+" AND t.id=$3", q.user, q.admin(), tid), "accessToken": raw}
	q.finish(true)
}
func canIssue(roles, scopes []string) bool {
	for _, scope := range scopes {
		allowed := false
		for _, role := range roles {
			switch scope {
			case "mcp", "tickets:read":
				allowed = role == "developer" || role == "reviewer" || role == "viewer" || role == "reporter"
			case "tickets:write":
				allowed = role == "developer" || role == "reporter"
			case "inspection:confirm":
				allowed = role == "developer"
			case "inspection:read", "inspection:reply":
				allowed = role == "reviewer" || role == "developer"
			}
			if allowed {
				break
			}
		}
		if !allowed {
			return false
		}
	}
	return len(scopes) > 0
}

// The prefix only routes the lookup. Verify the digest of the entire token,
// its owner and current membership before returning any principal data.
func (q *request) tokenPrincipal() {
	raw, ok := strings.CutPrefix(q.r.Header.Get("Authorization"), "Bearer ")
	parts := strings.Split(raw, ".")
	require(ok && len(parts) == 4 && len(parts[3]) == 64, 401)
	for _, part := range parts[:3] {
		require(uuid7.MatchString(part), 401)
	}
	q.org, q.ws, q.user = parts[0], parts[1], parts[2]
	q.scope(q.user)
	var name, kind string
	lock := " FOR SHARE"
	if q.r.Method != "GET" {
		// Acquire the write lock up front. Concurrent retries must not both
		// hold share locks and then attempt to upgrade the same workspace.
		lock = " FOR SHARE OF t,w,o,u,g FOR UPDATE OF s"
	}
	err := q.row(`SELECT u.display_name,u.kind,t.kind,t.scopes FROM api_tokens t JOIN workspace_members w ON w.id=t.member_id
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 JOIN organizations g ON g.id=o.organization_id JOIN workspaces s ON s.id=w.workspace_id
 WHERE t.digest=$1 AND u.id=$2 AND t.revoked_at IS NULL AND t.expires_at>clock_timestamp()
 AND (t.kind='service')=(u.kind='service') AND u.disabled_at IS NULL AND o.state='active' AND w.state='active'
 AND g.state='active' AND s.state='active'`+lock, digest(raw), q.user).Scan(&name, &kind, &q.kind, &q.scopes)
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
	if q.op == "inspectTickets" || q.op == "inspectTicketAction" {
		require(q.kind == "inspection", 403)
	} else {
		require(slices.Contains([]string{"api", "cli", "service"}, q.kind), 403)
	}
	require(q.membership() && canIssue(q.roles, q.scopes), 403)
	q.output = object{"userId": q.user, "displayName": name, "kind": kind, "platformAdmin": false, "organizationId": q.org, "workspaceId": q.ws}
}
