// Package retention serves the dedicated management listener only.
package retention

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
)

// Grants is a trusted file, reloaded per request and after taking the route lock.
// Each entry authorizes one client certificate or the local scheduler, never both.
type Grants string
type grant struct {
	Route       string `json:"routeId"`
	Actor       string `json:"actorId"`
	Fingerprint string `json:"certSHA256"`
	Scheduled   bool   `json:"scheduled"`
}

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var fingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)
var validKey = regexp.MustCompile(`^[!-~]{1,128}$`)

func (g Grants) load() ([]grant, error) {
	b, err := os.ReadFile(string(g))
	if err != nil {
		return nil, err
	}
	var grants []grant
	if err = json.Unmarshal(b, &grants); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, v := range grants {
		k := v.Route + "/" + v.Fingerprint
		if seen[k] || !uuid.MatchString(v.Route) || !uuid.MatchString(v.Actor) ||
			(v.Scheduled && v.Fingerprint != "") || (!v.Scheduled && !fingerprint.MatchString(v.Fingerprint)) {
			return nil, errors.New("invalid retention grants")
		}
		seen[k] = true
	}
	return grants, nil
}
func (g Grants) Validate() error { _, err := g.load(); return err }

func (g Grants) permits(v grant) bool {
	list, err := g.load()
	if err != nil {
		return false
	}
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

var errorCode = map[int]string{400: "bad_request", 401: "unauthenticated", 403: "denied", 404: "hidden", 409: "conflict", 412: "stale", 413: "too_large", 422: "invalid", 428: "precondition_required", 503: "unavailable"}
var strongTag = regexp.MustCompile(`^"[^"\s]+"$`)

func Register(m *http.ServeMux, pool *pgxpool.Pool, g Grants) {
	const path = "/ops/v1/routes/{routeId}/retention"
	for pattern, action := range map[string]string{
		"GET " + path:               "read",
		"PUT " + path + "/policy":   "policy",
		"PUT " + path + "/hold":     "hold",
		"POST " + path + "/preview": "preview",
		"POST " + path + "/execute": "execute",
	} {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			send := func(status int) {
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(map[string]string{"code": errorCode[status], "message": http.StatusText(status), "requestId": platform.NewID().String()})
			}
			if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
				send(401)
				return
			}
			chain := r.TLS.VerifiedChains[0]
			valid := func() bool {
				now := time.Now()
				for _, cert := range chain {
					if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
						return false
					}
				}
				return len(chain) > 0
			}
			if !valid() {
				send(401)
				return
			}
			pin := fmt.Sprintf("%x", hash(string(chain[0].Raw)))
			list, err := g.load()
			if err != nil {
				send(503)
				return
			}
			q := request{action: action, route: r.PathValue("routeId")}
			var selected grant
			for _, v := range list {
				if v.Route == q.route && v.Fingerprint == pin {
					selected = v
					q.actor = v.Actor
				}
			}
			if q.actor == "" {
				send(403)
				return
			}
			if action != "read" {
				if status := q.parse(r); status != 0 {
					send(status)
					return
				}
			}
			ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			result, err := run(ctx, pool, q, func() bool { return valid() && g.permits(selected) })
			switch err {
			case nil:
				if view, ok := result.(state); ok {
					w.Header().Set("ETag", view.tag)
					result = view.body
				} else {
					w.WriteHeader(http.StatusAccepted)
				}
				json.NewEncoder(w).Encode(result)
			case stale:
				send(412)
			case missing:
				send(404)
			case denied:
				send(403)
			case conflict:
				send(409)
			default:
				send(503)
			}
		})
	}
}

func (q *request) parse(r *http.Request) int {
	q.Match = r.Header.Get("If-Match")
	if len(r.Header.Values("If-Match")) == 0 {
		return 428
	}
	if len(r.Header.Values("If-Match")) != 1 || !strongTag.MatchString(q.Match) {
		return 400
	}
	q.key = r.Header.Get("Idempotency-Key")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Idempotency-Key")) != 1 || !validKey.MatchString(q.key) {
		return 400
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil {
		return 400
	}
	if len(b) > 4096 {
		return 413
	}
	if !json.Valid(b) {
		return 400
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, _ := d.Token(); t != json.Delim('{') {
		return 400
	}
	var before string
	fields := map[string]map[string]any{
		"policy":  {"days": &q.Days, "enabled": &q.Enabled},
		"hold":    {"resourceId": &q.ResourceID, "held": &q.Held},
		"preview": {"before": &before},
		"execute": {"previewId": &q.PreviewID},
	}[q.action]
	for d.More() {
		name, _ := d.Token()
		key, ok := name.(string)
		var raw json.RawMessage
		if !ok || fields[key] == nil || d.Decode(&raw) != nil || string(raw) == "null" || json.Unmarshal(raw, fields[key]) != nil {
			return 400
		}
		delete(fields, key)
	}
	switch q.action {
	case "policy":
		if q.Days >= 1 && q.Days <= 3650 {
			return 0
		}
	case "hold":
		if uuid.MatchString(q.ResourceID) && q.Held != nil {
			return 0
		}
	case "preview":
		if t, err := time.Parse(time.RFC3339Nano, before); err == nil {
			q.Before = t.UTC()
			return 0
		}
	case "execute":
		if uuid.MatchString(q.PreviewID) {
			return 0
		}
	}
	return 422
}

// Schedule starts no work until the first tick. Each route also needs an enabled policy.
func Schedule(ctx context.Context, pool *pgxpool.Pool, g Grants) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := g.sweep(ctx, pool); err != nil {
				log.Print("receiver retention sweep failed")
			}
		}
	}
}
func (g Grants) sweep(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := g.load()
	if err != nil {
		return err
	}
	var failures error
	for _, v := range list {
		if !v.Scheduled {
			continue
		}
		scope, cancel := context.WithTimeout(ctx, time.Minute)
		_, err = run(scope, pool, request{route: v.Route, actor: v.Actor, action: "scheduled"}, func() bool { return g.permits(v) })
		cancel()
		failures = errors.Join(failures, err)
	}
	return failures
}
