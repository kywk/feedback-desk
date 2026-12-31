package api

import (
	"time"

	"airedale/internal/analytics"
)

func registerReporting(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/reports", "readReport", readReport)
	add("GET /api/v1/workspaces/{workspaceId}/audit", "readAudit", readAudit)
}

func (q *request) reportWindow() (time.Time, time.Time) {
	from, err := time.Parse(time.RFC3339, q.query.Get("from"))
	require(err == nil, 400)
	until, err := time.Parse(time.RFC3339, q.query.Get("until"))
	require(err == nil && from.Before(until), 400)
	return from, until
}

func readReport(q *request) {
	q.authenticate()
	q.enter()
	require(q.team(), 403)
	q.actor = q.member
	var zone string
	check(q.row("SELECT time_zone FROM workspaces WHERE id=$1", q.ws).Scan(&zone))
	loc, err := time.LoadLocation(zone)
	require(err == nil && zone != "" && zone != "Local", 503)
	from, until := q.reportWindow()
	from, until = from.In(loc), until.In(loc)
	allowed := q.reportTickets()
	events := q.reportEvents(allowed, until)
	q.output = object{"from": from, "until": until, "timeZone": zone, "metrics": analytics.Replay(events, from, until)}
	if q.query.Get("includeSdlc") == "true" {
		q.output["sdlc"] = q.sdlcReport(allowed, events, from, until)
	}
}
