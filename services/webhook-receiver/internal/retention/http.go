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
				json.NewEncoder(w).Encode(map[string]string{"code": http.StatusText(status)})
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
			if action != "read" && !q.parse(r) {
				send(400)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
			defer cancel()
			result, err := run(ctx, pool, q, func() bool { return valid() && g.permits(selected) })
			switch err {
			case nil:
				json.NewEncoder(w).Encode(result)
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

func (q *request) parse(r *http.Request) bool {
	q.key = r.Header.Get("Idempotency-Key")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Idempotency-Key")) != 1 || !validKey.MatchString(q.key) {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(b) > 4096 || !json.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, _ := d.Token(); t != json.Delim('{') {
		return false
	}
	var category string
	fields := map[string]any{"category": &category, "days": &q.Days, "enabled": &q.Enabled, "caseId": &q.CaseID, "held": &q.Held, "previewId": &q.PreviewID}
	n := 0
	for d.More() {
		name, _ := d.Token()
		k, ok := name.(string)
		if !ok || fields[k] == nil || d.Decode(fields[k]) != nil {
			return false
		}
		delete(fields, k)
		n++
	}
	switch q.action {
	case "policy":
		return n == 3 && category == "webhook" && q.Days >= 1 && q.Days <= 3650 && q.Enabled != nil
	case "hold":
		return n == 2 && uuid.MatchString(q.CaseID) && q.Held != nil
	case "preview":
		return n == 0
	case "execute":
		return n == 1 && q.PreviewID != ""
	}
	return false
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
