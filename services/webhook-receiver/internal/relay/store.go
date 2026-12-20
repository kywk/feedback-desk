package relay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strconv"
	"strings"
	"time"
	"webhook-receiver/internal/platform"
)

type session struct {
	context.Context
	pgx.Tx
	Route
	lease  time.Duration
	result any
	tag    string
}

func (s *session) row(q string, args ...any) pgx.Row { return s.QueryRow(s.Context, q, args...) }
func (s *session) accepted(op, id string) {
	s.result = map[string]string{"operationId": op, "resourceId": id, "state": "accepted"}
}
func (s *session) record(event string, h hint, sum string) error {
	var key, prior string
	err := s.row(`select id::text,digest from deliveries where event_id=$1`, event).Scan(&key, &prior)
	if errors.Is(err, pgx.ErrNoRows) {
		key = platform.NewID().String()
		_, err = s.Exec(s.Context, `insert into deliveries(id,route_id,event_id,digest,envelope,received_at,available_at,expires_at)
 values($1,current_setting('app.route_id')::uuid,$2,$3,$4,now(),now(),now()+interval '24 hours')`, key, event, sum, h)
	} else if err == nil && prior != sum {
		return conflict
	}
	s.accepted(key, key)
	return err
}

// V1 allows no edits to the envelope. Append non-dispatchable control
// records, keyed outside the 256-character native event namespace.
// The per-route transaction lock serializes revisions against claims.
const latest = ` left join lateral (
 select (j.envelope->>'revision')::bigint as revision, j.envelope->>'action' as action
 from deliveries j where j.route_id=d.route_id and j.available_at='infinity'
 and j.envelope->>'target'=d.id::text order by revision desc limit 1
) ctl on true `

func (s *session) leaseID(key, generation string) string {
	mac := hmac.New(sha256.New, []byte(s.Secret))
	fmt.Fprintf(mac, "receiver-lease/v1/%s/%s/%s/%s", s.Binding, key, generation, s.Consumer)
	return generation + "." + fmt.Sprintf("%x", mac.Sum(nil))
}
func (s *session) claim() error {
	rows, e := s.Query(s.Context, `with batch as (
 select d.id from deliveries d `+latest+`
 where d.available_at<=clock_timestamp() and d.expires_at>clock_timestamp()
 and (d.state='pending' or d.state='leased' and d.lease_until<=clock_timestamp())
 and ctl.action is distinct from 'quarantine'
 order by d.received_at,d.id limit 32 for update of d
 ), claimed as (
 update deliveries d set state='leased',lease_owner=$1,lease_token=lease_token+1,
 lease_until=least(expires_at,clock_timestamp()+$2::bigint*interval '1 microsecond')
 from batch where d.id=batch.id returning d.*
 ) select id::text,event_id,envelope,lease_token::text,lease_until from claimed order by received_at,id`, s.Consumer, s.lease.Microseconds())
	if e != nil {
		return e
	}
	defer rows.Close()
	items := []any{}
	for rows.Next() {
		var key, event, token string
		var until time.Time
		var payload hint
		if e = rows.Scan(&key, &event, &payload, &token, &until); e != nil {
			return e
		}
		items = append(items, map[string]any{"provider": s.Provider, "deliveryId": key, "eventId": event, "leaseToken": s.leaseID(key, token), "leaseUntil": until, "payload": payload})
	}
	s.result = map[string]any{"items": items}
	b, e := json.Marshal(s.result)
	if e != nil {
		return e
	}
	s.tag = strconv.Quote(digest(b))
	return rows.Err()
}
func (s *session) status(key, action, match, op, reason string) error {
	var event, state string
	var expires time.Time
	var version, rev int64
	err := s.row(`select d.event_id,d.expires_at,d.row_version,coalesce(ctl.revision,0),
 case when d.state='acked' then 'acked' when d.expires_at<=clock_timestamp() then 'expired'
 when ctl.action='quarantine' then 'quarantined'
 when d.lease_until>clock_timestamp() then 'leased' else 'pending' end
 from deliveries d `+latest+` where d.id=$1 and d.available_at<>'infinity' for update of d`, key).Scan(&event, &expires, &version, &rev, &state)
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return err
	}
	tag := fmt.Sprintf(`"%s-%d-%d-%s"`, key, version, rev, state)
	if action == "" {
		s.tag = tag
		s.result = map[string]any{"deliveryId": key, "eventId": event, "state": state, "expiresAt": expires}
		return nil
	}
	if match != tag {
		return stale
	}
	if action == "quarantine" && state != "pending" || action == "replay" && state != "quarantined" {
		return conflict
	}
	id := platform.NewID().String()
	meta := map[string]any{"target": key, "action": action, "reason": reason, "revision": rev + 1}
	err = s.row(`insert into deliveries(id,route_id,event_id,digest,envelope,received_at,available_at,expires_at)
 select $1,route_id,$2,$3,$4,clock_timestamp(),'infinity',expires_at from deliveries
 where id=$5 and expires_at>clock_timestamp() returning id::text`, id, journalKey(op), s.operationDigest(action, key, match, reason), meta, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return conflict
	}
	s.accepted(id, key)
	return err
}
func journalKey(op string) string { return strings.Repeat("#", 257) + digest([]byte(op)) }
func (s *session) operationDigest(parts ...string) string {
	b, _ := json.Marshal(append(parts, s.Consumer, s.Binding))
	return digest(b)
}
func (s *session) write(action, key, match, op string, data map[string]string) error {
	if strings.TrimSpace(op) == "" || len(op) > 512 {
		return bad
	}
	reason := data["reason"]
	token := data["leaseToken"]
	receipt := data["receiptId"]
	var sum string
	if action == "ack" {
		if len(data) != 2 || !uuid(receipt) || strings.TrimSpace(token) == "" {
			return invalid
		}
		sum = s.operationDigest(action, key, token, receipt)
	} else {
		if match == "" {
			return required
		}
		if len(data) != 1 || action == "replay" && reason != "reviewed" || action == "quarantine" && reason != "unverifiable" && reason != "retry_exhausted" && reason != "invalid_hint" {
			return invalid
		}
		sum = s.operationDigest(action, key, match, reason)
	}
	var id, old string
	e := s.row(`select id::text,digest from delivery_receipts where operation_key=$1
 union all select id::text,digest from deliveries where event_id=$2`, op, journalKey(op)).Scan(&id, &old)
	if e == nil {
		if old != sum {
			return conflict
		}
		s.accepted(id, key)
		return nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if action != "ack" {
		return s.status(key, action, match, op, reason)
	}
	generation, _, _ := strings.Cut(token, ".")
	n, e := strconv.ParseInt(generation, 10, 64)
	if e != nil || n <= 0 || !same(s.leaseID(key, strconv.FormatInt(n, 10)), token) {
		return lost
	}
	id = platform.NewID().String()
	// V1's AFTER INSERT trigger checks owner, enabled route and DB time,
	// and atomically advances the delivery or rolls back the receipt.
	_, e = s.Exec(s.Context, `insert into delivery_receipts(id,route_id,delivery_id,consumer_ref,operation_key,lease_token,receipt_id,digest,outcome)
 values($1,current_setting('app.route_id')::uuid,$2,$3,$4,$5,$6,$7,'acked')`, id, key, s.Consumer, op, n, receipt, sum)
	s.accepted(id, key)
	return e
}
