package api

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func directoryRead(op string) bool {
	switch op {
	case "readAccessMatrix", "listOrganizationGroups", "readOrganizationGroup", "lookupOrganizationGroupReceipt":
		return true
	}
	return false
}

func groupWrite(op string) bool {
	return op == "createOrganizationGroup" || op == "replaceOrganizationGroup" || op == "deleteOrganizationGroup"
}

// Recheck session freshness after acquiring the organization lock, including
// on replay. An administrator restored later must use a new credential.
func (q *request) directoryAdmin() string {
	require(q.selectedOrg != "", 403)
	require(q.r.PathValue("organizationId") == q.selectedOrg, 404)
	om := q.orgAdmin()
	var version string
	check(q.row(`SELECT concat_ws(':',o.id,o.row_version,u.row_version,g.row_version)
 FROM credentials c JOIN organization_members o ON o.user_id=c.user_id
 JOIN users u ON u.id=o.user_id JOIN organizations g ON g.id=o.organization_id
 WHERE c.id=$1 AND o.id=$2 AND c.created_at>=o.updated_at AND c.expires_at>clock_timestamp()
 AND c.revoked_at IS NULL AND u.kind='human' AND u.disabled_at IS NULL`, q.session, om).Scan(&version))
	return hash(q.user, q.session, q.org, version)
}

func directory(q *request) {
	q.authenticate()
	auth := q.directoryAdmin()
	group := q.r.PathValue("groupId")
	switch q.op {
	case "readAccessMatrix", "listOrganizationGroups":
		q.directoryPage(auth)
	case "readOrganizationGroup":
		q.output = q.groupView(auth, group)
	case "lookupOrganizationGroupReceipt":
		fields(q.input, "operation target idempotencyKey", "")
		op, key := q.input["operation"].(string), q.input["idempotencyKey"].(string)
		target := q.input["target"].(string)
		require(groupWrite(op) && operationKey.MatchString(key), 400)
		if op == "createOrganizationGroup" {
			require(target == "groups", 400)
		} else {
			require(uuid7.MatchString(target), 400)
			target = strings.ToLower(target)
		}
		ref := hash(q.org, target)
		q.output = q.one(`SELECT result FROM identity_receipts WHERE actor_ref=$1 AND action=$2
 AND target_ref=$3 AND operation_key=$4`, q.user, op, ref, hash(q.user, op, ref, key))
	default:
		require(groupWrite(q.op), 403)
		q.writeGroup(auth, group)
	}
}

func directoryIDs(ids []string, max int) {
	require(len(ids) <= max, 400)
	seen := make(map[string]bool, len(ids))
	for i, v := range ids {
		v = strings.ToLower(v)
		require(uuid7.MatchString(v) && !seen[v], 400)
		seen[v] = true
		ids[i] = v
	}
}

func (q *request) groupView(auth, group string) object {
	var view object
	var revision int64
	check(q.row(`SELECT jsonb_build_object('groupId',g.id,'name',g.name,'userIds',ARRAY(
 SELECT o.user_id FROM organization_group_members m JOIN organization_members o ON o.id=m.organization_member_id
 WHERE m.organization_id=g.organization_id AND m.group_id=g.id ORDER BY o.user_id)),g.row_version
 FROM organization_groups g WHERE g.id=$1`, group).Scan(&view, &revision))
	q.tag(auth, revision, view)
	return view
}

func (q *request) writeGroup(auth, group string) {
	create := q.op == "createOrganizationGroup"
	if create {
		group = "groups"
		require(len(q.r.Header.Values("If-Match")) == 0, 400)
	}
	ref := hash(q.org, group)
	var users []string
	var name string
	if q.op != "deleteOrganizationGroup" {
		fields(q.input, "name userIds", "")
		name = q.input["name"].(string)
		require(utf8.RuneCountInString(name) <= 128, 400)
		name = strings.TrimSpace(name)
		q.input["name"] = name
		users = q.input["userIds"].([]string)
		directoryIDs(users, 1000)
		slices.Sort(users)
	}
	if q.onceGlobal(ref) {
		return
	}
	change := object{"organizationId": q.org, "before": nil, "after": nil}
	if create {
		group = id()
		q.exec("INSERT INTO organization_groups(id,organization_id,name) VALUES($1,$2,$3)", group, q.org, name)
	} else {
		change["before"] = q.groupView(auth, group)
		q.precondition()
	}
	if q.op == "deleteOrganizationGroup" {
		q.exec("DELETE FROM organization_groups WHERE id=$1", group)
	} else {
		if !create {
			q.exec("UPDATE organization_groups SET name=$2 WHERE id=$1", group, name)
			q.exec("DELETE FROM organization_group_members WHERE group_id=$1", group)
		}
		result, err := q.tx.Exec(q.ctx, `INSERT INTO organization_group_members(organization_id,group_id,organization_member_id)
 SELECT o.organization_id,$2,o.id FROM organization_members o JOIN users u ON u.id=o.user_id
 WHERE o.organization_id=$1 AND o.state='active' AND u.disabled_at IS NULL AND u.kind='human'
 AND o.user_id=ANY($3::uuid[])`, q.org, group, users)
		check(err)
		require(result.RowsAffected() == int64(len(users)), 404)
		change["after"] = object{"groupId": group, "name": name, "userIds": users}
	}
	q.output = object{"operation": q.op, "receiptId": q.receipt, "target": group, "status": "committed"}
	q.saveGlobalChange(ref, group, change)
}

type matrixColumn struct {
	ID                              string
	Active, Manage                  bool
	WorkspaceVersion, MemberVersion int64
}

// Keep RLS scoped to one column per statement. Both passes use the same
// repeatable-read snapshot, with one pipeline per pass regardless of page size.
func (q *request) matrixBatch(columns []matrixColumn, queue func(*pgx.Batch, *matrixColumn)) {
	if len(columns) == 0 {
		return
	}
	const scope = "SELECT set_config('app.workspace_id',$1,true)"
	batch := &pgx.Batch{}
	for i := range columns {
		batch.Queue(scope, columns[i].ID)
		queue(batch, &columns[i])
	}
	batch.Queue(scope, "")
	check(q.tx.SendBatch(q.ctx, batch).Close())
}

func (q *request) directoryPage(auth string) {
	matrix := q.op == "readAccessMatrix"
	search := strings.TrimSpace(q.query.Get("search"))
	group := strings.ToLower(q.query.Get("groupId"))
	if group != "" {
		require(uuid7.MatchString(group), 400)
		require(q.exists("SELECT FROM organization_groups WHERE id=$1", group), 404)
	}
	ids := []string{}
	if raw := q.query.Get("workspaceIds"); raw != "" {
		ids = strings.Split(raw, ",")
		directoryIDs(ids, 20)
	}
	columns := make([]matrixColumn, len(ids))
	for i, v := range ids {
		columns[i].ID = v
	}
	q.matrixBatch(columns, func(batch *pgx.Batch, c *matrixColumn) {
		batch.Queue(`SELECT w.state='active',w.row_version,coalesce(m.row_version,0),
 w.state='active' AND m.state IS NOT DISTINCT FROM 'active' AND EXISTS(
 SELECT FROM member_roles r WHERE r.member_id=m.id AND r.role='workspace_admin')
 FROM workspaces w LEFT JOIN workspace_members m ON m.workspace_id=w.id AND m.member_id=(
 SELECT id FROM organization_members WHERE user_id=$1) WHERE w.id=$2`, q.user, c.ID).QueryRow(func(row pgx.Row) error {
			return row.Scan(&c.Active, &c.WorkspaceVersion, &c.MemberVersion, &c.Manage)
		})
	})
	scope := hash(auth, q.op, search, group, columns, q.limit)
	var after any
	if key := q.pageKey(scope, nil); key != nil {
		after = key["id"]
	}
	q.output = object{}
	var items []object
	if matrix {
		q.output["organizationId"] = q.org
		q.output["workspaceIds"] = ids
		items = collect[object](q, `SELECT jsonb_build_object('member',jsonb_build_object('userId',u.id,'displayName',u.display_name,
 'kind',u.kind,'role',o.role,'state',CASE WHEN u.disabled_at IS NULL AND o.state='active' THEN 'active' ELSE 'disabled' END),
 'groupIds',ARRAY(SELECT m.group_id FROM organization_group_members m
 WHERE m.organization_id=o.organization_id AND m.organization_member_id=o.id ORDER BY m.group_id))
 FROM organization_members o JOIN users u ON u.id=o.user_id
 WHERE o.organization_id=$1 AND ($2::uuid IS NULL OR o.user_id>$2)
 AND ($3='' OR strpos(lower(u.display_name),lower($3))>0 OR u.id::text=lower($3))
 AND ($4::text='' OR EXISTS(SELECT FROM organization_group_members m
 WHERE m.organization_id=o.organization_id AND m.group_id=nullif($4,'')::uuid AND m.organization_member_id=o.id))
 ORDER BY o.user_id LIMIT $5`, q.org, after, search, group, q.limit+1)
	} else {
		items = collect[object](q, `SELECT jsonb_build_object('groupId',g.id,'name',g.name,'memberCount',(
 SELECT count(*) FROM organization_group_members m WHERE m.organization_id=g.organization_id AND m.group_id=g.id))
 FROM organization_groups g WHERE g.organization_id=$1 AND ($2::uuid IS NULL OR g.id>$2)
 AND strpos(lower(g.name),lower($3))>0 ORDER BY g.id LIMIT $4`, q.org, after, search, q.limit+1)
	}
	if len(items) > q.limit {
		items = items[:q.limit]
		last := items[q.limit-1]
		key := last["groupId"]
		if matrix {
			key = last["member"].(object)["userId"]
		}
		q.pageKey(scope, object{"id": key})
	}
	if matrix {
		q.matrixCells(items, columns)
	}
	q.output["items"] = items
	q.tag(scope, q.output)
}

func (q *request) matrixCells(items []object, columns []matrixColumn) {
	if len(items) == 0 {
		return
	}
	users := make([]string, len(items))
	for i, item := range items {
		users[i] = item["member"].(object)["userId"].(string)
		item["cells"] = make([]object, 0, len(columns))
	}
	q.matrixBatch(columns, func(batch *pgx.Batch, c *matrixColumn) {
		batch.Queue(`SELECT o.user_id,coalesce(w.state,'none'),coalesce(array_agg(r.role ORDER BY r.role)
 FILTER (WHERE r.role IS NOT NULL),'{}')
 FROM organization_members o LEFT JOIN workspace_members w ON w.member_id=o.id AND w.workspace_id=$2
 LEFT JOIN member_roles r ON r.member_id=w.id AND r.workspace_id=$2
 WHERE o.organization_id=$1 AND o.user_id=ANY($3::uuid[])
 GROUP BY o.user_id,w.state ORDER BY o.user_id`, q.org, c.ID, users).Query(func(rows pgx.Rows) error {
			i := 0
			for rows.Next() {
				var user, state string
				var roles []string
				if err := rows.Scan(&user, &state, &roles); err != nil {
					return err
				}
				if i >= len(items) || users[i] != user {
					return problem(503)
				}
				item := items[i]
				cell := object{"workspaceId": c.ID, "canManage": c.Manage, "state": "none"}
				if !c.Active || item["member"].(object)["state"] != "active" || (state != "none" && state != "active") {
					cell["state"] = "disabled"
				} else if state == "active" && len(roles) > 0 {
					cell["state"] = "granted"
					cell["roles"] = roles
				}
				item["cells"] = append(item["cells"].([]object), cell)
				i++
			}
			if i != len(items) {
				return problem(503)
			}
			return rows.Err()
		})
	})
}
