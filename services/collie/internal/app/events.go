package app

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"collie/internal/intake"
	"collie/internal/workflow"
)

// Authenticate resolves an adapter credential to a preconfigured flow.
// The path is only a consistency check, never a source of permissions.
type Authenticate func(*http.Request) (workflow.Flow, error)

// Events exposes the v1 route only when explicitly wired with authentication.
func Events(authenticate Authenticate) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/connections/{connectionId}/events", func(w http.ResponseWriter, r *http.Request) {
		if authenticate == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f, err := authenticate(r)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.Rules.Connection.ID != r.PathValue("connectionId") {
			slog.WarnContext(r.Context(), "event connection denied")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		e, err := intake.DecodeEvent(raw)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		id, err := f.Ingest(r.Context(), e)
		switch {
		case errors.Is(err, workflow.ErrConflict):
			w.WriteHeader(http.StatusConflict)
		case errors.Is(err, intake.ErrDenied):
			slog.WarnContext(r.Context(), "event scope denied")
			w.WriteHeader(http.StatusForbidden)
		case errors.Is(err, intake.ErrInvalid):
			w.WriteHeader(http.StatusBadRequest)
		case err != nil:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(map[string]string{"receipt_id": id})
		}
	})
	return mux
}
