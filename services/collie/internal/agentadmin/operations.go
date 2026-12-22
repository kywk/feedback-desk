package agentadmin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func tag(n int64) string { return fmt.Sprintf(`"v%d"`, n) }
func (s *request) matchVersion(n int64) error {
	s.etag = tag(n)
	if s.match != s.etag {
		return problem(412)
	}
	return nil
}

// Leave all locks behind before invoking a remote adapter. Recheck the session
// and membership in a new transaction before consuming the result.
func (s *request) outside(call func()) error {
	if err := s.Tx.Commit(s.Context); err != nil {
		return err
	}
	call()
	tx, err := s.pool.Begin(s.Context)
	if err != nil {
		return err
	}
	s.Tx = tx
	if err = s.scope(); err != nil {
		return err
	}
	return s.admin()
}

type receipt struct {
	Choice *choice
	Tag    string
	Body   json.RawMessage
}

func (s *request) handle(r *http.Request) error {
	if s.action == "selection" || s.action == "events" {
		if err := s.access(); err != nil {
			return err
		}
	}
	if r.Method == "GET" {
		switch s.action {
		case "selection":
			return s.listTicketAgents()
		case "rules":
			return s.readRules(r)
		case "providerView", "catalog":
			return s.view(r)
		default:
			return s.history(r)
		}
	}
	if s.match == "" {
		return problem(428)
	}
	raw, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 262144))
	if err != nil || !json.Valid(raw) {
		return problem(400)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return problem(400)
	}
	fingerprint := digest(compact.String() + "\x00" + s.match)
	key := "agent." + s.action + "." + digest(s.target+"\x00"+s.key)
	if _, err = s.Exec(s.Context, "select pg_advisory_xact_lock(hashtextextended($1,0))", s.ws+key); err != nil {
		return err
	}
	var previous, state string
	var saved receipt
	err = s.row(`select request_digest,state,coalesce(result,'{}') from operation_receipts where actor_ref=$1 and operation_key=$2`, s.actor.UserID, key).Scan(&previous, &state, &saved)
	if err == nil {
		if previous != fingerprint {
			s.conflict = true
			return problem(409)
		}
		if state != "recorded" {
			return problem(409)
		}
		s.etag = saved.Tag
		d := json.NewDecoder(bytes.NewReader(saved.Body))
		d.UseNumber()
		return d.Decode(&s.result)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	op := id()
	_, err = s.Exec(s.Context, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending')`, op, s.org, s.ws, s.actor.UserID, key, "agent."+s.action, first(s.target, op), fingerprint, s.match)
	if err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	switch s.action {
	case "binding", "sync":
		err = s.configure(r)
	case "save", "activate":
		err = s.changeRules(r)
	case "selection":
		err = s.selectAgent(r)
	case "trial":
		err = s.trial(r, op)
	default:
		return problem(404)
	}
	if err != nil {
		return err
	}
	body, err := json.Marshal(s.result)
	if err != nil {
		return err
	}
	_, err = s.Exec(s.Context, `update operation_receipts set state='recorded',result=$2,checked_at=now() where id=$1`, op, receipt{s.selection, s.etag, body})
	if err != nil {
		return err
	}
	return s.audit(s.actor.UserID, first(s.target, op))
}
func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func page(r *http.Request) (int, int, error) {
	q := r.URL.Query()
	n, e := strconv.Atoi(first(q.Get("limit"), "50"))
	off, f := strconv.Atoi(first(q.Get("cursor"), "0"))
	if e != nil || f != nil || n < 1 || n > 100 || off < 0 || off > 2147483647 || len(q["limit"]) > 1 || len(q["cursor"]) > 1 {
		return 0, 0, problem(400)
	}
	return off, n, nil
}
func (s *request) paginate(items []json.RawMessage, off, n int) {
	var next any
	if len(items) > n {
		next = strconv.Itoa(off + n)
		items = items[:n]
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	s.result = object{"items": items, "nextCursor": next}
	data, _ := json.Marshal(s.result)
	s.etag = fmt.Sprintf("%q", digest(string(data)))
}

func (s *request) history(r *http.Request) error {
	off, n, err := page(r)
	if err != nil {
		return err
	}
	query := map[string]string{
		"events": `select jsonb_strip_nulls(jsonb_build_object('attemptId',a.id,'eventKey',e.event_key,'occurredAt',e.created_at,
 'summary',coalesce(nullif(e.summary->>'summary',''),'等待確認'),'waitReason',nullif(e.summary->>'waitReason',''),
 'nextAction',coalesce(nullif(e.summary->>'nextAction',''),'檢查任務'),
 'stopVerified',coalesce(e.summary->'stopVerified'='true'::jsonb,false),'releaseVerified',coalesce(e.summary->'releaseVerified'='true'::jsonb,false)))
 from agent_attempt_events e join agent_attempts a on a.id=e.attempt_id where a.task_id=$3 order by e.created_at,e.id`,
		"usage": `select jsonb_build_object('attemptId',a.id,'trial',a.trial,'source',u.source,'quality',u.quality,'amount',u.amount,'unit',u.unit)
 ||jsonb_strip_nulls(jsonb_build_object('currency',u.currency))
 from agent_usage u join agent_attempts a on a.id=u.attempt_id order by u.created_at,u.id`,
		"audit": `select jsonb_build_object('requestId',id,'actorRef',actor_ref,'action',action,'outcome',outcome,'occurredAt',created_at)
 from audit_logs where workspace_id=$3 and action like 'agent.%' order by created_at,id`,
	}[s.action]
	args := []any{n + 1, off}
	if s.action == "events" {
		args = append(args, s.target)
	}
	if s.action == "audit" {
		args = append(args, s.ws)
	}
	rows, err := s.Query(s.Context, query+" limit $1 offset $2", args...)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		return err
	}
	s.paginate(items, off, n)
	return nil
}

func nonempty(s string) bool { return strings.TrimSpace(s) != "" }
