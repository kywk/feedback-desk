package sourcesync

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
)

type pullCredential struct {
	org, workspace, binding, token string
}

// Reject duplicate and case-aliased fields instead of letting the last value
// silently reassign a secret to a different binding.
func parseCredential(raw json.RawMessage) (pullCredential, bool) {
	var c pullCredential
	fields := map[string]*string{
		"organizationId": &c.org, "workspaceId": &c.workspace,
		"bindingId": &c.binding, "pullToken": &c.token,
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return pullCredential{}, false
	}
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil || dec.Decode(fields[name]) != nil {
			return pullCredential{}, false
		}
		delete(fields, name)
	}
	return c, true
}

// Snapshot once per sweep. Receiver routes are keyed by binding alone, so
// check collisions across the entire file before selecting this workspace.
func pullTokens(org, workspace string) map[string]string {
	path := os.Getenv("AIREDALE_RECEIVER_PULL_TOKENS_FILE")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) || current.Mode().Perm()&0077 != 0 {
		return nil
	}
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	var rows []json.RawMessage
	if err != nil || len(data) > limit || json.Unmarshal(data, &rows) != nil {
		return nil
	}
	bindings, tokens := map[string]int{}, map[string]int{}
	var candidates []pullCredential
	for _, row := range rows {
		c, ok := parseCredential(row)
		if !ok {
			return nil
		}
		bindings[c.binding]++
		tokens[c.token]++
		if c.org == org && c.workspace == workspace && deliveryID.MatchString(c.binding) &&
			c.token != "" && strings.IndexFunc(c.token, func(r rune) bool { return r < '!' || r > '~' }) == -1 {
			candidates = append(candidates, c)
		}
	}
	selected := make(map[string]string)
	for _, c := range candidates {
		if bindings[c.binding] == 1 && tokens[c.token] == 1 {
			selected[c.binding] = c.token
		}
	}
	return selected
}
