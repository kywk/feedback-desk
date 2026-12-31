package api

import (
	"slices"
	"time"
	_ "time/tzdata"
)

func (q *request) decisionResource(kind string, key any) object {
	if q.board != nil {
		id, _ := key.(string)
		return q.board.resources[[2]string{kind, id}]
	}
	return q.one(`SELECT coalesce((SELECT data FROM decision_resources WHERE kind=$1 AND id=$2 FOR SHARE),'{}')`, kind, key)
}

// Calendar hours are minutes from local midnight. A workspace without a
// custom calendar uses the site week, Monday to Friday 09:00–18:00.
func workingDeadline(start time.Time, minutes int, calendar object) time.Time {
	zone := time.FixedZone("Asia/Taipei", 8*3600)
	if name, ok := calendar["zone"].(string); ok {
		var err error
		zone, err = time.LoadLocation(name)
		require(err == nil, 409)
	}
	begin, end := 540, 1080
	if n, ok := calendar["start"].(float64); ok {
		begin = int(n)
	}
	if n, ok := calendar["end"].(float64); ok {
		end = int(n)
	}
	require(begin >= 0 && begin < end && end <= 1440 && minutes > 0 && minutes <= 5256000, 409)
	holidays := stringList(calendar["holidays"])
	day := start.In(zone)
	for range 36600 {
		y, m, d := day.Date()
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday && !slices.Contains(holidays, day.Format("2006-01-02")) {
			a := time.Date(y, m, d, 0, begin, 0, 0, zone)
			b := time.Date(y, m, d, 0, end, 0, 0, zone)
			if start.After(a) {
				a = start
			}
			if a.Before(b) {
				if left := int(b.Sub(a) / time.Minute); minutes <= left {
					return a.Add(time.Duration(minutes) * time.Minute).UTC()
				} else {
					minutes -= left
				}
			}
		}
		day = time.Date(y, m, d+1, 0, 0, 0, 0, zone)
	}
	require(false, 409)
	return time.Time{}
}

func (q *request) schedule(policy object, now time.Time) (time.Time, []object) {
	calendar := q.decisionResource("calendar", policy["calendarId"])
	at := func(raw any) time.Time { n, _ := raw.(float64); return workingDeadline(now, int(n), calendar) }
	notices := []object{}
	for _, r := range asList(policy["reminderMinutes"]) {
		notices = append(notices, object{"at": at(r)})
	}
	for i, r := range asList(policy["escalations"]) {
		e := r.(object)
		notices = append(notices, object{"at": at(e["afterMinutes"]), "level": i + 1, "target": e["target"]})
	}
	slices.SortStableFunc(notices, func(a, b object) int { return a["at"].(time.Time).Compare(b["at"].(time.Time)) })
	return at(policy["dueMinutes"]), notices
}

// Resolve a set of targets with exactly the same membership and role
// predicates for single-decision writes and batch projections.
type candidateSet map[string][]string

func candidateKey(item string, target object, voter, review bool) string {
	return hash(item, target, voter, review)
}

func (q *request) resolveCandidates(targets map[string]object) candidateSet {
	result := candidateSet{}
	var key, user string
	q.boardRows(`SELECT x.key,u.id FROM jsonb_each($1::jsonb) x(key,value)
 JOIN work_items i ON i.id=(x.value->>'item')::uuid
 LEFT JOIN reports r ON r.id=i.ticket_id
 CROSS JOIN LATERAL (SELECT x.value->'target' AS target) t
 CROSS JOIN users u JOIN organization_members o ON o.user_id=u.id
 JOIN workspace_members w ON w.member_id=o.id
 WHERE u.kind='human' AND u.disabled_at IS NULL AND w.state='active' AND o.state='active'
 AND EXISTS(SELECT FROM member_roles m WHERE m.member_id=w.id AND
 (m.role='developer' OR ((x.value->>'voter')::boolean AND m.role='reviewer')))
 AND (NOT (x.value->>'review')::boolean OR EXISTS(SELECT FROM member_roles m WHERE m.member_id=w.id AND m.role='reviewer'))
 AND CASE target->>'type' WHEN 'person' THEN u.id::text=target->>'id'
 WHEN 'role' THEN EXISTS(SELECT FROM member_roles m WHERE m.member_id=w.id AND m.role=target->>'role')
 WHEN 'workspace_admin' THEN EXISTS(SELECT FROM member_roles m WHERE m.member_id=w.id AND m.role='workspace_admin')
 WHEN 'item_owner' THEN i.assignee_id=w.id WHEN 'ticket_owner' THEN r.assignee_id=w.id
 WHEN 'reporter' THEN r.reporter_id=w.id
 ELSE target->>'type' IN ('group','agent_owner','repository_maintainer')
 AND (target->>'type'<>'repository_maintainer' OR EXISTS(SELECT FROM item_repositories WHERE work_item_id=i.id AND repository_id::text=target->>'id'))
 AND EXISTS(SELECT FROM decision_resources res WHERE res.kind=target->>'type'
 AND res.id=CASE WHEN target->>'type'='agent_owner' THEN i.id ELSE (target->>'id')::uuid END
 AND res.data->'userIds' ? u.id::text FOR SHARE)
 END ORDER BY u.id FOR SHARE OF u,o,w`, []any{targets}, []any{&key, &user}, func() { result[key] = append(result[key], user) })
	return result
}

func (q *request) decisionCandidates(item string, target object, voter bool) []string {
	return q.policyCandidates(item, target, voter, false)
}

func (q *request) policyCandidates(item string, target object, voter, review bool) []string {
	key := candidateKey(item, target, voter, review)
	if q.board != nil {
		return q.board.candidates[key]
	}
	return q.resolveCandidates(map[string]object{key: {"item": item, "target": target, "voter": voter, "review": review}})[key]
}

func (q *request) electorate(item string, policy object) []string {
	rule := policy["approval"].(object)
	voters := []string{}
	for _, raw := range asList(rule["targets"]) {
		candidates := q.policyCandidates(item, raw.(object), true, policy["kind"] == "review")
		if rule["mode"] == "all" && len(candidates) == 0 || rule["mode"] == "sequential" && len(candidates) != 1 {
			return []string{}
		}
		for _, v := range candidates {
			if !slices.Contains(voters, v) {
				voters = append(voters, v)
			} else if rule["mode"] == "sequential" {
				return []string{}
			}
		}
	}
	return voters
}

func (q *request) bases(item string) ([]object, bool) {
	bases := []object{}
	var rows []object
	if q.board != nil {
		for _, id := range q.board.items[item].repos {
			rows = append(rows, object{"id": id, "stamp": q.board.resources[[2]string{"stamp", id}]["stamp"]})
		}
	} else {
		rows = collect[object](q, `SELECT jsonb_build_object('id',r.id,'stamp',r.row_version) FROM item_repositories i JOIN repositories r ON r.id=i.repository_id WHERE work_item_id=$1 ORDER BY r.id FOR SHARE OF r`, item)
	}
	for _, r := range rows {
		data := q.decisionResource("base", r["id"])
		rev, _ := data["revision"].(string)
		if rev == "" || data["stamp"] != r["stamp"] {
			return bases, false
		}
		bases = append(bases, object{"repositoryId": r["id"], "baseRevision": rev})
	}
	return bases, true
}

func (q *request) approvalStatus(item string, snap object) (object, bool) {
	rule := snap["policy"].(object)["approval"].(object)
	voters := q.electorate(item, snap["policy"].(object))
	original := stringList(snap["voters"])
	valid := slices.Equal(voters, original) && snap["voterStamp"] == q.voterStamp(voters)
	approved := []string{}
	independent := rule["independentReview"] == true
	var votes []string
	if q.board != nil {
		votes = q.board.votes[snap["id"].(string)]
	} else {
		votes = collect[string](q, `SELECT o.user_id FROM decision_votes d JOIN workspace_members w ON w.id=d.voter_id
 JOIN organization_members o ON o.id=w.member_id WHERE decision_id=$1 AND vote='approve' ORDER BY revision`, snap["id"])
	}
	for _, v := range votes {
		if !slices.Contains(voters, v) || v == snap["proposer"] && rule["prohibitSelfApproval"] == true {
			valid = false
			continue
		}
		if rule["mode"] == "sequential" && (len(approved) >= len(original) || original[len(approved)] != v) {
			valid = false
		}
		if v != snap["proposer"] {
			independent = false
		}
		approved = append(approved, v)
	}
	count := 1
	switch rule["mode"] {
	case "all", "sequential":
		count = len(original)
	case "quorum":
		count = int(rule["minimum"].(float64))
	case "single":
		valid = valid && len(original) == 1 && len(asList(rule["targets"])) == 1 && asList(rule["targets"])[0].(object)["type"] == "person"
	case "any":
	default:
		valid = false
	}
	result := object{"proposerId": snap["proposer"], "eligibleIds": voters, "approvedBy": approved, "remaining": max(count-len(approved), 0), "independentReviewPending": independent}
	if rule["mode"] == "sequential" && len(approved) < len(original) {
		result["nextVoterId"] = original[len(approved)]
	}
	return result, valid && count > 0
}

// A user rejoining under the same public ID must not recover an old vote.
func (q *request) voterStamp(voters []string) string {
	if q.board != nil {
		ids := slices.Clone(voters)
		slices.Sort(ids)
		rows := []object{}
		for _, id := range ids {
			rows = append(rows, q.board.stamps[id])
		}
		return hash(rows)
	}
	return hash(collect[object](q, memberStampSQL+` WHERE u.id=ANY($1::uuid[])
 ORDER BY u.id FOR SHARE OF u,o,w`, voters))
}

const memberStampSQL = `SELECT jsonb_build_object('user',u.id,'identity',u.row_version,
 'org',o.row_version,'member',w.id,'membership',w.row_version,
 'roles',(SELECT jsonb_agg(jsonb_build_array(m.id,m.role,m.row_version) ORDER BY m.id)
 FROM member_roles m WHERE m.member_id=w.id))
 FROM users u JOIN organization_members o ON o.user_id=u.id
 JOIN workspace_members w ON w.member_id=o.id`
