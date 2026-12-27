package main

import (
	"strings"
	"testing"
)

func TestParseSchedule(t *testing.T) {
	const pair = "0191aaba-0000-7000-8000-000000000001/0191aaba-0000-7000-8000-000000000002"
	if scopes, err := parseSchedule(""); err != nil || len(scopes) != 0 {
		t.Fatal("unset")
	}
	if scopes, err := parseSchedule(pair + "," + strings.ToUpper(pair)); err != nil || len(scopes) != 1 || scopes[0].org+"/"+scopes[0].ws != pair {
		t.Fatal("duplicate")
	}
	for _, bad := range []string{" ", pair + ",", pair + "/", pair[:36], pair + ",bad", strings.Replace(pair, "7000", "4000", 1)} {
		if _, err := parseSchedule(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
