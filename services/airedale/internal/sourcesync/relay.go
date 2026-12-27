package sourcesync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"airedale/internal/platform"
	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

type hint struct {
	ExternalID, Kind, CommentID, ChangeRef string
	OccurredAt                             time.Time
}
type delivery struct {
	DeliveryID, Provider, EventID, LeaseToken string
	LeaseUntil                                time.Time
	Payload                                   hint
}

var deliveryID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type receiver struct {
	client          *http.Client
	endpoint, token string
}

func newReceiver(binding string) (receiver, error) {
	origin := os.Getenv("AIREDALE_RECEIVER_URL")
	token := os.Getenv("AIREDALE_RECEIVER_PULL_TOKEN")
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || origin != "https://"+u.Host || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || token == "" || !deliveryID.MatchString(binding) {
		return receiver{}, tracker.ErrDenied
	}
	client := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 15 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return receiver{client, origin + "/api/v1/connections/" + binding + "/deliveries", token}, nil
}

func (r receiver) fetch(ctx context.Context) ([]delivery, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var page struct{ Items []delivery }
	if err != nil || resp.StatusCode != 200 || len(data) >= 1<<20 || json.Unmarshal(data, &page) != nil || page.Items == nil || len(page.Items) > 32 {
		return nil, tracker.ErrUnavailable
	}
	return page.Items, nil
}

func (r receiver) ack(ctx context.Context, d delivery, rid string) error {
	if !deliveryID.MatchString(d.DeliveryID) || !deliveryID.MatchString(rid) || d.LeaseToken == "" {
		return tracker.ErrDenied
	}
	data, err := json.Marshal(map[string]string{"receiptId": rid, "leaseToken": d.LeaseToken})
	if err != nil {
		return err
	}
	for range 2 {
		if !time.Now().Before(d.LeaseUntil) {
			break
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint+"/"+d.DeliveryID+"/ack", bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+r.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", digest(d.DeliveryID, rid, d.LeaseToken))
		resp, err := r.client.Do(req)
		if err != nil {
			continue
		}
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if err != nil {
			continue
		}
		if resp.StatusCode == 202 {
			return nil
		}
		if resp.StatusCode < 500 {
			break
		}
	}
	return tracker.ErrUnavailable
}

func (w worker) pull(ctx context.Context, t target) error {
	r, err := newReceiver(t.ID)
	if err != nil {
		return err
	}
	defer r.client.CloseIdleConnections()
	items, err := r.fetch(ctx)
	if err != nil {
		return err
	}
	for _, d := range items {
		if !deliveryID.MatchString(d.DeliveryID) || strings.TrimSpace(d.EventID) == "" || d.LeaseToken == "" || !time.Now().Before(d.LeaseUntil) {
			err = errors.Join(err, tracker.ErrDenied)
			continue
		}
		var rid string
		e := platform.WithScope(ctx, w.db, w.scope, func(tx pgx.Tx) error {
			var failure error
			rid, failure = w.ingest(ctx, tx, t, d)
			return failure
		})
		// Commit must succeed even when a previous ACK reply was lost.
		if e == nil && rid == "" {
			e = tracker.ErrDenied
		}
		if e == nil {
			e = r.ack(ctx, d, rid)
		}
		err = errors.Join(err, e)
	}
	return err
}

func (w worker) ingest(ctx context.Context, tx pgx.Tx, t target, d delivery) (string, error) {
	if err := lockWorkspace(ctx, tx, w.org, w.ws); err != nil {
		return "", err
	}
	b, err := source.Resolve(ctx, tx, w.org, w.ws, t.ID)
	if err != nil {
		return "", err
	}
	var cfg settings
	if b.Grant.ConnectionID != t.Connection || b.Kind != d.Provider || json.Unmarshal(b.Config, &cfg) != nil || cfg.Native.Ingress != "receiver" || cfg.Mode == "api" {
		return "", tracker.ErrDenied
	}
	proof := digest(b.ID, b.Kind, d.Payload)
	var rid, saved string
	err = tx.QueryRow(ctx, `SELECT r.id,r.request_digest FROM source_deliveries d JOIN operation_receipts r ON r.id=d.receipt_id
 WHERE d.connection_id=$1 AND d.event_id=$2`, t.Connection, d.EventID).Scan(&rid, &saved)
	if err == nil {
		if saved != proof {
			return "", tracker.ErrConflict
		}
		return rid, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	h := d.Payload
	if h.ExternalID == "" || h.OccurredAt.IsZero() {
		return "", tracker.ErrDenied
	}
	err = w.authorized(ctx, tx, b, func(c tracker.Config) error {
		i, err := tracker.Read(ctx, c, h.ExternalID)
		if err != nil {
			return err
		}
		if !h.matches(b.Kind, i) {
			return tracker.ErrConflict
		}
		ok, err := tracker.Matches(ctx, c, i, b.Config)
		if err != nil {
			return err
		}
		if !ok {
			return w.fence(ctx, tx, b.ID, i.ID)
		}
		_, err = Apply(ctx, tx, w.org, w.ws, b, i)
		return err
	})
	if err != nil {
		if errors.Is(err, tracker.ErrDenied) {
			// A missing issue may be a revoked grant. Never infer deletion or ACK.
			return "", w.fence(ctx, tx, b.ID, h.ExternalID)
		}
		return "", err
	}
	rid, err = receipt(ctx, tx, w.org, w.ws, b.ID, "receiveDelivery", t.Connection, digest(d.EventID), proof)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO source_deliveries(organization_id,workspace_id,connection_id,event_id,receipt_id)
 VALUES($1,$2,$3,$4,$5)`, w.org, w.ws, t.Connection, d.EventID, rid)
	return rid, err
}

// Stale hints may only lead to the current source snapshot. At an exact
// revision, require the claimed transition or comment to be observable.
func (h hint) matches(provider string, i tracker.Issue) bool {
	if i.ID != h.ExternalID || h.OccurredAt.IsZero() || h.OccurredAt.After(i.UpdatedAt) {
		return false
	}
	action := h.ChangeRef
	if provider == "jira" {
		suffix := "-" + h.OccurredAt.UTC().Format(time.RFC3339Nano)
		if !strings.HasSuffix(action, suffix) {
			return false
		}
		action = strings.TrimSuffix(action, suffix)
		if h.Kind == "issue" {
			action = "ticket." + action
		} else {
			action = "comment." + action
		}
	}
	if h.Kind == "issue" && h.CommentID == "" {
		switch action {
		case "ticket.created":
			return i.CreatedAt.Equal(h.OccurredAt)
		case "ticket.updated":
			return true
		case "ticket.closed":
			return i.Closed || i.UpdatedAt.After(h.OccurredAt)
		case "ticket.reopened":
			return !i.Closed || i.UpdatedAt.After(h.OccurredAt)
		}
	}
	if h.Kind == "comment" && h.CommentID != "" {
		for _, m := range i.Messages {
			if m.ID == h.CommentID {
				return action == "comment.created" && m.CreatedAt.Equal(h.OccurredAt) || action == "comment.updated" && !m.UpdatedAt.Before(h.OccurredAt)
			}
		}
		return provider == "jira" && action == "comment.deleted"
	}
	return false
}
