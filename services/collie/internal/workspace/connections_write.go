package workspace

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"collie/internal/ticket"
	"github.com/jackc/pgx/v5"
)

func (s *connectionRequest) change(method string) (object, error) {
	action := "createConnection"
	switch {
	case s.probe:
		action = "probeConnection"
	case method == "PUT":
		action = "updateConnection"
	case method == "DELETE":
		action = "revokeConnectionGrant"
	case s.ws != "":
		action = "grantConnection"
	}
	op := uuid()
	trace := op
	fingerprint := digest(s.fields, s.assigned, s.enabled, s.match)
	if method == "POST" {
		// authorize holds the organization write lock through lookup and recording.
		trace = digest(s.actor.UserID, s.org, s.ws, action, s.id, s.key)
		var stored, target string
		e := s.row(`select target_ref,after_digest from audit_logs where actor_ref=$1 and action=$2 and trace_id=$3
 and workspace_id is not distinct from nullif($4,'')::uuid`, s.actor.UserID, action, trace, s.ws).Scan(&target, &stored)
		if e == nil {
			if stored != fingerprint {
				return nil, problem("idempotency_conflict")
			}
			s.id = target
			data, _, e := s.fetch()
			return data, e
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
	}
	var old object
	if s.id != "" {
		data, tag, e := s.fetch()
		if e != nil {
			return nil, e
		}
		if tag != s.match {
			return nil, problem("stale_version")
		}
		old = data
	} else {
		s.id = uuid()
	}
	outcome := "recorded"
	var instance any
	var err error
	switch action {
	case "createConnection", "updateConnection":
		err = s.saveConnection(old)
	case "probeConnection":
		endpoint := old["endpoint"].(string)
		if !approvedConnection(endpoint) {
			return nil, problem("endpoint_denied")
		}
		if old["enabled"] != true {
			return nil, conflict
		}
		if s.probeOutcome == "" {
			s.probeURL = endpoint
			s.probeAI = old["checks"] != nil
			return nil, nil
		}
		instance = digest(s.org, old["kind"], endpoint)
		outcome = s.probeOutcome
		health := "unhealthy"
		if outcome == "healthy" {
			health = "healthy"
		}
		err = s.exec("update connections set health=$2,checked_at=clock_timestamp() where id=$1", s.id, health)
	case "grantConnection":
		err = s.grant()
	case "revokeConnectionGrant":
		if old["revokedAt"] != nil {
			return nil, conflict
		}
		err = s.invalidate(old["connectionId"].(string), s.id)
	}
	if err != nil {
		return nil, err
	}
	if err = s.scope(s.org, s.ws); err != nil {
		return nil, err
	}
	receipt := object{"operationId": op, "resourceId": s.id, "state": "recorded"}
	if s.ws != "" {
		if method == "POST" {
			receipt["mode"] = s.fields["mode"]
		}
		err = s.exec(`insert into operation_receipts(id,created_at,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,clock_timestamp(),$2,$3,$4,$5,$6,$7,$8,nullif($9,''),'recorded',$10)`, op, s.org, s.ws, s.actor.UserID, trace, action, s.id, fingerprint, s.match, receipt)
		if err != nil {
			return nil, err
		}
	}
	err = s.exec(`insert into audit_logs(id,created_at,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,before_digest,after_digest,outcome)
 values($1,clock_timestamp(),$2,nullif($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10)`, op, s.org, s.ws, s.actor.UserID, action, s.id, trace, instance, fingerprint, outcome)
	if err != nil {
		return nil, err
	}
	if method == "DELETE" {
		return receipt, nil
	}
	data, _, err := s.fetch()
	return data, err
}

func (s *connectionRequest) saveConnection(old object) error {
	f := s.fields
	scheme := f["authScheme"]
	if old != nil && scheme == "" {
		scheme, _ = old["authScheme"].(string)
	}
	if old != nil && (old["kind"] == "a2a") != (scheme != "") {
		return badInput
	}
	schemeChanged := old != nil && scheme != "" && scheme != old["authScheme"]
	// Removing approval must not prevent administrators from disabling a site.
	disabling := !schemeChanged && old != nil && !s.enabled && old["endpoint"] == f["endpoint"] && old["secretRef"] == f["secretRef"]
	if !disabling && !approvedConnection(f["endpoint"]) {
		return problem("endpoint_denied")
	}
	if old == nil {
		ws := f["privateWorkspaceId"]
		if ws != "" {
			var ok bool
			if e := s.row("select true from workspaces where id=$1 and state='active' for share", ws).Scan(&ok); e != nil {
				return e
			}
			if e := s.scope(s.org, ws); e != nil {
				return e
			}
		}
		// The composite FK validates the secret without granting read access.
		return s.exec(`insert into connections(id,organization_id,kind,name,endpoint,instance_key,secret_id,private_workspace_id,enabled,health,auth_scheme)
 values($1,$2,$3,$4,$5,$6,$7,nullif($8,'')::uuid,true,'unknown',nullif($9,''))`, s.id, s.org, f["kind"], f["name"], f["endpoint"], digest(s.org, f["kind"], f["endpoint"]), f["secretRef"], ws, scheme)
	}
	changed := schemeChanged || old["endpoint"] != f["endpoint"] || old["secretRef"] != f["secretRef"] || old["enabled"] != s.enabled
	// Lock workspaces before the connection, in the same order as review.
	var ids []string
	if changed {
		var err error
		ids, err = s.ids("select id::text from workspaces where ($1::uuid is null or id=$1) order by id for update", old["privateWorkspaceId"])
		if err != nil {
			return err
		}
	}
	if e := s.exec(`update connections set name=$2,endpoint=$3,instance_key=$4,secret_id=$5,enabled=$6,auth_scheme=nullif($8,''),
 health=case when $7 then 'unknown' else health end,checked_at=case when $7 then null else checked_at end where id=$1`, s.id, f["name"], f["endpoint"], digest(s.org, old["kind"], f["endpoint"]), f["secretRef"], s.enabled, changed, scheme); e != nil {
		return e
	}
	for _, ws := range ids {
		if e := s.scope(s.org, ws); e != nil {
			return e
		}
		if e := s.invalidate(s.id, ""); e != nil {
			return e
		}
	}
	return nil
}

func (s *connectionRequest) grant() error {
	f := s.fields
	var enabled bool
	var endpoint, kind string
	if e := s.row("select enabled,endpoint,kind from connections where id=$1 and secret_id is not null for share", f["connectionId"]).Scan(&enabled, &endpoint, &kind); e != nil {
		return e
	}
	for _, a := range s.assigned {
		switch a {
		case "create_subproject":
			if kind != "corgi" {
				return badInput
			}
		case "discover", "cancel":
			if kind != "corgi" && kind != "a2a" && kind != "llm" && kind != "mcp" && kind != "bridge" {
				return badInput
			}
		}
	}
	if !enabled {
		return conflict
	}
	if !approvedConnection(endpoint) {
		return problem("endpoint_denied")
	}
	e := s.row(`insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions)
 values($1,$2,$3,$4,$5,$6)
 on conflict(organization_id,workspace_id,connection_id,resource_ref) do update
 set actions=excluded.actions,revoked_at=null where connection_grants.revoked_at is not null returning id::text`, s.id, s.org, s.ws, f["connectionId"], f["resourceRef"], s.assigned).Scan(&s.id)
	if errors.Is(e, pgx.ErrNoRows) {
		return problem("already_bound")
	}
	return e
}

// Keep the binding disabled even if the unique resource is granted again.
// Writers holding the previous epoch cannot resume on reauthorization.
func (s *connectionRequest) invalidate(connection, grant string) error {
	// Regrant reuses the grant ID. Fence the whole plan while the workspace
	// lock still excludes approvals and target checks.
	versions, err := s.ids(`with revoked as (
 update connection_grants set revoked_at=clock_timestamp()
 where connection_id=$1 and ($2::text='' or id::text=$2) and revoked_at is null returning id), stale as (
 update ai_catalogs set state='stale' where provider_id in
 (select id from ai_providers where grant_id in (select id from revoked))
 ), disabled as (
 update source_bindings set enabled_at=null,writer_epoch=writer_epoch+1 where grant_id in (select id from revoked))
 select distinct w.version_id::text
 from revoked g join repositories r on r.grant_id=g.id
 join repair_targets t on t.repo_id=r.id join repair_plans p on p.id=t.plan_id
 join workflow_runs w on w.id=p.run_id
 where w.state not in ('cancelled','completed','failed') order by 1`, connection, grant)
	if err != nil {
		return err
	}
	for _, version := range versions {
		if err := ticket.StopAnalysis(s.ctx, s.tx, version, "repository_grant_revoked"); err != nil {
			return err
		}
	}
	return nil
}

func probeEndpoint(ctx context.Context, endpoint string, transport http.RoundTripper) string {
	if !approvedConnection(endpoint) {
		return "denied"
	}
	client := http.Client{Transport: transport, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, http.MethodHead, endpoint, nil)
	if e != nil {
		return "denied"
	}
	resp, e := client.Do(req)
	if e != nil {
		if errors.Is(e, problem("endpoint_denied")) {
			return "denied"
		}
		var n net.Error
		if errors.As(e, &n) && n.Timeout() {
			return "timeout"
		}
		return "unavailable"
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return "healthy"
	case resp.StatusCode == 401:
		return "unauthorized"
	case resp.StatusCode == 403 || resp.StatusCode >= 300 && resp.StatusCode < 400:
		return "denied"
	default:
		return "unavailable"
	}
}
