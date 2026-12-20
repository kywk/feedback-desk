// Package resolutionapi adapts the four R9 operations to the fixed service ports.
package resolutionapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"collie/internal/cases"
	"collie/internal/identity"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Config struct {
	Pool         *pgxpool.Pool
	Reader       func(platform.Scope) source.Reader
	Cases        cases.Service
	Verification verification.Service
	// Classify maps service errors to R7 error codes. Unknown codes fail closed.
	Classify func(error) string
}

const prefix = "/api/v1/workspaces/{workspaceId}/tickets/{ticketId}/"

func Register(m *http.ServeMux, c Config) {
	if c.Pool == nil || c.Cases == nil || c.Verification == nil {
		panic("resolutionapi: pool and both services are required")
	}
	register(m, c, identity.Authenticate, c.authorize)
}

type authentication func(*http.Request, *pgxpool.Pool) (identity.Principal, error)
type authorization func(*http.Request, identity.Principal) (context.Context, platform.Scope, error)

func register(m *http.ServeMux, c Config, authenticate authentication, authorize authorization) {
	for _, op := range []string{"resolution", "case-links", "verifications", "invitations"} {
		method := "POST"
		if op == "resolution" {
			method = "GET"
		}
		m.HandleFunc(method+" "+prefix+op, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			p, err := authenticate(r, c.Pool)
			if err != nil {
				identity.WriteError(w, err)
				return
			}
			if p.Kind != "session" {
				fail(w, "forbidden")
				return
			}
			id := r.PathValue("ticketId")
			if !identifier.MatchString(id) || !identifier.MatchString(r.PathValue("workspaceId")) || r.URL.RawQuery != "" {
				fail(w, "invalid_request")
				return
			}
			ctx, s, err := authorize(r, p)
			if err != nil {
				fail(w, c.code(err))
				return
			}
			if op == "resolution" {
				if r.ContentLength != 0 {
					fail(w, "invalid_request")
					return
				}
				v, err := c.Cases.Read(ctx, s, id)
				if err != nil {
					fail(w, c.code(err))
					return
				}
				body, ok := projection(v)
				if !ok || v.TicketID != id || !source.StrongETag(v.ETag) {
					fail(w, "unavailable")
					return
				}
				w.Header().Set("ETag", v.ETag)
				json.NewEncoder(w).Encode(body)
				return
			}
			tags, keys := r.Header.Values("If-Match"), r.Header.Values("Idempotency-Key")
			if len(tags) == 0 {
				fail(w, "precondition_required")
				return
			}
			if len(tags) != 1 || !source.StrongETag(tags[0]) || len(keys) != 1 || strings.TrimSpace(keys[0]) == "" {
				fail(w, "invalid_request")
				return
			}
			write := cases.Write{TicketID: id, IfMatch: tags[0], IdempotencyKey: keys[0]}
			receipt, err := c.submit(ctx, s, op, write, r)
			if err != nil {
				fail(w, c.code(err))
				return
			}
			if receipt.ResourceID != id || !identifier.MatchString(receipt.OperationID) || !slices.Contains([]string{"accepted", "recorded", "reconciling"}, receipt.State) {
				fail(w, "unavailable")
				return
			}
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(object{"operationId": receipt.OperationID, "resourceId": id, "state": receipt.State})
		})
	}
}

type problem string

func (p problem) Error() string { return string(p) }

var statuses = map[string]int{
	"invalid_request":       400,
	"unauthorized":          401,
	"forbidden":             403,
	"not_found":             404,
	"conflict":              409,
	"idempotency_conflict":  409,
	"stale_version":         412,
	"invalid_input":         422,
	"precondition_required": 428,
	"rate_limited":          429,
	"unavailable":           503,
}

func (c Config) code(err error) string {
	var p problem
	switch {
	case errors.As(err, &p):
		return string(p)
	case errors.Is(err, source.Hidden), errors.Is(err, pgx.ErrNoRows):
		return "not_found"
	case c.Classify != nil:
		return c.Classify(err)
	}
	return "unavailable"
}
func fail(w http.ResponseWriter, code string) {
	if statuses[code] == 0 {
		code = "unavailable"
	}
	status := statuses[code]
	if status == 429 || status == 503 {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(object{"code": code, "message": http.StatusText(status), "requestId": uuid.Must(uuid.NewV7()).String()})
}

type object map[string]any

func projection(v cases.Resolution) (object, bool) {
	links, checks := []object{}, []object{}
	for _, l := range v.Cases {
		if !identifier.MatchString(l.CaseID) || !unique(l.TicketIDs, identifier.MatchString) {
			return nil, false
		}
		links = append(links, object{"caseId": l.CaseID, "ticketIds": l.TicketIDs})
	}
	for _, x := range v.Checks {
		if !identifier.MatchString(x.PlanID) || !identifier.MatchString(x.EnvironmentID) || !slices.Contains([]string{"blocked", "deployed", "verifying", "failed", "inconclusive", "passed"}, x.State) {
			return nil, false
		}
		check := object{"planId": x.PlanID, "environmentId": x.EnvironmentID, "state": x.State}
		if x.DeploymentDigest != "" {
			if !digest.MatchString(x.DeploymentDigest) {
				return nil, false
			}
			check["deploymentDigest"] = x.DeploymentDigest
		}
		if x.State == "passed" {
			if x.DeploymentDigest == "" || !digest.MatchString(x.EvidenceDigest) {
				return nil, false
			}
			check["evidenceDigest"] = x.EvidenceDigest
		}
		checks = append(checks, check)
	}
	return object{"ticketId": v.TicketID, "cases": links, "checks": checks}, true
}
