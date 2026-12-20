package resolutionapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"collie/internal/cases"
	"collie/internal/platform"
	"collie/internal/verification"
)

var (
	identifier = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	digest     = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	utc        = regexp.MustCompile("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}([.][0-9]+)?Z$")
)

func unique(items []string, valid func(string) bool) bool {
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item] || !valid(item) {
			return false
		}
		seen[item] = true
	}
	return len(items) > 0
}

// R9 only admits strings, string lists and one nested manual object.
// Decode exact names before assignment to avoid case folding and duplicate keys.
func parse(d *json.Decoder, nested bool) object {
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil
	}
	out := object{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || out[name] != nil {
			return nil
		}
		switch name {
		case "manual":
			if nested {
				return nil
			}
			m := parse(d, true)
			if m == nil {
				return nil
			}
			out[name] = m
		case "steps", "coverage":
			var list []string
			if d.Decode(&list) != nil || !unique(list, func(v string) bool { return strings.TrimSpace(v) != "" }) {
				return nil
			}
			out[name] = list
		default:
			var v string
			if d.Decode(&v) != nil || strings.TrimSpace(v) == "" {
				return nil
			}
			out[name] = v
		}
	}
	if t, err = d.Token(); err != nil || t != json.Delim('}') {
		return nil
	}
	return out
}
func (o object) str(k string) string { v, _ := o[k].(string); return v }
func (o object) fields(names ...string) bool {
	for _, k := range names {
		if o[k] == nil {
			return false
		}
	}
	return len(o) == len(names)
}

func (c Config) submit(ctx context.Context, s platform.Scope, op string, w cases.Write, r *http.Request) (verification.Receipt, error) {
	var empty verification.Receipt
	const bad = problem("invalid_request")
	const limit = 1 << 20
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		return empty, bad
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(b) > limit || !utf8.Valid(b) {
		return empty, bad
	}
	d := json.NewDecoder(bytes.NewReader(b))
	o := parse(d, false)
	if _, err = d.Token(); o == nil || err != io.EOF {
		return empty, bad
	}
	if op == "case-links" {
		link := cases.Link{Write: w, Action: o.str("action"), Title: o.str("title"), CaseID: o.str("caseId")}
		switch link.Action {
		case "create":
			if !o.fields("action", "title") {
				return empty, bad
			}
		case "confirm", "release":
			if !o.fields("action", "caseId") || !identifier.MatchString(link.CaseID) {
				return empty, bad
			}
		default:
			return empty, bad
		}
		if a, ok := ctx.Value(accessKey{}).(access); ok && link.Action == "confirm" {
			ctx, err = c.observeRelated(ctx, a, link.CaseID)
			if err != nil {
				return empty, err
			}
		}
		return c.Cases.Link(ctx, s, link)
	}
	plan, env := o.str("planId"), o.str("environmentId")
	if !identifier.MatchString(plan) || !identifier.MatchString(env) {
		return empty, bad
	}
	if op == "invitations" {
		if !o.fields("planId", "environmentId", "evidenceDigest", "summary", "version", "steps") || !digest.MatchString(o.str("evidenceDigest")) {
			return empty, bad
		}
		return c.Cases.Invite(ctx, s, cases.Invitation{
			Write: w, PlanID: plan, EnvironmentID: env,
			EvidenceDigest: o.str("evidenceDigest"), Summary: o.str("summary"),
			Version: o.str("version"), Steps: o["steps"].([]string),
		})
	}
	cmd := verification.Command{
		TicketID: w.TicketID, IfMatch: w.IfMatch, IdempotencyKey: w.IdempotencyKey,
		PlanID: plan, EnvironmentID: env, Mode: o.str("mode"),
	}
	switch cmd.Mode {
	case "inspect", "whippet":
		if !o.fields("planId", "environmentId", "mode") {
			return empty, bad
		}
	case "manual":
		m, _ := o["manual"].(object)
		if !o.fields("planId", "environmentId", "mode", "manual") || !m.fields("deploymentDigest", "executedAt", "coverage", "proofId", "result") {
			return empty, bad
		}
		at, err := time.Parse(time.RFC3339Nano, m.str("executedAt"))
		if err != nil || !utc.MatchString(m.str("executedAt")) || !identifier.MatchString(m.str("proofId")) || !digest.MatchString(m.str("deploymentDigest")) || !slices.Contains([]string{"passed", "failed", "inconclusive"}, m.str("result")) {
			return empty, bad
		}
		cmd.Manual = &verification.Manual{
			DeploymentDigest: m.str("deploymentDigest"), ExecutedAt: at,
			Evidence: verification.Evidence{ProofID: m.str("proofId"), Result: m.str("result"), Coverage: m["coverage"].([]string)},
		}
	default:
		return empty, bad
	}
	return c.Verification.Verify(ctx, s, cmd)
}
