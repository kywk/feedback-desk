package externalaccount

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

func TestExternalProof(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	t.Setenv("AIREDALE_EXTERNAL_VERIFIER_KEY", encode(pub))
	now := time.Unix(1700000000, 0)
	identity := [6]string{"organization", "workspace", "user", "connection", "instance", "stable-ID"}
	sign := func(age int64) string {
		stamp := strconv.FormatInt(now.Unix()-age, 10)
		fields := append([]string{"airedale.external.v1"}, identity[:]...)
		payload, _ := json.Marshal(append(fields, stamp))
		return stamp + "." + encode(ed25519.Sign(priv, payload))
	}
	valid := func(a [6]string, proof string) bool {
		_, ok := Verify(a[0], a[1], a[2], a[3], a[4], a[5], proof, now)
		return ok
	}
	proof := sign(0)
	if !valid(identity, proof) || !valid(identity, sign(299)) {
		t.Fatal("rejected current proof")
	}
	for i := range identity {
		changed := identity
		changed[i] += "-other"
		if valid(changed, proof) {
			t.Fatalf("accepted substituted field %d", i)
		}
	}
	for _, invalid := range []string{sign(-1), sign(300), proof + "\n", "0" + proof, proof + ".", "bad"} {
		if valid(identity, invalid) {
			t.Fatal("accepted invalid proof")
		}
	}
	t.Setenv("AIREDALE_EXTERNAL_VERIFIER_KEY", "")
	if valid(identity, proof) {
		t.Fatal("accepted unconfigured verifier")
	}
}

func TestExternalPersonalSecret(t *testing.T) {
	const ref = "01900000-0000-7000-8000-000000000001"
	const service = "01900000-0000-7000-8000-000000000002"
	r := credential{"org", "ws", "cid", "site", "42", ref, "v1"}
	lookup := func(refs ...credential) bool {
		data, _ := json.Marshal(refs)
		t.Setenv("AIREDALE_EXTERNAL_CREDENTIALS", string(data))
		found, err := personalSecret("org", "ws", "cid", "site", "42", service)
		if err == nil && found != r {
			t.Fatal("credential mismatch")
		}
		return err == nil
	}
	if !lookup(r) || lookup() || lookup(r, r) {
		t.Fatal("expected unique mapping")
	}
	otherSite := r
	otherSite.InstanceKey = "second"
	if lookup(r, otherSite) {
		t.Fatal("shared token across sites")
	}
	for i := range 7 {
		other := r
		switch i {
		case 0:
			other.OrganizationID = "other"
		case 1:
			other.WorkspaceID = "other"
		case 2:
			other.ConnectionID = "other"
		case 3:
			other.InstanceKey = "other"
		case 4:
			other.ExternalUserID = "other"
		case 5:
			other.SecretRef = service
		case 6:
			other.SecretVersion = ""
		}
		if lookup(other) {
			t.Fatalf("accepted mapping with invalid field %d", i)
		}
	}
}
