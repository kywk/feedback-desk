package api

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func registerHub(add routes) {
	add("GET /api/v1/organizations/{organizationId}/me/overview", "readOverview", hub)
	add("GET /api/v1/organizations/{organizationId}/me/favorites", "readFavorites", hub)
	add("PUT /api/v1/organizations/{organizationId}/me/favorites", "replaceFavorites", hub)
	add("POST /api/v1/organizations/{organizationId}/me/favorites/receipt-lookup", "lookupFavoritesReceipt", hub)
}

type hubGrant struct {
	Workspace, Member string
	Roles             []string
	Revision          int64
	AccessStamp       string
}

func hub(q *request) {
	q.authenticate()
	q.org = q.r.PathValue("organizationId")
	require(q.selectedOrg != "" && q.selectedWS != "", 403)
	require(q.org == q.selectedOrg, 404)
	om, _ := q.orgAccess()
	require(om != "", 404)
	var version int64
	var asOf time.Time
	check(q.row(`SELECT o.row_version,now() FROM organization_members o JOIN credentials c ON c.user_id=o.user_id
 WHERE o.id=$1 AND c.id=$2 AND c.created_at>=o.updated_at`, om, q.session).Scan(&version, &asOf))
	grants := q.hubGrants(om)
	scope := hash(q.org, q.user, om, version, grants)
	if q.op == "lookupFavoritesReceipt" {
		fields(q.input, "operation target idempotencyKey", "")
		key := q.input["idempotencyKey"].(string)
		require(q.input["operation"] == "replaceFavorites" && q.input["target"] == "me/favorites" && operationKey.MatchString(key), 400)
		check(q.row(`SELECT result FROM identity_receipts WHERE actor_ref=$1 AND action='replaceFavorites' AND target_ref=$2 AND operation_key=$3`, q.user, q.org, hash(q.user, "replaceFavorites", q.org, key)).Scan(&q.output))
		return
	}
	ids := collect[string](q, "SELECT workspace_id FROM workspace_favorites WHERE organization_member_id=$1 ORDER BY position", om)
	if q.op == "readOverview" {
		q.overview(asOf, grants, ids, scope)
		return
	}
	var revision int64
	check(q.row("SELECT coalesce((SELECT revision FROM favorite_sets WHERE organization_member_id=$1),0)", om).Scan(&revision))
	q.tag("favorites", scope, revision, ids)
	if q.op == "readFavorites" {
		q.output = object{"workspaceIds": ids}
		return
	}
	q.replaceFavorites(om, grants)
}

func (q *request) replaceFavorites(om string, grants []hubGrant) {
	fields(q.input, "workspaceIds", "")
	raw := q.input["workspaceIds"].([]string)
	require(len(raw) <= 1000, 400)
	allowed := map[string]bool{}
	for _, g := range grants {
		allowed[g.Workspace] = true
	}
	ordered := []string{}
	seen := map[string]bool{}
	for _, ws := range raw {
		ws = strings.ToLower(ws)
		require(uuid7.MatchString(ws), 400)
		require(allowed[ws], 404)
		if !seen[ws] {
			ordered = append(ordered, ws)
			seen[ws] = true
		}
	}
	if q.onceGlobal(q.org) {
		return
	}
	q.precondition()
	q.exec(`INSERT INTO favorite_sets(organization_id,organization_member_id) VALUES($1,$2)
 ON CONFLICT (organization_id,organization_member_id) DO UPDATE SET revision=favorite_sets.revision+1`, q.org, om)
	q.exec("DELETE FROM workspace_favorites WHERE organization_member_id=$1", om)
	q.exec(`INSERT INTO workspace_favorites(organization_id,organization_member_id,workspace_id,position)
 SELECT $1,$2,ws,pos FROM unnest($3::uuid[]) WITH ORDINALITY AS x(ws,pos)`, q.org, om, ordered)
	q.output = object{"receiptId": q.receipt, "operation": q.op, "target": "me/favorites", "status": "committed"}
	q.saveGlobal(q.org, q.org)
}

// Enumerate under the organization lock. A session issued before a grant
// change must be rotated before the collection can be read or replaced.
func (q request) hubGrants(om string) []hubGrant {
	grants := []hubGrant{}
	workspaces := collect[string](&q, `SELECT w.workspace_id FROM public.auth_workspaces() w
 JOIN auth_assignment_index a USING (organization_id,workspace_id)
 WHERE w.organization_id=$1 AND a.member_id=$2 AND a.state='active' ORDER BY w.workspace_id`, q.org, om)
	for _, ws := range workspaces {
		q.ws = ws
		q.scope(q.user)
		g := hubGrant{Workspace: ws}
		var fresh bool
		err := q.row(`SELECT w.id,w.row_version,ARRAY(SELECT role FROM member_roles WHERE member_id=w.id ORDER BY role),
 c.created_at>=w.updated_at AND c.expires_at>clock_timestamp(),
 CASE WHEN $3 AND EXISTS(SELECT FROM member_roles WHERE member_id=w.id AND role IN ('developer','reviewer','viewer'))
 THEN jsonb_build_array(
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM source_bindings),
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM repositories),
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM external_accounts WHERE member_id=w.id),
 (SELECT jsonb_agg(ARRAY[g.id::text,g.row_version::text,k.row_version::text] ORDER BY g.id)
  FROM connection_grants g JOIN connections k ON k.id=g.connection_id))::text ELSE '' END
 FROM workspace_members w JOIN workspaces p ON p.id=w.workspace_id
 JOIN organization_members o ON o.id=w.member_id JOIN credentials c ON c.user_id=o.user_id
 WHERE w.member_id=$1 AND c.id=$2 AND p.state='active' AND w.state='active' AND o.state='active'
 FOR SHARE OF p,w`, om, q.session, q.op == "readOverview").Scan(&g.Member, &g.Revision, &g.Roles, &fresh, &g.AccessStamp)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		check(err)
		require(fresh, 404)
		if len(g.Roles) > 0 {
			grants = append(grants, g)
		}
	}
	q.ws = ""
	q.scope(q.user)
	return grants
}

// Only expose the summary fields, never the full board or its action list.
func overviewItem(card object) object {
	current := card["current"].(object)
	visit := current["visit"].(object)
	return object{"workspaceId": card["workspaceId"], "ticketId": card["ticket"].(object)["ticketId"],
		"workItemId": current["workItemId"], "visitId": visit["visitId"], "displayKey": card["displayKey"],
		"title": card["title"], "nodeId": visit["nodeId"], "nodeName": card["nodeName"], "state": card["state"],
		"priority": card["priority"], "responsibility": card["responsibility"], "nextStep": card["nextStep"]}
}

// Only the current session can resume this range. The comparison key is
// private, and any change to the access snapshot or filters invalidates it.
func (q *request) pageKey(scope string, last object) object {
	token := q.query.Get("cursor")
	if last == nil && token == "" {
		return nil
	}
	key := sha256.Sum256([]byte(hash(q.op, q.session, q.secret)))
	block, err := aes.NewCipher(key[:])
	check(err)
	box, err := cipher.NewGCMWithRandomNonce(block)
	check(err)
	aad := []byte(hash(scope, q.query.Get("kind"), q.query.Get("include"), q.limit))
	enc := base64.RawURLEncoding.Strict()
	if last != nil {
		data, err := json.Marshal(last)
		check(err)
		q.output["nextCursor"] = enc.EncodeToString(box.Seal(nil, nil, data, aad))
		return nil
	}
	require(len(token) <= 2048, 400)
	buf, err := enc.DecodeString(token)
	require(err == nil && enc.EncodeToString(buf) == token, 400)
	data, err := box.Open(nil, nil, buf, aad)
	require(err == nil, 400)
	var after object
	check(json.Unmarshal(data, &after))
	return after
}

func (q *request) overview(asOf time.Time, grants []hubGrant, ids []string, scope string) {
	after := q.pageKey(scope, nil)
	kind := q.query.Get("kind")
	spaces, top := []object{}, []object{}
	total, filtered := 0, 0
	var alerts []object
	incomplete := false
	for _, g := range grants {
		row := object{"workspaceId": g.Workspace, "favorite": slices.Contains(ids, g.Workspace)}
		spaces = append(spaces, row)
		zone := *q
		zone.ws, zone.member, zone.actor, zone.roles = g.Workspace, g.Member, g.Member, g.Roles
		if !zone.team() {
			continue
		}
		zone.scope(zone.user)
		b := zone.overviewBoard()
		if b.health != nil {
			if alerts == nil {
				alerts = []object{}
			}
			alerts = append(alerts, b.health.alerts...)
			incomplete = incomplete || b.health.incomplete
		}
		count := 0
		for _, column := range b.columns {
			kept := 0
			for _, card := range column["cards"].([]object) {
				count++
				if kind != "" && card["responsibility"].(object)["kind"] != kind {
					continue
				}
				filtered++
				if kept > q.limit || after != nil && compareResponsibility(card, after) <= 0 {
					continue
				}
				card["nodeName"] = column["name"]
				top = append(top, card)
				kept++
			}
		}
		row["pendingCount"] = count
		total += count
		slices.SortFunc(top, compareResponsibility)
		if len(top) > q.limit+1 {
			clear(top[q.limit+1:])
			top = top[:q.limit+1]
		}
	}
	q.scope(q.user)
	items := []object{}
	for _, card := range top[:min(len(top), q.limit)] {
		items = append(items, overviewItem(card))
	}
	q.output = object{"organizationId": q.org, "asOf": asOf, "workspaces": spaces, "total": total, "filteredTotal": filtered, "items": items}
	if alerts != nil {
		if incomplete {
			alerts = nil
		}
		q.output["alerts"] = alerts
	}
	if len(top) > q.limit {
		last := top[q.limit-1]
		q.pageKey(scope, object{"priority": last["priority"], "workspaceId": last["workspaceId"],
			"current":        object{"workItemId": last["current"].(object)["workItemId"]},
			"responsibility": object{"waitingSince": last["responsibility"].(object)["waitingSince"]}})
	}
	q.tag(scope, q.query, q.output)
}

func (q *request) overviewBoard() boardColumns {
	defer func() {
		if v := recover(); v != nil {
			if f, ok := v.(failure); ok && errors.Is(f.err, pgx.ErrNoRows) {
				require(false, 503)
			}
			panic(v)
		}
	}()
	return q.workspaceBoard("requires_me", "", true)
}
