package api

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"airedale/internal/externalaccount"
	"airedale/internal/source"
	"airedale/internal/sourcesync"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

// Only the authorized snapshot lives for the request. Never retain the token.
type externalTicket struct {
	binding    source.Binding
	issue      tracker.Issue
	actor, tid string
	row        object
}

func (q *request) withExternalConfig(b source.Binding, use func(tracker.Config) error) error {
	if q.vault == nil || q.member == "" || q.kind == "service" || q.kind == "inspection" {
		return tracker.ErrDenied
	}
	// Vault deliberately redacts callback errors. Preserve tracker outcomes
	// separately so a denial or stale write cannot become retryable.
	var outcome error
	err := externalaccount.WithToken(q.ctx, q.tx, q.vault, q.org, q.ws, q.member, b.Grant.ConnectionID, b.Grant.InstanceKey, func(actor string, token []byte) error {
		if actor == "" {
			return tracker.ErrDenied
		}
		cfg, err := tracker.NewConfig(q.org, b.Kind, b.Grant.Endpoint, b.ProjectRef, b.Config, token)
		if err != nil {
			return err
		}
		cfg.ActorID = actor
		outcome = use(cfg)
		return nil
	})
	if err != nil {
		return err
	}
	return outcome
}

func (q *request) lookupExternal(binding, ref string) (*externalTicket, error) {
	b, err := source.Resolve(q.ctx, q.tx, q.org, q.ws, binding)
	if err != nil {
		return nil, err
	}
	e := &externalTicket{binding: b}
	err = q.withExternalConfig(b, func(cfg tracker.Config) error {
		issue, err := tracker.Read(q.ctx, cfg, ref)
		if err != nil {
			return err
		}
		if issue.ID != ref || issue.Revision == "" || !q.team() && issue.ReporterID != cfg.ActorID {
			return tracker.ErrDenied
		}
		match, err := tracker.Matches(q.ctx, cfg, issue, b.Config)
		if err != nil {
			return err
		}
		if !match {
			return tracker.ErrDenied
		}
		e.issue, e.actor = issue, cfg.ActorID
		return nil
	})
	return e, err
}

// lookupExternals authorizes each binding once, then reads its issues live
// and concurrently. Denied or unavailable issues are left out, as in a single
// lookup. Results keep the order of rows.
func (q *request) lookupExternals(rows []object) []*externalTicket {
	refs := map[string][]string{}
	for _, r := range rows {
		b := r["binding"].(string)
		refs[b] = append(refs[b], r["ref"].(string))
	}
	found := map[[2]string]*externalTicket{}
	for id, list := range refs {
		b, err := source.Resolve(q.ctx, q.tx, q.org, q.ws, id)
		if err != nil {
			if q.op == "readOverview" && !errors.Is(err, pgx.ErrNoRows) {
				check(err)
			}
			continue
		}
		if q.op == "readOverview" {
			require(q.vault != nil, 503)
		}
		err = q.withExternalConfig(b, func(cfg tracker.Config) error {
			issues, err := tracker.ReadMatching(q.ctx, cfg, list, b.Config)
			for ref, issue := range issues {
				if q.team() || issue.ReporterID == cfg.ActorID {
					found[[2]string{id, ref}] = &externalTicket{binding: b, issue: issue, actor: cfg.ActorID}
				}
			}
			return err
		})
		if q.op == "readOverview" && err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, tracker.ErrDenied) {
			require(false, 503)
		}
	}
	var tickets []*externalTicket
	for _, r := range rows {
		if e := found[[2]string{r["binding"].(string), r["ref"].(string)}]; e != nil {
			e.tid, e.row = r["ticketId"].(string), r
			tickets = append(tickets, e)
		}
	}
	return tickets
}

func (q *request) canReadTicket(tid string) bool {
	_, ok := q.ticketAccess(tid)
	return ok
}

func (q *request) ticketAccess(tid string) (*externalTicket, bool) {
	var binding, ref, kind string
	err := q.row(`SELECT s.binding_id,s.external_id,s.kind FROM tickets t JOIN source_refs s ON t.source_ref_id=s.id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled
 LEFT JOIN reports r ON s.report_id=r.id
 WHERE t.id=$1 AND ((s.kind='native' AND r.id=t.id AND r.deleted_at IS NULL AND ($2 OR r.reporter_ref=$3))
 OR (s.kind<>'native' AND NOT s.external_deleted)) FOR SHARE OF b`, tid, q.team(), q.actor).Scan(&binding, &ref, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false
	}
	check(err)
	if kind == "native" {
		return nil, true
	}
	e, err := q.lookupExternal(binding, ref)
	if err != nil {
		return nil, false
	}
	e.tid = tid
	return e, true
}

func (q *request) acceptExternal() {
	require(q.op == "createTicket" && q.rpcID == nil && q.member != "", 403)
	fields(q.input, "connectionId externalId sourceRevision", "")
	binding := strings.ToLower(q.input["connectionId"].(string))
	require(uuid7.MatchString(binding), 400)
	e, err := q.lookupExternal(binding, q.input["externalId"].(string))
	require(err == nil, 404)
	require(q.editor() || q.admin() || e.issue.ReporterID == e.actor, 403)
	if q.replay(q.ws) {
		return
	}
	require(e.issue.Revision == q.input["sourceRevision"], 409)
	tid, err := sourcesync.Apply(q.ctx, q.tx, q.org, q.ws, e.binding, e.issue)
	check(err)
	require(tid != "", 409)
	q.record(tid)
	q.finish(false)
}

func (e *externalTicket) commentAllowed(q *request) bool {
	var cfg struct{ Permissions struct{ Level string } }
	if json.Unmarshal(e.binding.Config, &cfg) != nil || !slices.Contains([]string{"comment", "update", "transition"}, cfg.Permissions.Level) || !slices.Contains(e.binding.Grant.Actions, "comment") {
		return false
	}
	teamWriter := q.editor() || q.kind == "session" && slices.Contains(q.roles, "reviewer")
	reporter := !q.team() && slices.Contains(q.roles, "reporter") && e.actor == e.issue.ReporterID
	canWrite := q.kind == "session" || slices.Contains(q.scopes, "tickets:write")
	return canWrite && (teamWriter || reporter) && !e.issue.Closed && e.row["blocked"] == false &&
		e.row["control"] == "active" && e.row["saved"] == e.issue.Revision
}
