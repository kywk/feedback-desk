// Package receiver joins direct notifications and outbound DMZ pulls at intake.
package receiver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"unicode/utf8"

	"collie/internal/intake"
	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var digits = regexp.MustCompile("^[1-9][0-9]*$")

func valid(event string, h native.Hint) bool {
	return strings.TrimSpace(event) != "" && utf8.RuneCountInString(event) <= 256 && digits.MatchString(h.ExternalID) && !h.OccurredAt.IsZero() && strings.TrimSpace(h.ChangeRef) != "" && (h.Kind == "comment" && digits.MatchString(h.CommentID) || h.Kind == "issue" && h.CommentID == "")
}
func access(ctx context.Context, s intake.Sync, ext string) (b source.Binding, err error) {
	err = s.Within(ctx, func(tx pgx.Tx) error {
		var e error
		b, e = s.Access(ctx, tx, s.Binding, ext, "webhook")
		return e
	})
	return
}

// Fence the gap between Resolve and Receive's first observation. Receive
// itself checks again between its observation and final transaction.
type reader struct {
	native.Adapter
	s intake.Sync
	b source.Binding
}

func (r reader) Read(ctx context.Context, ref source.Reference) (source.Snapshot, error) {
	b, e := access(ctx, r.s, ref.ExternalID)
	if e != nil {
		return source.Snapshot{}, e
	}
	if ref != r.b.Reference || !reflect.DeepEqual(b, r.b) {
		return source.Snapshot{}, intake.Conflict
	}
	return r.Adapter.Read(ctx, ref)
}
func (r reader) MatchesQuery(ctx context.Context, b source.Binding, s source.Snapshot, q string) (bool, error) {
	m, ok := r.Adapter.(intake.QueryMatcher)
	if !ok || !reflect.DeepEqual(b, r.b) {
		return false, source.Hidden
	}
	return m.MatchesQuery(ctx, b, s, q)
}

func Accept(ctx context.Context, s intake.Sync, a native.Adapter, event string, h native.Hint) (intake.Result, error) {
	return accept(ctx, s, a, event, h, nil)
}
func accept(ctx context.Context, s intake.Sync, a native.Adapter, event string, h native.Hint, route *native.Route) (intake.Result, error) {
	var zero intake.Result
	if !valid(event, h) || a == nil || a.Kind() != "jira" && a.Kind() != "gitlab" {
		return zero, intake.ErrInvalid
	}
	b, e := access(ctx, s, h.ExternalID)
	if e != nil {
		return zero, e
	}
	if b.Kind != a.Kind() || route != nil && (route.Project != b.Project || route.Endpoint != b.Endpoint) {
		return zero, source.Hidden
	}
	raw, authorized, e := a.Resolve(ctx, b, event, h)
	if e != nil {
		return zero, e
	}
	c, e := intake.Notification(raw, s.Binding)
	if e != nil {
		return zero, e
	}
	if c.EventID != event || c.TicketID != h.ExternalID || c.Kind != "analysis.requested" && c.CommentID != h.CommentID || c.Kind == "analysis.requested" && (!authorized || h.Kind != "comment") {
		return zero, intake.ErrInvalid
	}
	s.Reader = reader{a, s, b}
	res, e := s.Receive(ctx, intake.Push, c, authorized)
	if e == nil || ctx.Err() != nil || errors.Is(e, intake.Conflict) || errors.Is(e, source.Hidden) || errors.Is(e, intake.ErrDenied) {
		return res, e
	}
	res, e = s.Lookup(ctx, intake.Push, c)
	if errors.Is(e, pgx.ErrNoRows) {
		return s.Receive(ctx, intake.Push, c, authorized)
	}
	return res, e
}

// Direct mounts a single trusted route. The caller supplies current configuration.
func Direct(s intake.Sync, a native.Adapter, route native.Route) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		fail := func(status int, code string) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]string{"code": code, "requestId": uuid.NewString(), "message": "無法處理"})
		}
		if r.TLS == nil || r.Method != "POST" || !single(r.Header) {
			fail(400, "invalid_request")
			return
		}
		if a == nil || route.Provider != a.Kind() || route.Binding != s.Binding || route.VerifySecretRef == "" || r.URL.Path != "/webhooks/"+route.Provider+"/"+s.Binding {
			fail(404, "not_found")
			return
		}
		raw, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if len(raw) > limit {
			fail(413, "payload_too_large")
			return
		}
		if e != nil || !unique(raw) {
			fail(400, "invalid_request")
			return
		}
		event, h, e := a.Verify(r.Context(), route, r.Header, raw)
		if e != nil {
			fail(401, "unauthenticated")
			return
		}
		res, e := accept(r.Context(), s, a, event, h, &route)
		switch {
		case errors.Is(e, intake.Conflict):
			fail(409, "conflict")
		case errors.Is(e, intake.ErrInvalid):
			fail(422, "invalid_event")
		case errors.Is(e, source.Hidden), errors.Is(e, intake.ErrDenied):
			fail(404, "not_found")
		case e != nil || uuid.Validate(res.Receipt) != nil:
			w.Header().Set("Retry-After", "1")
			fail(503, "unavailable")
		default:
			w.WriteHeader(202)
			json.NewEncoder(w).Encode(map[string]string{"operationId": res.Receipt, "resourceId": res.Receipt, "state": "recorded"})
		}
	})
}
