package api

import (
	"encoding/json"
	"net/http"
)

func registerCapabilities(add routes) {
	add("GET /api/client-capabilities", "readClientCapabilities", readClientCapabilities)
}

// Public discovery needs neither a session nor a database transaction.
func capabilitiesHandler(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		q := &request{}
		fn(q)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(q.output)
	}
}

func readClientCapabilities(q *request) {
	methods := []string{"local"}
	if _, ok := configuredOIDC(); ok {
		methods = append(methods, "oidc")
	}
	features := []string{"receiptLookup.v1", "thread.v1", "followUp.v1", "events.v1", "artifacts.v1", "feedback.v1", "review.v1"}
	if _, ok := configuredDesktopIssuer(); ok {
		features = append(features, "desktopGrant.v1")
	}
	q.output = object{
		"protocolMajor":        2,
		"loginMethods":         methods,
		"features":             features,
		"minimumClientVersion": "1.0.0",
	}
}
