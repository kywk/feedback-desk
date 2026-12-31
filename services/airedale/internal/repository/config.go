// Package repository validates workspace repository bindings and RD access.
package repository

import (
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

type Config struct {
	Engineering  *EngineeringPolicy `json:"engineering,omitempty"`
	Name         string             `json:"name"`
	Mode         string             `json:"mode"`
	Locator      string             `json:"locator"`
	GrantID      string             `json:"grantId,omitempty"`
	InstanceID   string             `json:"instanceId,omitempty"`
	BaseBranch   string             `json:"baseBranch"`
	Purpose      string             `json:"purpose"`
	Stack        []string           `json:"stack"`
	Dependencies []string           `json:"dependencies"`
	Rules        []Rule             `json:"rules"`
}
type Rule struct {
	Action   string   `json:"action"`
	Effect   string   `json:"effect"`
	Pattern  string   `json:"pathPattern"`
	Risk     int      `json:"riskFloor"`
	Sources  []string `json:"sources"`
	Modules  []string `json:"modules"`
	Keywords []string `json:"keywords"`
}

var externalName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func unique(values []string, ids bool) bool {
	seen := map[string]bool{}
	for _, s := range values {
		if ids && (len(s) != 36 || uuid.Validate(s) != nil || s != strings.ToLower(s)) {
			return false
		}
		if strings.TrimSpace(s) == "" || seen[s] {
			return false
		}
		seen[s] = true
	}
	return values != nil
}

func relative(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.HasPrefix(s, "../") && !path.IsAbs(s) && path.Clean(s) == s &&
		strings.IndexFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\\' }) < 0
}

func branch(s string) bool {
	if !relative(s) || strings.HasPrefix(s, "-") || strings.HasSuffix(s, ".") || strings.ContainsAny(s, "~^:?*[") || strings.Contains(s, "..") || strings.Contains(s, "@{") || s == "@" || s == "HEAD" {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func remote(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ssh://")) && u.Hostname() != "" && !strings.HasSuffix(u.Host, ":") && u.User == nil && !strings.ContainsAny(s, "?#%") && relative(strings.TrimPrefix(u.Path, "/"))
}

// Decode accepts the API's already duplicate-checked object. Compare canonical
// keys to reject omitted zero values, extra fields and case aliases.
func Decode(m map[string]any) (Config, bool) {
	var c Config
	raw, err := json.Marshal(m)
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return Config{}, false
	}
	encoded, _ := json.Marshal(c)
	var shape map[string]any
	if json.Unmarshal(encoded, &shape) != nil {
		return Config{}, false
	}
	normalized, _ := json.Marshal(shape)
	return c, string(normalized) == string(raw) && c.valid()
}

func (c Config) valid() bool {
	if c.Engineering != nil && !c.Engineering.valid() {
		return false
	}
	if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Purpose) == "" || !branch(c.BaseBranch) || !unique(c.Stack, false) || !unique(c.Dependencies, true) || len(c.Rules) == 0 {
		return false
	}
	switch c.Mode {
	case "remote":
		if !remote(c.Locator) || c.InstanceID != "" || !unique([]string{c.GrantID}, true) {
			return false
		}
	case "external":
		if !externalName.MatchString(c.Locator) || c.GrantID != "" || !unique([]string{c.InstanceID}, true) {
			return false
		}
	case "local":
		if c.InstanceID != "" || c.GrantID != "" || !path.IsAbs(c.Locator) || c.Locator == "/" || path.Clean(c.Locator) != c.Locator {
			return false
		}
	default:
		return false
	}
	seen := map[string]bool{}
	for _, r := range c.Rules {
		if !slices.Contains([]string{"read", "search", "modify", "command", "test", "commit", "mr"}, r.Action) || (r.Effect != "deny" && r.Effect != "allow") || !relative(r.Pattern) || r.Risk < 0 || r.Risk > 4 || !unique(r.Sources, true) || !unique(r.Modules, false) || !unique(r.Keywords, false) {
			return false
		}
		b, _ := json.Marshal(r)
		if seen[string(b)] {
			return false
		}
		seen[string(b)] = true
	}
	return true
}

func (c Config) Disables(old Config) bool {
	return c.Mode == old.Mode && c.Locator == old.Locator && c.GrantID == old.GrantID && c.InstanceID == old.InstanceID && !slices.ContainsFunc(c.Rules, func(r Rule) bool { return r.Effect == "allow" })
}
