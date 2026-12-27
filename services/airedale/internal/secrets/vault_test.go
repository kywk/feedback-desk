package secrets

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func fixtureConfig() Config {
	return Config{MAC: bytes.Repeat([]byte{1}, 32), Keys: map[string][]byte{"v1": bytes.Repeat([]byte{2}, 32), "v2": bytes.Repeat([]byte{3}, 32)}}
}

func TestVaultInjection(t *testing.T) {
	c := fixtureConfig()
	if !c.valid() {
		t.Fatal("valid fixture refused")
	}
	if _, err := New(c); err == nil {
		t.Fatal("missing reader")
	}
	for _, bad := range [][]byte{nil, c.MAC, c.Keys["v1"], make([]byte, 31)} {
		c.Keys["v2"] = bad
		if c.valid() {
			t.Fatal("invalid or reused key accepted")
		}
	}
}

func TestVaultEnvelope(t *testing.T) {
	c := fixtureConfig()
	aad := []byte(binding("org", "id", "builtin", "version", "v1"))
	raw := []byte("synthetic value")
	blob, err := c.seal("v1", aad, raw)
	if err != nil || bytes.Contains(blob, raw) {
		t.Fatal("seal")
	}
	other, err := c.seal("v1", aad, raw)
	if err != nil || bytes.Equal(blob, other) {
		t.Fatal("repeated envelope")
	}
	got, err := c.open("v1", blob, aad)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("round trip")
	}
	if _, err := c.open("v2", blob, aad); err == nil {
		t.Fatal("wrong master")
	}
	if _, err := c.open("v1", blob, []byte(binding("other", "id", "builtin", "version", "v1"))); err == nil {
		t.Fatal("wrong org")
	}
}

func TestVaultExternal(t *testing.T) {
	c := fixtureConfig()
	file := filepath.Join(t.TempDir(), "mounted")
	c.External = map[string]map[string]string{"org": {"approved": file}}
	if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.encode("other", "external", "aad", "approved"); !errors.Is(err, ErrInvalid) {
		t.Fatal("foreign reference")
	}
	if _, err := c.encode("org", "external", "aad", file); !errors.Is(err, ErrInvalid) {
		t.Fatal("path accepted as reference")
	}
	ref, err := c.encode("org", "external", "aad", "approved")
	if err != nil || bytes.Contains(ref, []byte("fixture")) {
		t.Fatal("reference")
	}
	raw, err := c.decode("org", "external", "aad", bytes.Clone(ref))
	if err != nil || string(raw) != "fixture" {
		t.Fatal("external lookup")
	}
	if err := os.WriteFile(file, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if raw, err := c.decode("org", "external", "aad", ref); err == nil || raw != nil {
		t.Fatal("changed mount accepted")
	}
}

func TestVaultProof(t *testing.T) {
	v := Vault{fixtureConfig()}
	proof := v.Proof("actor", "createSecret", "org", "key", "builtin", "fixture")
	if proof == v.Proof("actor", "createSecret", "org", "key", "builtin", "changed") || proof == v.Proof("actor", "createSecret", "org", "another", "builtin", "fixture") {
		t.Fatal("unbound receipt")
	}
	if v.Cursor("org", "actor", "id") == v.Cursor("org", "other", "id") {
		t.Fatal("unbound cursor")
	}
}
