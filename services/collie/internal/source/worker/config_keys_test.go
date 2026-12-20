package worker

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"

	"collie/internal/source"
)

func keyFile(t *testing.T, raw string) string {
	t.Helper()
	path := t.TempDir() + "/input"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestApprovalKeys(t *testing.T) {
	base := fmt.Sprintf(`{"Operation":%q,"Ticket":%q,"InputID":%q,"SourceRevision":"v1","ExternalID":"1",`, id(), id(), id())
	for _, fields := range []string{
		`"Transition":"7"`,
		`"Trans\u0069tion":"7"`,
		`"Field":"custom","Value":[{"name":"台灣"},{"name":"B"}]`,
	} {
		raw := base + fields + "}\n"
		got, err := readAttempt(keyFile(t, raw))
		if err != nil || got.digest != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) {
			t.Errorf("valid fields %s: %v", fields, err)
		}
	}
	for _, fields := range []string{
		`"Transition":"7","Transition":"8"`,
		`"Transition":"7","transition":"8"`,
		`"Transition":"7","Tranſition":"8"`,
		`"Transition":"7","Unknown":true`,
		`"transition":"7"`,
		`"Tran\u017fition":"7"`,
		`"Transition":"7","WorKspace":"x"`,
		`"Field":"custom","Value":[{"id":"1","\u0069d":"2"}]`,
		`"Field":"custom","Value":[{"status":"1","ſtatus":"2"}]`,
	} {
		if got, err := readAttempt(keyFile(t, base+fields+"}")); err != source.Hidden || got != nil {
			t.Errorf("accepted %s", fields)
		}
	}
}

func TestConfigKeys(t *testing.T) {
	raw := `[{"Binding":"b","DoneStatuses":["1"],"Delegates":{"甲":{"User":"u","CredentialFile":"p"}}}]`
	var configs []Config
	if err := decode(keyFile(t, raw), &configs); err != nil || len(configs) != 1 || configs[0].Binding != "b" || configs[0].Delegates["甲"].User != "u" {
		t.Fatal("valid config rejected")
	}
	for _, bad := range []string{
		strings.Replace(raw, "Binding", "binding", 1),
		strings.Replace(raw, "User", "Uſer", 1),
		strings.Replace(raw, `"User"`, `"User":"x","User"`, 1),
	} {
		if decode(keyFile(t, bad), &[]Config{}) != source.Hidden {
			t.Errorf("accepted %s", bad)
		}
	}
	var ev Evidence
	if err := decode(keyFile(t, `{"Editors":{"甲":"9"},"Approved":{"op":"a"},"Writes":{"op":"b"}}`), &ev); err != nil || ev.Writes["op"] != "b" || ev.Approved["op"] != "a" || ev.Editors["甲"] != "9" {
		t.Fatal("valid evidence rejected")
	}
	for _, bad := range []string{`"writes":{}`, `"Writes":{},"Writes":{}`, `"Writes":{"op":"a","\u006fp":"b"}`} {
		if decode(keyFile(t, "{"+bad+"}"), &Evidence{}) != source.Hidden {
			t.Errorf("accepted %s", bad)
		}
	}
}
