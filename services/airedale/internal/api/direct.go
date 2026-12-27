package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"airedale/internal/platform"
	"airedale/internal/secrets"
	"airedale/internal/sourcesync"
	"airedale/internal/tracker"
)

// WithDirect keeps provider authentication separate from user sessions.
func WithDirect(next http.Handler, db platform.Database, vault *secrets.Vault) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", next)
	for _, provider := range []string{"jira", "gitlab"} {
		mux.HandleFunc("POST /webhooks/"+provider+"/{connectionId}", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			rid, err := receiveDirect(r, db, vault, provider)
			if err != nil {
				status := statusOf(err)
				switch {
				case errors.Is(err, sourcesync.ErrSignature):
					status = 401
				case errors.Is(err, sourcesync.ErrPayload):
					status = 400
				case errors.Is(err, sourcesync.ErrEvent):
					status = 422
				case errors.Is(err, tracker.ErrDenied):
					status = 403
				case errors.Is(err, tracker.ErrConflict):
					status = 409
				}
				if status == 503 {
					w.Header().Set("Retry-After", "1")
				}
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(object{"code": errorCodes[status], "message": http.StatusText(status), "requestId": id()})
				return
			}
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(object{"operationId": rid, "resourceId": rid, "state": "recorded"})
		})
	}
	return mux
}

func receiveDirect(r *http.Request, db platform.Database, vault *secrets.Vault, provider string) (string, error) {
	binding := r.PathValue("connectionId")
	if r.TLS == nil || r.URL.RawQuery != "" || r.URL.ForceQuery || !uuid7.MatchString(binding) {
		return "", problem(400)
	}
	for _, key := range []string{"X-Hub-Signature", "X-Atlassian-Webhook-Identifier", "X-Gitlab-Token", "X-Gitlab-Event", "X-Gitlab-Event-UUID"} {
		if v := r.Header.Values(key); len(v) > 1 || len(v) == 1 && (strings.TrimSpace(v[0]) == "" || strings.Contains(v[0], ",")) {
			return "", problem(400)
		}
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return "", problem(400)
	}
	if len(raw) > limit {
		return "", problem(413)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	return sourcesync.Direct(ctx, db, vault, strings.ToLower(binding), provider, r.Header, raw)
}
