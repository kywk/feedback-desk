package app

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"collie/internal/agents"
	"collie/internal/evidence"
	"collie/internal/queue"
)

// AgentResults is private and opt-in, like Events. Mount one trusted
// project binding per endpoint. Never select a credential from the body.
func AgentResults(runtime *agents.Runtime, bearer string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/corgi/results", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if runtime == nil || bearer == "" || strings.ContainsAny(bearer, " \r\n\t") || len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+bearer)) != 1 {
			slog.WarnContext(r.Context(), "agent callback authentication denied")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		receipt, created, err := runtime.Callback(r.Context(), raw)
		switch {
		case errors.Is(err, agents.ErrInvalid):
			w.WriteHeader(http.StatusBadRequest)
		case errors.Is(err, agents.ErrDenied), errors.Is(err, evidence.ErrDenied), errors.Is(err, queue.ErrFenced):
			w.WriteHeader(http.StatusForbidden)
		case errors.Is(err, evidence.ErrConflict):
			w.WriteHeader(http.StatusConflict)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Header().Set("Content-Type", "application/json")
			if created {
				w.WriteHeader(http.StatusCreated)
			}
			json.NewEncoder(w).Encode(receipt)
		}
	})
	return mux
}
