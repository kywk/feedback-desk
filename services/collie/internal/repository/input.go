package repository

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"collie/internal/analysis"
	"collie/internal/ticket"
	"github.com/google/uuid"
)

var invalid = ticket.AnalysisError(422)
var externalName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// Reject duplicate names before decoding. The typed round trip below also
// detects missing zero values, nulls, extra keys and case-insensitive aliases.
func unique(d *json.Decoder, depth int) bool {
	if depth > 4 {
		return false
	}
	t, e := d.Token()
	if e != nil || t == nil {
		return false
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return true
	}
	seen := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, e := d.Token()
			name, ok := k.(string)
			if e != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !unique(d, depth+1) {
			return false
		}
	}
	_, e = d.Token()
	return e == nil
}

func shape(b []byte) any {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

func decode(r *http.Request) (analysis.RepositoryInput, error) {
	var c analysis.RepositoryInput
	b, e := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if e != nil || !utf8.Valid(b) || !json.Valid(b) {
		return c, ticket.AnalysisError(400)
	}
	if !unique(json.NewDecoder(bytes.NewReader(b)), 0) || json.Unmarshal(b, &c) != nil {
		return c, invalid
	}
	encoded, _ := json.Marshal(c)
	if !reflect.DeepEqual(shape(b), shape(encoded)) || !valid(&c) {
		return c, invalid
	}
	return c, nil
}

func text(s string) bool { return strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0) }
func list(ss []string, ids bool) bool {
	if ss == nil {
		return false
	}
	seen := map[string]bool{}
	for i, s := range ss {
		if ids {
			if len(s) != 36 || uuid.Validate(s) != nil {
				return false
			}
			s = strings.ToLower(s)
			ss[i] = s
		}
		if !text(s) || seen[s] {
			return false
		}
		seen[s] = true
	}
	return true
}
func unsafeChar(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\\' }
func relative(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.HasPrefix(s, "../") && !path.IsAbs(s) && path.Clean(s) == s && strings.IndexFunc(s, unsafeChar) < 0
}
func remote(s string) (*url.URL, bool) {
	u, e := url.Parse(s)
	return u, e == nil && (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "ssh://")) && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(s, "?#%") && relative(strings.TrimPrefix(u.Path, "/"))
}
func valid(c *analysis.RepositoryInput) bool {
	if !text(c.Name) || !text(c.Purpose) || !relative(c.BaseBranch) || strings.HasPrefix(c.BaseBranch, "-") || strings.ContainsAny(c.BaseBranch, "~^:?*[") || strings.Contains(c.BaseBranch, "..") || strings.Contains(c.BaseBranch, "@{") || !list(c.Stack, false) || !list(c.Dependencies, true) || len(c.Rules) == 0 {
		return false
	}
	c.InstanceID = strings.ToLower(c.InstanceID)
	c.GrantID = strings.ToLower(c.GrantID)
	switch c.Mode {
	case "remote":
		if _, ok := remote(c.Locator); !ok || c.InstanceID != "" || !list([]string{c.GrantID}, true) {
			return false
		}
	case "local":
		if c.InstanceID != "" || c.GrantID != "" || !path.IsAbs(c.Locator) || path.Clean(c.Locator) != c.Locator || c.Locator == "/" || !text(c.Locator) {
			return false
		}
	case "external":
		if !externalName.MatchString(c.Locator) || c.GrantID != "" || !list([]string{c.InstanceID}, true) {
			return false
		}
	default:
		return false
	}
	seen := map[string]bool{}
	for _, r := range c.Rules {
		if !slices.Contains([]string{"read", "search", "modify", "command", "test", "commit", "mr"}, r.Action) || r.Effect != "allow" && r.Effect != "deny" || r.RiskFloor < 0 || r.RiskFloor > 4 || !relative(r.PathPattern) || !list(r.Sources, true) || !list(r.Modules, false) || !list(r.Keywords, false) {
			return false
		}
		k := digest(r)
		if seen[k] {
			return false
		}
		seen[k] = true
	}
	return true
}
