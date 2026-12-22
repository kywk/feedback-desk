package dbcheck

import (
	"os"
	"strings"
	"testing"
)

func TestPhysicalDatabase(t *testing.T) {
	t.Setenv("AIREDALE_DB_CONFIG", "")
	if err := os.Unsetenv("AIREDALE_DB_CONFIG"); err != nil {
		t.Fatal(err)
	}
	want := func(service, expected string) {
		t.Helper()
		name, err := physicalDatabase(service)
		if err != nil || name != expected {
			t.Fatalf("%s: got %q, %v, want %q", service, name, err, expected)
		}
	}
	want("airedale", "airedale")
	path := t.TempDir() + "/database.json"
	t.Setenv("AIREDALE_DB_CONFIG", path)
	want("collie", "collie")
	want("receiver", "receiver")
	if _, err := physicalDatabase("airedale"); err == nil {
		t.Fatal("missing file fell back to the default")
	}
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{ "database": "support_qa" }`)
	want("airedale", "support_qa")
	if _, err := physicalDatabase("support_qa"); err == nil {
		t.Fatal("accepted a physical name as a release identity")
	}
	for _, bad := range []string{
		"", "null", "{}", `{"database":123}`, `{"database":""}`,
		`{"database":" wrong "}`, `{"database":"x\u0000"}`,
		`{"database":"` + strings.Repeat("a", 64) + `"}`,
		`{"database":"x","database":"y"}`, `{"database":"x","role":"other"}`,
		`{"database":"x"}{}`,
	} {
		write(bad)
		if _, err := physicalDatabase("airedale"); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
