package cases

import (
	"slices"
	"testing"
)

func TestFilterPerRequest(t *testing.T) {
	visible := true
	calls := 0
	allowed := func(id string) bool { calls++; return id == "own" || visible }
	seen := map[string]bool{}
	for range 2 {
		if got := filter([]string{"peer", "own"}, seen, allowed); !slices.Equal(got, []string{"peer", "own"}) {
			t.Fatal(got)
		}
	}
	if calls != 2 {
		t.Fatal("repeated read for shared identifiers")
	}
	visible = false
	seen = map[string]bool{}
	if got := filter([]string{"peer", "own"}, seen, allowed); !slices.Equal(got, []string{"own"}) {
		t.Fatal(got)
	}
	if got := filter([]string{"peer"}, seen, allowed); len(got) != 0 {
		t.Fatal("revoked case")
	}
}
