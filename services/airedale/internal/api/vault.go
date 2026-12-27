package api

import (
	"errors"
	"strings"

	"airedale/internal/secrets"
)

func registerVault(add routes) {
	add("GET /api/v1/organizations/{organizationId}/secrets", "listSecrets", secretEndpoint)
	add("POST /api/v1/organizations/{organizationId}/secrets", "createSecret", secretEndpoint)
	add("GET /api/v1/organizations/{organizationId}/secrets/{secretId}", "readSecret", secretEndpoint)
	add("POST /api/v1/organizations/{organizationId}/secrets/{secretId}/rotate", "rotateSecret", secretEndpoint)
	add("GET /api/v1/master-key", "readMasterKey", masterEndpoint)
	add("POST /api/v1/master-key/rotate", "rotateMasterKey", masterEndpoint)
}

const secretMetadata = `SELECT jsonb_strip_nulls(jsonb_build_object('secretId',id,'provider',provider,
 'keyVersion',key_version,'rotatedAt',rotated_at)) FROM vault_secrets WHERE organization_id=$1`

func secretEndpoint(q *request) {
	q.authenticate()
	q.orgAdmin()
	require(q.vault.HasKey("v1"), 503)
	sid := q.r.PathValue("secretId")
	switch q.op {
	case "listSecrets":
		after := "00000000-0000-0000-0000-000000000000"
		if cursor := q.query.Get("cursor"); cursor != "" {
			after, _, _ = strings.Cut(cursor, ".")
			require(uuid7.MatchString(after) && cursor == q.vault.Cursor(q.org, q.user, after), 400)
		}
		items := collect[object](q, secretMetadata+" AND id>$2 ORDER BY id LIMIT $3", q.org, after, q.limit+1)
		q.page(items, "secretId")
		if last, ok := q.output["nextCursor"].(string); ok {
			q.output["nextCursor"] = q.vault.Cursor(q.org, q.user, last)
		}
		return
	case "readSecret":
		q.output = q.one(secretMetadata+" AND id=$2", q.org, sid)
		return
	}
	provider, _ := q.input["provider"].(string)
	field := "value"
	if provider == "external" {
		field = "secretRef"
	} else {
		require(provider == "builtin", 422)
	}
	value, ok := q.input[field].(string)
	require(ok && len(q.input) == 2, 422)
	target := q.org + "/" + sid
	q.secretProof = q.vault.Proof(q.user, q.op, target, q.key, provider, value)
	q.input = nil
	if q.onceGlobal(target) {
		return
	}
	version := id()
	if q.op == "rotateSecret" {
		old := q.one(secretMetadata+" AND id=$2 FOR UPDATE", q.org, sid)
		q.tag(old)
		q.precondition()
		require(old["provider"] == provider, 422)
		q.exec("UPDATE vault_secrets SET key_version=$3,rotated_at=clock_timestamp() WHERE organization_id=$1 AND id=$2", q.org, sid, version)
	} else {
		sid = id()
		q.exec("INSERT INTO vault_secrets(id,organization_id,provider,key_version) VALUES($1,$2,$3,$4)", sid, q.org, provider, version)
	}
	err := q.vault.Append(q.ctx, q.tx, q.org, sid, provider, version, value)
	require(!errors.Is(err, secrets.ErrInvalid), 422)
	check(err)
	q.output = q.one(secretMetadata+" AND id=$2", q.org, sid)
	q.saveGlobal(target, sid)
}

func masterEndpoint(q *request) {
	q.authenticate()
	require(q.platformAdmin, 403)
	require(q.vault.HasKey("v1"), 503)
	const target = "master-key"
	lock := ""
	if q.op == "rotateMasterKey" {
		fields(q.input, "targetVersion", "")
		if q.onceGlobal(target) {
			return
		}
		lock = " FOR UPDATE"
	}
	var version string
	var revision int64
	check(q.row("SELECT key_version,row_version FROM vault_master WHERE singleton"+lock).Scan(&version, &revision))
	require(q.vault.HasKey(version), 503)
	q.output = object{"keyVersion": version}
	q.tag(target, version, revision)
	if q.op == "readMasterKey" {
		return
	}
	q.precondition()
	next := q.input["targetVersion"].(string)
	require(next != version && q.vault.HasKey(next), 422)
	q.exec("UPDATE vault_master SET key_version=$1 WHERE singleton", next)
	q.output = object{"keyVersion": next}
	q.saveGlobal(target, next)
}
