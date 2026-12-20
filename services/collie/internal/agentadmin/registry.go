package agentadmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"
)

var namePattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$")
var protocols = map[string]string{"chat_completions": "llm", "responses": "llm", "bridge": "bridge", "mcp": "mcp", "a2a_1.0": "corgi"}

type registration struct {
	Grant, Protocol, Role, Provider, Name string
	Revision, Concurrency                 int32
	Capabilities                          []string
}

func (v registration) validate() bool {
	if !valid(v.Provider) || v.Revision < 1 || !slices.Contains([]string{"pm", "rd", "reviewer", "qa"}, v.Role) {
		return false
	}
	for i, c := range v.Capabilities {
		if slices.Contains(v.Capabilities[:i], c) {
			return false
		}
		switch c {
		case "text", "image", "structured", "read", "search", "command", "test":
		case "modify", "commit", "mr":
			if v.Role != "rd" {
				return false
			}
		default:
			return false
		}
	}
	return slices.Contains(v.Capabilities, "text") && (v.Role == "pm" || slices.Contains(v.Capabilities, "read"))
}

func (s *request) create(r *http.Request) error {
	var v registration
	fields := map[string]object{
		"provider": {"grantId": &v.Grant, "protocol": &v.Protocol},
		"define":   {"providerId": &v.Provider, "role": &v.Role, "instructionRevision": &v.Revision, "capabilities": &v.Capabilities},
		"pair":     {"instanceName": &v.Name, "concurrency": &v.Concurrency},
	}
	if e := decode(r, fields[s.action]); e != nil {
		return e
	}
	if s.action == "pair" && s.match == "" {
		return problem(428)
	}
	key := "agent." + s.action + "." + digest(s.target+"\x00"+s.key)
	data, _ := json.Marshal(v)
	fingerprint := digest(string(data) + "\x00" + s.match)
	if _, e := s.Exec(s.Context, "select pg_advisory_xact_lock(hashtextextended($1,0))", s.ws+key); e != nil {
		return e
	}
	var previous string
	e := s.row(`select request_digest,result from operation_receipts where actor_ref=$1 and operation_key=$2`, s.actor.UserID, key).Scan(&previous, &s.result)
	if e == nil {
		if previous != fingerprint {
			return problem(409)
		}
		return nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	resource := id()
	var code string
	switch s.action {
	case "provider":
		kind := protocols[v.Protocol]
		if kind == "" || !valid(v.Grant) {
			return problem(422)
		}
		source := map[string]string{"llm": "managed", "corgi": "corgi", "bridge": "external", "mcp": "external"}[kind]
		e = s.row(`insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,endpoint_mode,enabled,config)
 select $1,g.organization_id,g.workspace_id,g.id,$2,$3,true,'{}'
 from connection_grants g join connections c on c.id=g.connection_id
 where g.id=$4 and g.revoked_at is null and 'invoke'=any(g.actions) and c.enabled and c.kind=$5
 and (c.kind in ('bridge','mcp') or c.secret_id is not null) for share of g,c returning id::text`, resource, source, v.Protocol, v.Grant, kind).Scan(&resource)
	case "define":
		if !v.validate() {
			return problem(422)
		}
		e = s.row(`insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id)
 select $1,p.organization_id,p.workspace_id,p.id,i.role,$2,1,g.resource_ref,$3,'{}',i.id
 from ai_providers p join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id
 join instructions i on i.workspace_id=p.workspace_id and i.role=$4 and i.version=$5
 where p.id=$6 and p.enabled and g.revoked_at is null and 'invoke'=any(g.actions) and c.enabled
 and ((p.kind='external' and c.kind in ('mcp','bridge') and c.kind=p.endpoint_mode)
 or (c.secret_id is not null and ((p.kind='managed' and c.kind='llm' and p.endpoint_mode in ('responses','chat_completions'))
 or (p.kind='corgi' and c.kind='corgi' and p.endpoint_mode='a2a_1.0'))))
 for share of p,g,c returning id::text`, resource, v.Role+"-"+resource, v.Capabilities, v.Role, v.Revision, v.Provider).Scan(&resource)
	case "pair":
		if !namePattern.MatchString(v.Name) || v.Concurrency < 1 {
			return problem(422)
		}
		code, e = s.issue(resource, v)
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return problem(422)
	}
	if e != nil {
		return e
	}
	s.result = object{"resourceId": resource}
	_, e = s.Exec(s.Context, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),'recorded',$10)`, id(), s.org, s.ws, s.actor.UserID, key, "agent."+s.action, resource, fingerprint, s.match, s.result)
	if e != nil {
		return e
	}
	if code != "" {
		s.result["code"] = code
	}
	return s.audit(s.actor.UserID, resource)
}
func (s *request) audit(actor, resource string) error {
	_, e := s.Exec(s.Context, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 values($1,$2,$3,$4,$5,$6,$7,'success')`, id(), s.org, s.ws, actor, "agent."+s.action, resource, id())
	return e
}

const definitions = `select d.id,d.provider_id as "providerId",d.role,d.capabilities,i.version as "instructionRevision"
 from agent_definitions d join instructions i on i.id=d.instruction_id`
const instances = `select id,definition_id as "definitionId",name as "instanceName",max_parallel as concurrency,
 case when revoked_at is not null then 'revoked' when credential_hash is not null then 'paired'
 when exists(select from pairing_codes p where p.instance_id=a.id and used_at is null and expires_at>clock_timestamp()) then 'pending' else 'expired' end as state,
 row_version as version,last_seen_at as "lastSeenAt" from agent_instances a`

func (s *request) read() error {
	switch s.action {
	case "list":
		s.result = object{}
		for key, q := range map[string]string{"providers": `select id,grant_id as "grantId",kind,endpoint_mode as protocol,enabled from ai_providers`, "definitions": definitions, "instances": instances} {
			var items []object
			if e := s.row("select coalesce(jsonb_agg(x order by id),'[]') from (" + q + ") x").Scan(&items); e != nil {
				return e
			}
			s.result[key] = items
		}
		return nil
	case "definition":
		s.etag = definitionTag(s.target)
		return s.row("select to_jsonb(x) from ("+definitions+") x where id=$1", s.target).Scan(&s.result)
	default:
		var version int64
		if e := s.row("select to_jsonb(x),version from ("+instances+") x where id=$1", s.target).Scan(&s.result, &version); e != nil {
			return e
		}
		s.etag = instanceTag(s.target, version, s.result["state"].(string))
		return nil
	}
}
func definitionTag(target string) string { return fmt.Sprintf("%q", target) }
func instanceTag(target string, version int64, state string) string {
	return fmt.Sprintf("%q", fmt.Sprintf("%s-%d-%s", target, version, state))
}
