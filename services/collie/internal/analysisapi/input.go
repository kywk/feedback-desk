package analysisapi

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"collie/internal/analysis"
	"collie/internal/ticket"
	"github.com/google/uuid"
)

var decimal = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,8})?$`)

func costUnits(v string) (int64, error) {
	if !decimal.MatchString(v) {
		return 0, ticket.AnalysisError(422)
	}
	whole, frac, _ := strings.Cut(v, ".")
	return strconv.ParseInt(whole+frac+strings.Repeat("0", 8-len(frac)), 10, 64)
}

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

func decode(r *http.Request) (analysis.Policy, error) {
	var p analysis.Policy
	b, e := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if e != nil || !json.Valid(b) {
		return p, ticket.AnalysisError(400)
	}
	invalid := ticket.AnalysisError(422)
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if !unique(d, 0) || json.Unmarshal(b, &p) != nil || p.Routes == nil {
		return p, invalid
	}
	encoded, _ := json.Marshal(p)
	if !reflect.DeepEqual(shape(b), shape(encoded)) {
		return p, invalid
	}
	switch p.Mode {
	case "observe", "collaborative", "controlled_repair", "autonomous_repair":
	default:
		return p, invalid
	}
	if _, e = costUnits(p.CostLimit); e != nil || p.AutoScore < 8 || p.AutoScore > 10 || p.MaxRisk < 0 || p.MaxRisk > 4 || p.TokenBudget < 0 || p.MaxRounds < 0 || p.MaxRounds > math.MaxInt32 {
		return p, invalid
	}
	for _, n := range []int64{p.QuestionsPerRound, p.MaxAttempts, p.Minutes, p.MaxParallel} {
		if n < 1 || n > math.MaxInt32 {
			return p, invalid
		}
	}
	type slot struct {
		role     string
		priority int64
	}
	slots := map[slot]bool{}
	defs := map[string]bool{}
	for i := range p.Routes {
		a := &p.Routes[i]
		a.DefinitionID = strings.ToLower(a.DefinitionID)
		k := slot{a.Role, a.Priority}
		key := a.Role + a.DefinitionID
		if a.Role != "pm" && a.Role != "rd" || a.Priority < 0 || a.Priority > math.MaxInt32 || len(a.DefinitionID) != 36 || uuid.Validate(a.DefinitionID) != nil || slots[k] || defs[key] {
			return p, invalid
		}
		slots[k] = true
		defs[key] = true
	}
	return p, nil
}
