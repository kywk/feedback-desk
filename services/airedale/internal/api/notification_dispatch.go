package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"time"

	notify "airedale/internal/notification"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (q *request) enqueueNotifications(tid string, rev int64, kind string) {
	check(notify.Enqueue(q.ctx, q.tx, q.org, q.ws, tid, rev, kind))
}

// Commit one attempt at a time. Keep authorization rows locked through the
// bounded POST. If the commit fails the receiver can deduplicate by eventId.
func dispatchNotifications(ctx context.Context, p *pgxpool.Pool, org, ws string) error {
	for range 50 {
		q := &request{ctx: ctx, org: org, ws: ws}
		var found bool
		err := transaction(q, p, func() {
			q.scope(id())
			// Writers (including revocations) lock the workspace before the queue.
			q.exec("SELECT id FROM workspaces WHERE id=$1 FOR SHARE", ws)
			var eid, sid, tid, revision string
			var occurred time.Time
			var attempts int
			err := q.row(`SELECT id,subscription_id,ticket_id,revision::text,occurred_at,attempts FROM notifications
 WHERE state='pending' AND next_attempt_at<=clock_timestamp()
 ORDER BY next_attempt_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&eid, &sid, &tid, &revision, &occurred, &attempts)
			if errors.Is(err, pgx.ErrNoRows) {
				return
			}
			check(err)
			found = true
			var raw, ref, display string
			err = q.row("SELECT e.url,e.secret_ref,r.display_key"+notify.RecipientsSQL+
				" AND s.id=$2 FOR SHARE OF s,e,w,o,u,p,g,r,b", tid, sid).Scan(&raw, &ref, &display)
			if errors.Is(err, pgx.ErrNoRows) {
				q.exec("UPDATE notifications SET state='quarantined' WHERE id=$1", eid)
				return
			}
			check(err)
			body, err := json.Marshal(object{"eventId": eid, "ticketId": tid, "displayKey": display, "visibleRevision": revision, "occurredAt": occurred.UTC()})
			check(err)
			state := "quarantined"
			if sendNotification(ctx, raw, ref, body) {
				state = "delivered"
			} else if attempts < 2 {
				state = "pending"
			}
			q.exec(`UPDATE notifications SET state=$2,attempts=attempts+1,
 next_attempt_at=clock_timestamp()+interval '1 minute' WHERE id=$1`, eid, state)
		})
		if err != nil || !found {
			return err
		}
	}
	return nil
}

var webhookRef = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func validWebhookURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "https" || (u.Scheme == "http" && ip.IsLoopback())
}

func sendNotification(ctx context.Context, raw, ref string, body []byte) bool {
	if !validWebhookURL(raw) || !webhookRef.MatchString(ref) {
		return false
	}
	key := os.Getenv("AIREDALE_WEBHOOK_KEY_" + ref)
	if len(key) < 32 {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, raw, bytes.NewReader(body))
	if err != nil {
		return false
	}
	timestamp := time.Now().UTC().Format(time.RFC3339Nano)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	// A verified destination cannot delegate approval via a redirect or proxy.
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusNoContent
}
