package api

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

// Shared by GET and includeThread. Bind to the session, not the producing operation.
func threadBox(q *request) cipher.AEAD {
	key := sha256.Sum256([]byte(hash("thread-cursors", q.session, q.secret)))
	block, err := aes.NewCipher(key[:])
	check(err)
	box, err := cipher.NewGCMWithRandomNonce(block)
	check(err)
	return box
}

func threadEncode(q *request, scope string, v any) string {
	data, err := json.Marshal(v)
	check(err)
	return base64.RawURLEncoding.EncodeToString(threadBox(q).Seal(nil, nil, data, []byte(scope)))
}

func threadDecode(q *request, scope, raw string, v any, status int) {
	require(len(raw) <= 4000, 400)
	enc := base64.RawURLEncoding.Strict()
	buf, err := enc.DecodeString(raw)
	require(err == nil && enc.EncodeToString(buf) == raw, 400)
	data, err := threadBox(q).Open(nil, nil, buf, []byte(scope))
	require(err == nil && json.Unmarshal(data, v) == nil, status)
}

type threadResume struct {
	Position int64
	Expires  time.Time
}

type threadHint struct {
	position       int64
	item, resource string
	grant          hubGrant
}

func (q *request) threadZone(g hubGrant) *request {
	zone := *q
	zone.ws, zone.member, zone.actor, zone.roles = g.Workspace, g.Member, g.Member, g.Roles
	zone.scope(q.user)
	return &zone
}

func threadHintVisible(q *request, item string) (visible bool) {
	defer func() {
		if v := recover(); v != nil {
			if f, ok := v.(failure); ok && (statusOf(f.err) == 404 || statusOf(f.err) == 403) {
				return
			}
			panic(v)
		}
	}()
	q.scopedItemTicket(item)
	q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", item))
	return true
}

func streamMyEvents(q *request) {
	require(len(q.query) == 0 && len(q.r.Header.Values("Last-Event-ID")) <= 1, 400)
	// All workspace scans must see the same committed prefix.
	q.exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ")
	q.authenticate()
	q.org = q.r.PathValue("organizationId")
	require(q.selectedOrg == "" || q.selectedOrg == q.org, 404)
	om, _ := q.orgAccess()
	require(om != "", 404)
	var version int64
	check(q.row(`SELECT o.row_version FROM organization_members o JOIN credentials c ON c.user_id=o.user_id
 WHERE o.id=$1 AND c.id=$2 AND c.created_at>=o.updated_at`, om, q.session).Scan(&version))
	grants := q.hubGrants(om)
	selected := q.selectedWS == ""
	for i, g := range grants {
		zone := q.threadZone(g)
		selected = selected || g.Workspace == q.selectedWS
		if !zone.team() {
			continue
		}
		check(zone.row(`SELECT jsonb_build_array(
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM source_bindings),
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM repositories),
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM external_accounts WHERE member_id=$1),
 (SELECT jsonb_agg(ARRAY[g.id::text,g.row_version::text,k.row_version::text] ORDER BY g.id)
 FROM connection_grants g JOIN connections k ON k.id=g.connection_id))::text`, g.Member).Scan(&grants[i].AccessStamp))
	}
	require(selected, 403)
	scope := hash("events.v1", q.org, q.user, om, version, q.selectedWS, grants)
	var cursor threadResume
	now := q.runTime()
	if last := q.r.Header.Get("Last-Event-ID"); last != "" {
		threadDecode(q, scope, last, &cursor, 409)
		require(now.Before(cursor.Expires), 410)
	}
	cursor.Expires = now.Add(24 * time.Hour)
	const batch = 50
	var hints []threadHint
	for _, g := range grants {
		zone := q.threadZone(g)
		if !zone.team() {
			continue
		}
		h := threadHint{grant: g}
		zone.boardRows(`SELECT position,work_item_id,resource FROM thread_hints WHERE position>$1 ORDER BY position LIMIT $2`,
			[]any{cursor.Position, batch}, []any{&h.position, &h.item, &h.resource}, func() { hints = append(hints, h) })
	}
	slices.SortFunc(hints, func(a, b threadHint) int { return int(a.position - b.position) })
	var stream bytes.Buffer
	for _, h := range hints[:min(batch, len(hints))] {
		cursor.Position = h.position
		if !threadHintVisible(q.threadZone(h.grant), h.item) {
			continue
		}
		resource := h.resource
		if h.grant.Workspace != q.selectedWS {
			resource = "overview"
		}
		fmt.Fprintf(&stream, "id: %s\nevent: invalidate\ndata: {\"schema\":1,\"resource\":%q}\n\n", threadEncode(q, scope, cursor), resource)
	}
	// Advance past invisible entries without disclosing their count or targets.
	if stream.Len() == 0 {
		fmt.Fprintf(&stream, "id: %s\n: keep-alive\n\n", threadEncode(q, scope, cursor))
	}
	q.scope(q.user)
	q.stream = stream.Bytes()
}
