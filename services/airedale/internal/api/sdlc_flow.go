package api

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"airedale/internal/flow"
)

type manualFlow = flow.Definition
type manualStage = flow.Node

var sdlcRevision = regexp.MustCompile(`^i[1-9][0-9]*$`)
var sdlcNode = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

func sdlcString(m object, key string) string {
	v, ok := m[key].(string)
	require(ok && strings.TrimSpace(v) != "", 400)
	return v
}
func sdlcID(m object, key string) string {
	v := strings.ToLower(sdlcString(m, key))
	require(uuid7.MatchString(v), 400)
	m[key] = v
	return v
}
func sdlcIDs(m object, key string) []string {
	ids, ok := m[key].([]string)
	require(ok, 400)
	seen := map[string]bool{}
	for i, v := range ids {
		v = strings.ToLower(v)
		require(uuid7.MatchString(v) && !seen[v], 400)
		ids[i] = v
		seen[v] = true
	}
	return ids
}
func sdlcPositive(m object, key string) {
	v, ok := m[key].(int64)
	require(ok && v > 0, 400)
}
func validateTicketVersion(m object) {
	t, _ := m["ticket"].(object)
	require(len(t) == 6, 400)
	sdlcID(t, "ticketId")
	sdlcID(t, "workflowVersionId")
	sdlcString(t, "sourceRevision")
	require(sdlcRevision.MatchString(sdlcString(t, "inputRevision")), 400)
	sdlcPositive(t, "controlVersion")
	sdlcPositive(t, "round")
}
func validateItemInput(m object, create bool) {
	validateTicketVersion(m)
	if create {
		size := 3
		if m["assigneeId"] != nil {
			sdlcID(m, "assigneeId")
			size++
		}
		if m["repositoryIds"] != nil {
			sdlcIDs(m, "repositoryIds")
			size++
		}
		require(len(m) == size && utf8.RuneCountInString(sdlcString(m, "title")) <= 300, 400)
		d, _ := m["dependencies"].(object)
		require(len(d) == 2, 400)
		ids := sdlcIDs(d, "itemIds")
		require(d["mode"] == "all" || d["mode"] == "any" && len(ids) > 0, 400)
		return
	}
	require(len(m) == 4 && utf8.RuneCountInString(sdlcString(m, "reason")) <= 2000, 400)
	validateExpected(m)
	step, _ := m["transition"].(object)
	require(len(step) == 2 && sdlcNode.MatchString(sdlcString(step, "targetNodeId")) && slices.Contains([]string{"complete", "return", "skip", "resume", "help"}, sdlcString(step, "event")), 400)
}
func validateExpected(m object) {
	x, _ := m["expected"].(object)
	require(len(x) == 4, 400)
	sdlcID(x, "workItemId")
	sdlcPositive(x, "controlVersion")
	require(sdlcRevision.MatchString(sdlcString(x, "inputRevision")), 400)
	v, _ := x["visit"].(object)
	require(len(v) == 4, 400)
	sdlcID(v, "visitId")
	sdlcPositive(v, "sequence")
	_, err := time.Parse(time.RFC3339Nano, sdlcString(v, "enteredAt"))
	require(err == nil && sdlcNode.MatchString(sdlcString(v, "nodeId")), 400)
}
