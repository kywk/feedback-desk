package ticket

import (
	"encoding/json"
	"net/http"
	"strings"

	"collie/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RepositoryHandler takes the same exclusive workspace lock for POST and PUT.
func RepositoryHandler(p *pgxpool.Pool, c Config, next func(*http.Request, AnalysisAccess) (any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		a, err := identity.Authenticate(r, p)
		if err != nil {
			identity.WriteError(w, err)
			return
		}
		s := request{Context: r.Context(), Config: c, r: r, user: a.UserID, ws: strings.ToLower(r.PathValue("workspaceId")), write: r.Method == "POST" || r.Method == "PUT"}
		if !valid(s.ws) || r.URL.RawQuery != "" {
			failure(w, bad)
			return
		}
		tx, err := p.Begin(s)
		if err != nil {
			failure(w, err)
			return
		}
		defer tx.Rollback(s)
		s.tx = tx
		if err = s.authorize(a); err != nil {
			failure(w, err)
			return
		}
		if !s.manage {
			failure(w, denied)
			return
		}
		if id := r.PathValue("repositoryId"); id != "" && !valid(id) {
			failure(w, bad)
			return
		}
		if s.write {
			name := "If-Match"
			if r.Method == "POST" {
				name = "Idempotency-Key"
			}
			v := r.Header.Values(name)
			if len(v) == 0 {
				failure(w, status(428))
				return
			}
			if len(v) != 1 || strings.TrimSpace(v[0]) == "" || name == "If-Match" && !strong.MatchString(v[0]) {
				failure(w, bad)
				return
			}
		}
		out, tag, err := next(r, AnalysisAccess{Tx: tx, Org: s.org, Workspace: s.ws, User: s.user})
		if err == nil {
			err = tx.Commit(s)
		}
		if err != nil {
			failure(w, err)
			return
		}
		if tag != "" {
			w.Header().Set("ETag", tag)
		}
		if r.Method == "POST" {
			w.WriteHeader(http.StatusCreated)
		}
		json.NewEncoder(w).Encode(out)
	}
}
