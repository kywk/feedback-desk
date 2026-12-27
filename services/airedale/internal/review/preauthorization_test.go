package review

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCurrentGrant(t *testing.T) {
	g := Grant{OrganizationID: "00000000-0000-7000-8000-000000000001", WorkspaceID: "00000000-0000-7000-8000-000000000002", RepositoryID: "00000000-0000-7000-8000-000000000003", Branch: "main", BaseCommit: strings.Repeat("a", 40), AllowedPaths: []string{"src/a.go"}, PolicyVersion: 2, Risk: "R2", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	raw, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "grant.json")
	t.Setenv("AIREDALE_REPAIR_PREAUTH", "")
	denied := func() {
		t.Helper()
		if CurrentGrant().Digest != "" {
			t.Fatal("accepted invalid grant")
		}
	}
	denied()
	t.Setenv("AIREDALE_REPAIR_PREAUTH", path)
	denied()
	write := func(b string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{string(raw) + "{}", strings.Replace(string(raw), "{", `{"risk":"R1",`, 1), strings.Replace(string(raw), "risk", "Risk", 1), strings.Replace(string(raw), "R2", "R3", 1), strings.Replace(string(raw), g.ExpiresAt.Format(time.RFC3339Nano), "2000-01-01T00:00:00Z", 1)} {
		write(bad)
		denied()
	}
	write(string(raw))
	live := CurrentGrant()
	p := Plan{Risk: g.Risk, PolicyVersion: g.PolicyVersion, Bases: []Base{{g.RepositoryID, g.BaseCommit}}, IndependentReview: true, Revision: "rd", Evidence: Evidence{IndependentRef: "review", Refs: []string{"rd"}}}
	match := func(a Grant) bool { return a.Matches(g.OrganizationID, g.WorkspaceID, g.Branch, g.AllowedPaths, p) }
	if !match(live) {
		t.Fatal("denied exact grant")
	}
	for _, change := range []func(*Grant){
		func(x *Grant) { x.OrganizationID = g.WorkspaceID }, func(x *Grant) { x.WorkspaceID = g.OrganizationID }, func(x *Grant) { x.RepositoryID = g.WorkspaceID },
		func(x *Grant) { x.Branch = "other" }, func(x *Grant) { x.BaseCommit = strings.Repeat("b", 40) }, func(x *Grant) { x.AllowedPaths = []string{"src/*"} },
		func(x *Grant) { x.PolicyVersion++ }, func(x *Grant) { x.Risk = "R1" }, func(x *Grant) { x.ExpiresAt = time.Now().Add(-time.Second) },
	} {
		x := live
		change(&x)
		if match(x) {
			t.Fatal("scope drift")
		}
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	denied()
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_REPAIR_PREAUTH", path+".link")
	denied()
}
