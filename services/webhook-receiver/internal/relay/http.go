package relay

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
)

type failure struct {
	status int
	code   string
}

func (f failure) Error() string { return f.code }

var (
	operationKey = regexp.MustCompile(`^[!-~]{1,128}$`)
	strongTag    = regexp.MustCompile(`^"[^"\s]+"$`)
	bad          = failure{400, "bad_request"}
	unauth       = failure{401, "unauthenticated"}
	missing      = failure{404, "hidden"}
	conflict     = failure{409, "conflict"}
	lost         = failure{409, "lease_lost"}
	stale        = failure{412, "stale"}
	invalid      = failure{422, "invalid"}
	required     = failure{428, "precondition_required"}
)

func uuid(v string) bool { var u pgtype.UUID; return u.Scan(v) == nil && u.Valid && u.String() == v }

type server struct {
	pool      *pgxpool.Pool
	routes    map[string]Route
	lease     time.Duration
	operation string
}

func New(pool *pgxpool.Pool, routes []Route) (http.Handler, error) {
	s := server{pool: pool, routes: map[string]Route{}, lease: time.Minute}
	used := map[string]bool{}
	if pool == nil || len(routes) == 0 {
		return nil, bad
	}
	for _, r := range routes {
		u, e := url.Parse(r.Endpoint)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !uuid(r.Binding) || r.Provider != "jira" && r.Provider != "gitlab" || r.Project == "" || r.Consumer == "" || r.SecretRef == "" || s.routes[r.Binding].Binding != "" {
			return nil, bad
		}
		for _, v := range []string{r.Secret, r.PullToken, r.OpsToken} {
			if strings.TrimSpace(v) == "" || used[v] {
				return nil, bad
			}
			used[v] = true
		}
		s.routes[r.Binding] = r
	}
	mux := http.NewServeMux()
	// Each handler holds its operation and shares the immutable route map.
	add := func(pattern, operation string, handler server) {
		handler.operation = operation
		mux.Handle(pattern, &handler)
	}
	add("POST /webhooks/jira/{connectionId}", "receivejira", s)
	add("POST /webhooks/gitlab/{connectionId}", "receivegitlab", s)
	add("GET /api/v1/connections/{connectionId}/deliveries", "pullDeliveries", s)
	add("GET /api/v1/connections/{connectionId}/deliveries/{deliveryId}", "readDelivery", s)
	add("POST /api/v1/connections/{connectionId}/deliveries/{deliveryId}/ack", "ackDelivery", s)
	add("POST /api/v1/connections/{connectionId}/deliveries/{deliveryId}/quarantine", "quarantineDelivery", s)
	add("POST /api/v1/connections/{connectionId}/deliveries/{deliveryId}/replay", "replayDelivery", s)
	return mux, nil
}
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	x := &session{Context: r.Context(), Route: s.routes[r.PathValue("connectionId")], lease: s.lease}
	err := s.run(x, r)
	if err != nil {
		var f failure
		var p *pgconn.PgError
		if errors.As(err, &p) && p.Message == "lease_lost" {
			f = lost
		} else if !errors.As(err, &f) {
			f = failure{503, "unavailable"}
			w.Header().Set("Retry-After", "1")
		}
		w.WriteHeader(f.status)
		json.NewEncoder(w).Encode(map[string]string{"code": f.code, "message": "無法處理", "requestId": platform.NewID().String()})
		return
	}
	if x.tag != "" {
		w.Header().Set("ETag", x.tag)
	} else {
		w.WriteHeader(202)
	}
	json.NewEncoder(w).Encode(x.result)
}
func (s *server) run(x *session, r *http.Request) error {
	if r.TLS == nil || r.URL.RawQuery != "" || !single(r.Header) {
		return bad
	}
	if x.Binding == "" {
		return missing
	}
	key := r.PathValue("deliveryId")
	var provider, action string
	switch s.operation {
	case "receivejira", "receivegitlab":
		provider = strings.TrimPrefix(s.operation, "receive")
	case "ackDelivery", "quarantineDelivery", "replayDelivery":
		action = strings.TrimSuffix(s.operation, "Delivery")
	case "readDelivery", "pullDeliveries":
	default:
		return missing
	}
	if provider != "" {
		if provider != x.Provider {
			return missing
		}
	} else {
		if r.Method == "HEAD" || key != "" && !uuid(key) {
			return missing
		}
		token := x.PullToken
		if key != "" && action != "ack" {
			token = x.OpsToken
		}
		if !same("Bearer "+token, r.Header.Get("Authorization")) {
			return unauth
		}
		if action != "" {
			if !operationKey.MatchString(r.Header.Get("Idempotency-Key")) {
				return bad
			}
			if action != "ack" {
				match := r.Header.Get("If-Match")
				if match == "" {
					return required
				}
				if !strongTag.MatchString(match) {
					return bad
				}
			}
		}
	}
	var event, sum string
	var h hint
	var data map[string]string
	if r.Method == "POST" {
		raw, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if e != nil {
			return bad
		}
		if len(raw) > limit {
			return failure{413, "too_large"}
		}
		if provider != "" {
			event, h, e = x.verify(r.Header, raw)
			if e != nil {
				return e
			}
			sum = digest(raw)
		} else if !unique(raw) || json.Unmarshal(raw, &data) != nil {
			return bad
		}
	}
	var route pgtype.UUID
	err := s.pool.QueryRow(x.Context, `select id from routes where connection_ref=$1 and enabled and provider=$2 and verify_secret_ref=$3 and consumer_ref=$4`, x.Binding, x.Provider, x.SecretRef, x.Consumer).Scan(&route)
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}
	if err != nil {
		return err
	}
	return platform.WithRoute(x.Context, s.pool, route, func(tx pgx.Tx) error {
		x.Tx = tx
		if _, e := tx.Exec(x.Context, "select pg_advisory_xact_lock(hashtextextended($1,0))", x.Binding); e != nil {
			return e
		}
		var ok bool
		if e := x.row(`select exists(select from routes where id=$1 and enabled and connection_ref=$2 and provider=$3 and verify_secret_ref=$4 and consumer_ref=$5)`, route, x.Binding, x.Provider, x.SecretRef, x.Consumer).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return missing
		}
		switch {
		case provider != "":
			return x.record(event, h, sum)
		case key == "":
			return x.claim()
		case action == "":
			return x.status(key, "", "", "", "")
		default:
			return x.write(action, key, r.Header.Get("If-Match"), r.Header.Get("Idempotency-Key"), data)
		}
	})
}
