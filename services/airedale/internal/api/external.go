package api

import (
	"errors"
	"time"

	"airedale/internal/externalaccount"
	"github.com/jackc/pgx/v5"
)

func registerExternalAccounts(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/external-accounts", "bindExternalAccount", externalAccounts)
	add("GET /api/v1/workspaces/{workspaceId}/external-accounts", "listExternalAccounts", externalAccounts)
	add("GET /api/v1/workspaces/{workspaceId}/external-accounts/{accountId}", "readExternalAccount", externalAccounts)
	add("DELETE /api/v1/workspaces/{workspaceId}/external-accounts/{accountId}", "unbindExternalAccount", externalAccounts)
}

func externalAccounts(q *request) {
	q.authenticate()
	q.enter()
	q.actor = q.member
	switch q.op {
	case "bindExternalAccount":
		q.bindExternalAccount()
	case "listExternalAccounts":
		q.listExternalAccounts()
	case "readExternalAccount":
		account, cid := q.ownExternalAccount(q.r.PathValue("accountId"))
		require(q.externalInstance(cid) == account["instanceKey"], 404)
		q.output = account
		q.tag(q.session, account)
	case "unbindExternalAccount":
		q.unbindExternalAccount(q.r.PathValue("accountId"))
	}
}

func (q *request) externalInstance(cid string) string {
	grant, err := externalaccount.Resolve(q.ctx, q.tx, q.org, q.ws, cid)
	if errors.Is(err, pgx.ErrNoRows) {
		return ""
	}
	check(err)
	return grant.InstanceKey
}

const externalView = `SELECT jsonb_build_object('accountId',id,'userId',$4::text,'instanceKey',instance_key,
 'externalUserId',external_user_id,'verifiedAt',verified_at),connection_id
 FROM external_accounts WHERE organization_id=$1 AND workspace_id=$2 AND member_id=$3
 AND verified_at IS NOT NULL AND revoked_at IS NULL`

func (q *request) ownExternalAccount(aid string) (object, string) {
	var account object
	var cid string
	check(q.row(externalView+" AND id=$5 FOR SHARE", q.org, q.ws, q.member, q.user, aid).Scan(&account, &cid))
	return account, cid
}

func (q *request) listExternalAccounts() {
	cursor := q.cursor()
	instances := map[string]string{}
	var items []object
	for len(items) <= q.limit {
		rows, err := q.tx.Query(q.ctx, externalView+" AND id::text>$5 ORDER BY id LIMIT $6 FOR SHARE", q.org, q.ws, q.member, q.user, cursor, q.limit+1)
		check(err)
		type entry struct {
			Account    object
			Connection string
		}
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entry])
		check(err)
		for _, a := range batch {
			cursor = a.Account["accountId"].(string)
			if _, ok := instances[a.Connection]; !ok {
				instances[a.Connection] = q.externalInstance(a.Connection)
			}
			if instances[a.Connection] == a.Account["instanceKey"] {
				items = append(items, a.Account)
			}
		}
		if len(batch) <= q.limit {
			break
		}
	}
	q.page(items, "accountId")
}

func (q *request) bindExternalAccount() {
	fields(q.input, "connectionId externalUserId proof", "")
	cid := connectionID(q.input["connectionId"])
	externalID := q.input["externalUserId"].(string)
	instance := q.externalInstance(cid)
	require(instance != "", 404)
	issued, ok := externalaccount.Verify(q.org, q.ws, q.user, cid, instance, externalID, q.input["proof"].(string), time.Now())
	require(ok, 422)
	if q.replay(q.ws) {
		account, bound := q.ownExternalAccount(q.output["accountId"].(string))
		require(bound == cid && account["instanceKey"] == instance && account["externalUserId"] == externalID, 404)
		q.output = account
		return
	}
	aid := id()
	// enter holds the workspace write lock. Even a different operation key
	// cannot reuse a previously signed identity after unbinding.
	result, err := q.tx.Exec(q.ctx, `INSERT INTO external_accounts
 (organization_id,workspace_id,id,member_id,connection_id,instance_key,external_user_id,verified_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,clock_timestamp()
 WHERE NOT EXISTS(SELECT FROM external_accounts WHERE organization_id=$1 AND workspace_id=$2
 AND instance_key=$6 AND external_user_id=$7 AND revoked_at >= $8)`, q.org, q.ws, aid, q.member, cid, instance, externalID, issued)
	check(err)
	require(result.RowsAffected() == 1, 422)
	q.output, _ = q.ownExternalAccount(aid)
	q.finish(false)
}

func (q *request) externalAccountReceipt(action, target string) {
	require(action == "unbindExternalAccount" && q.kind == "session" && q.output["resourceId"] == target, 404)
	var revoked bool
	check(q.row(`SELECT revoked_at IS NOT NULL FROM external_accounts
 WHERE organization_id=$1 AND workspace_id=$2 AND member_id=$3 AND id=$4 FOR SHARE`, q.org, q.ws, q.member, target).Scan(&revoked))
	require(revoked, 404)
}

func (q *request) unbindExternalAccount(aid string) {
	// A member can still revoke their own link after source access is lost.
	if q.replay(aid) {
		q.externalAccountReceipt(q.op, aid)
		return
	}
	account, _ := q.ownExternalAccount(aid)
	q.tag(q.session, account)
	q.precondition()
	q.exec(`UPDATE external_accounts SET revoked_at=clock_timestamp()
 WHERE organization_id=$1 AND workspace_id=$2 AND member_id=$3 AND id=$4 AND revoked_at IS NULL`, q.org, q.ws, q.member, aid)
	q.record(aid)
	q.finish(false)
}
