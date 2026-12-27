package api

import (
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

var agentSecret = regexp.MustCompile("^[0-9a-f]{64}$")

func agentCheck(err error) {
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
}

// The digest lookup is only a routing hint. Lock in admin order and
// recheck the secret and current grant under tenant RLS before use.
func (q *request) agentScope(secret string) {
	require(agentSecret.MatchString(secret), 401)
	q.secret = digest(secret)
	agentCheck(q.row("SELECT organization_id,workspace_id,id FROM public.auth_agent_instance($1)", q.secret).Scan(&q.org, &q.ws, &q.actor))
	q.scope(q.actor)
	var active bool
	agentCheck(q.row("SELECT true FROM organizations WHERE id=$1 AND state='active' FOR SHARE", q.org).Scan(&active))
	agentCheck(q.row("SELECT true FROM workspaces WHERE id=$1 AND state='active' FOR SHARE", q.ws).Scan(&active))
	q.kind = "agent"
}

const liveProvider = ` FROM agent_instances a JOIN agent_definitions d ON d.id=a.definition_id
 JOIN providers p ON p.id=d.provider_id WHERE a.id=$1 AND p.enabled AND p.kind='external' AND p.protocol IN ('mcp','bridge')`

func exchangeAgentPairing(q *request) {
	fields(q.input, "code instanceRef", "")
	instance := registryID(q.input["instanceRef"])
	require(len(q.r.Header.Values("Authorization")) == 0, 400)
	q.agentScope(q.input["code"].(string))
	require(q.actor == instance, 401)
	var ok bool
	agentCheck(q.row("SELECT true"+liveProvider+` AND a.state='pending' AND a.code_digest=$2
 FOR UPDATE OF a FOR SHARE OF p`, instance, q.secret).Scan(&ok))
	// Check expiry after acquiring locks. A competing exchange cannot recover
	// the credential, even with the same operation key.
	require(!q.replay(instance), 409)
	credential := token()
	agentCheck(q.row(`UPDATE agent_instances SET state='paired',code_digest=NULL,credential_digest=$3,last_seen_at=clock_timestamp()
 WHERE id=$1 AND code_digest=$2 AND state='pending' AND expires_at>clock_timestamp() RETURNING true`, instance, q.secret, digest(credential)).Scan(&ok))
	q.output = object{"credential": credential}
	q.finish(true)
}

func (q *request) authenticateAgent() string {
	q.agentBearer()
	var ok bool
	agentCheck(q.row("SELECT true"+liveProvider+` AND a.state='paired' AND a.credential_digest=$2
 FOR UPDATE OF a FOR SHARE OF p`, q.actor, q.secret).Scan(&ok))
	q.exec("UPDATE agent_instances SET last_seen_at=clock_timestamp() WHERE id=$1", q.actor)
	return q.actor
}

func (q *request) agentBearer() {
	raw, ok := strings.CutPrefix(q.r.Header.Get("Authorization"), "Bearer ")
	require(ok, 401)
	q.agentScope(raw)
}

// Revoked instances can only report evidence for their own attempts.
// The cleanup handler checks the holder and lease token.
func (q *request) authenticateCleanupAgent() string {
	require(q.op == "reportCleanup", 403)
	q.agentBearer()
	var ok bool
	agentCheck(q.row(`SELECT true FROM agent_instances WHERE id=$1 AND credential_digest=$2
 AND state IN ('paired','revoked') FOR UPDATE`, q.actor, q.secret).Scan(&ok))
	return q.actor
}

// Revocation and the write fence commit together. Never release a lease or
// change a committed result without reconciliation evidence.
func (q *request) stopAgentAttempts(instance string) {
	tasks := collect[string](q, `SELECT a.task_id::text FROM task_attempts a
 WHERE a.holder_ref=$1 AND a.phase IN ('claimed','sent_unknown','running','stopping')
 ORDER BY a.task_id`, instance)
	for _, task := range tasks {
		// A closed or unavailable source must not prevent revocation.
		q.exec(`SELECT r.id FROM reports r JOIN source_refs s ON s.report_id=r.id
 JOIN tickets t ON t.source_ref_id=s.id JOIN tasks k ON k.ticket_id=t.id WHERE k.id=$1 FOR UPDATE OF r`, task)
		q.exec(`SELECT t.id FROM tickets t JOIN tasks k ON k.ticket_id=t.id WHERE k.id=$1 FOR UPDATE OF t`, task)
		q.exec(`UPDATE tasks SET write_blocked=true WHERE id=$1 AND NOT write_blocked
 AND EXISTS (SELECT 1 FROM task_attempts WHERE task_id=$1 AND holder_ref=$2
 AND phase IN ('claimed','sent_unknown','running','stopping'))`, task, instance)
		q.exec(`UPDATE task_attempts SET phase='stopping' WHERE task_id=$1 AND holder_ref=$2
 AND phase IN ('claimed','sent_unknown','running')`, task, instance)
	}
}
