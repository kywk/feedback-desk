package ticket

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"collie/internal/identity"
	"collie/internal/queue"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AnalysisAccess is valid only inside the authorized transaction.
type AnalysisAccess struct {
	Tx                                          pgx.Tx
	Org, Workspace, User, Ticket, Input, Source string
	Builtin                                     bool
}

func AnalysisError(code int) error { return status(code) }

// AnalysisHandler shares ticket's credential recheck, workspace lock, RLS and live source check.
func AnalysisHandler(p *pgxpool.Pool, c Config, next func(*http.Request, AnalysisAccess) (any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		a, err := identity.Authenticate(r, p)
		if err != nil {
			identity.WriteError(w, err)
			return
		}
		s := request{Context: r.Context(), Config: c, r: r, user: a.UserID, ws: strings.ToLower(r.PathValue("workspaceId")), tid: strings.ToLower(r.PathValue("ticketId")), write: r.Method == "PUT", action: "readAnalysis"}
		if !valid(s.ws) || s.tid != "" && !valid(s.tid) || r.URL.RawQuery != "" {
			failure(w, bad)
			return
		}
		tx, err := p.Begin(s)
		if err != nil {
			failure(w, err)
			return
		}
		defer tx.Rollback(s)
		s.pool = p
		s.tx = tx
		if err = s.authorize(a); err != nil {
			failure(w, err)
			return
		}
		if s.tid == "" {
			if !s.manage {
				failure(w, denied)
				return
			}
			if s.write {
				tags := r.Header.Values("If-Match")
				if len(tags) == 0 {
					failure(w, status(428))
					return
				}
				if len(tags) != 1 || !strong.MatchString(tags[0]) {
					failure(w, bad)
					return
				}
			}
		} else {
			var allowed bool
			err = s.row(`select exists(select from member_roles m join users u on u.id=$2 where m.member_id=$1 and u.kind='human' and m.role in ('admin','developer','reviewer'))`, s.member, s.user).Scan(&allowed)
			if err != nil {
				failure(w, err)
				return
			}
			if !allowed {
				failure(w, denied)
				return
			}
			if err = s.load(s.tid); err != nil {
				failure(w, err)
				return
			}
		}
		out, tag, err := next(r, AnalysisAccess{Tx: tx, Org: s.org, Workspace: s.ws, User: s.user, Ticket: s.tid, Input: str(s.detail, "inputRevision"), Source: str(s.detail, "sourceRevision"), Builtin: s.binding.kind == "builtin"})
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
		json.NewEncoder(w).Encode(out)
	}
}

// ReviewPort avoids a ticket -> analysis -> ticket dependency.
type ReviewPort interface {
	CanReview(context.Context, AnalysisAccess) bool
	Decide(context.Context, AnalysisAccess, ReviewRequest) error
}
type ReviewRequest struct{ Action, PlanID, PlanRevision, PolicyRevision, Reason string }

func (s *request) access() AnalysisAccess {
	return AnalysisAccess{Tx: s.tx, Org: s.org, Workspace: s.ws, User: s.user, Ticket: str(s.detail, "ticketId"), Input: str(s.detail, "inputRevision"), Source: str(s.detail, "sourceRevision"), Builtin: s.binding.kind == "builtin"}
}

// StopAnalysis makes a fenced approval resumable only via a new input.
func StopAnalysis(ctx context.Context, tx pgx.Tx, version, reason string) error {
	if _, err := tx.Exec(ctx, `update tickets t set phase='handoff',control='blocked' from ticket_versions v
 where v.id=$1 and v.ticket_id=t.id and v.revision=t.current_revision and t.control='active'
 and t.phase in ('approval','repair') and t.deleted_at is null and t.closed_at is null`, version); err != nil {
		return err
	}
	return queue.StopVersion(ctx, tx, version, reason)
}
