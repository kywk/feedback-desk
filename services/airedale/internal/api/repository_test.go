package api

import (
	"encoding/json"
	"strings"
	"testing"

	"airedale/internal/repository"
)

func TestRepositoryInput(t *testing.T) {
	const input = `{"name":"demo","mode":"local","locator":"/approved/demo","baseBranch":"release/main","purpose":"qa","stack":[],"dependencies":[],"rules":[{"action":"test","effect":"allow","riskFloor":0,"pathPattern":"src/**","sources":[],"modules":[],"keywords":[]}]}`
	for _, tc := range [][2]string{
		{"demo", "demo"},
		{"release/main", "../main"},
		{"release/main", "bad.lock/head"},
		{"release/main", "-flag"},
		{"src/**", "../**"},
		{"src/**", "/**"},
		{`"riskFloor":0,`, ""},
		{`"riskFloor":0`, `"riskFloor":5`},
		{`"stack":[]`, `"stack":["go","go"]`},
		{`"modules":[]`, `"Modules":[]`},
		{`"modules":[]`, `"modules":[],"extra":"unknown"`},
		{`"dependencies":[]`, `"dependencies":["x"]`},
		{`"mode":"local"`, `"mode":"remote"`},
		{`"mode":"local"`, `"mode":"local","grantId":"01900000-0000-7000-8000-000000000001"`},
	} {
		from, to := tc[0], tc[1]
		raw := strings.Replace(input, from, to, 1)
		m := readObject(json.NewDecoder(strings.NewReader(raw)), 0, false)
		if _, ok := repository.Decode(m); ok != (raw == input) {
			t.Errorf("unexpected result replacing %s with %s", from, to)
		}
	}
}
