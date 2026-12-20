package template

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type route struct {
	Role string `json:"role"`
	Mode string `json:"mode"`
}

type Defaults struct {
	Routes        []route  `json:"routes"`
	Triggers      []string `json:"analysisTriggers"`
	Confidence    *float64 `json:"minimumConfidence"`
	Risk          string   `json:"riskCeiling"`
	Selection     []string `json:"repositorySelection"`
	Build         []string `json:"buildCommands"`
	Test          []string `json:"testCommands"`
	Repair        string   `json:"repair"`
	Merge         string   `json:"mergeRequest"`
	Notifications []string `json:"notifications"`
}

type input struct {
	Name     string   `json:"name"`
	Defaults Defaults `json:"defaults"`
}

// Only reviewed command forms are portable. No arbitrary arguments, environment
// assignments, credentials, URLs or shell expressions enter a shared snapshot.
var command = regexp.MustCompile(`^(make (build|test|lint|check)|go (build|test|vet)( \./\.\.\.)?|(npm|pnpm|yarn) (run )?(build|test|lint|check)|cargo (build|test|check)|pytest|mvn (test|package)|gradle (build|test))$`)

func one(s, options string) bool { return slices.Contains(strings.Fields(options), s) }
func validList(xs []string, required bool, options string) bool {
	if xs == nil || required && len(xs) == 0 {
		return false
	}
	for i, x := range xs {
		if slices.Contains(xs[:i], x) || (options == "" && !command.MatchString(x)) || (options != "" && !one(x, options)) {
			return false
		}
	}
	return true
}
func (d Defaults) valid() bool {
	if len(d.Routes) < 1 || len(d.Routes) > 4 {
		return false
	}
	for i, r := range d.Routes {
		if !one(r.Role, "pm rd reviewer qa") || !one(r.Mode, "hosted_llm mcp_bridge corgi_a2a") || slices.Contains(d.Routes[:i], r) {
			return false
		}
	}
	return d.Confidence != nil && *d.Confidence >= 0 && *d.Confidence <= 1 &&
		one(d.Risk, "low medium high") && one(d.Repair, "disabled proposal isolated") && one(d.Merge, "disabled draft review") &&
		validList(d.Triggers, true, "type label command manual") && validList(d.Selection, true, "module keyword dependency manual") &&
		validList(d.Notifications, false, "question review failure completion") && validList(d.Build, false, "") && validList(d.Test, false, "")
}

// encoding/json accepts repeated and case-insensitive keys. Check the exact
// object vocabulary before decoding the typed, closed schema.
func checkKeys(d *json.Decoder, depth int) error {
	if depth > 5 {
		return invalid
	}
	t, e := d.Token()
	if e != nil {
		return invalid
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return nil
	}
	seen := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, e := d.Token()
			key, ok := k.(string)
			if e != nil || !ok || seen[key] {
				return invalid
			}
			if !one(key, "name defaults routes analysisTriggers minimumConfidence riskCeiling repositorySelection buildCommands testCommands repair mergeRequest notifications role mode") {
				return badInput
			}
			seen[key] = true
		}
		if e := checkKeys(d, depth+1); e != nil {
			return e
		}
	}
	if _, e := d.Token(); e != nil {
		return invalid
	}
	return nil
}

func parse(r *http.Request) (input, error) {
	var v input
	b, e := io.ReadAll(http.MaxBytesReader(nil, r.Body, 64<<10))
	if e != nil || !utf8.Valid(b) || !json.Valid(b) {
		return v, invalid
	}
	if e = checkKeys(json.NewDecoder(bytes.NewReader(b)), 0); e != nil {
		return v, e
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&v) != nil || strings.TrimSpace(v.Name) == "" || strings.ContainsRune(v.Name, 0) || !v.Defaults.valid() {
		return v, badInput
	}
	return v, nil
}
