package objectstore

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"testing"
)

func TestClosed(t *testing.T) {
	for _, k := range []string{"COLLIE_S3_CA_FILE", "COLLIE_S3_ENDPOINT", "COLLIE_EVIDENCE_SECRET_FILE"} {
		t.Setenv(k, "")
	}
	if s, e := Open(Evidence); s != nil || e != nil {
		t.Fatal("local")
	}
	if _, e := Open("airedale-attachments"); e == nil {
		t.Fatal("foreign")
	}
	for _, url := range []string{"http://localhost", "https://localhost", "https://localhost/path", "https://user@localhost"} {
		t.Setenv("COLLIE_S3_ENDPOINT", url)
		if _, e := Open(Evidence); e == nil {
			t.Fatal("invalid configuration")
		}
	}
	for _, k := range []string{"a/../b", "a//b", "/a/b", "a/b?x", "a/%2e"} {
		if keyPattern.MatchString(k) {
			t.Fatal("unsafe key")
		}
	}
}
func TestMinIO(t *testing.T) {
	if os.Getenv("Q59_LIVE") != "1" {
		t.Skip("isolated loopback MinIO only")
	}
	t.Setenv("COLLIE_S3_ENDPOINT", "https://127.0.0.1:9000")
	ctx := t.Context()
	key := "synthetic/" + rand.Text()
	var stores []*Store
	for _, bucket := range []string{Evidence, Artifacts} {
		s, e := Open(bucket)
		if e != nil {
			t.Fatal(e)
		}
		stores = append(stores, s)
		b := []byte(bucket)
		want := fmt.Sprintf("sha256:%x", sha256.Sum256(b))
		if s.Put(ctx, key, b, "invalid") == nil {
			t.Fatal("write digest")
		}
		if s.Put(ctx, key, b, want) != nil {
			t.Fatal(bucket, "put")
		}
		if s.Put(ctx, key, b, want) != ErrExists {
			t.Fatal(bucket, "overwrite")
		}
		n := int64(len(b))
		if _, e = s.Read(ctx, key, n, want); e != nil {
			t.Fatal(bucket, "get")
		}
		if _, e = s.Read(ctx, key, n, "wrong"); e == nil {
			t.Fatal("digest")
		}
		if _, e = s.Read(ctx, key, n-1, want); e == nil {
			t.Fatal("size")
		}
	}
	for i, s := range stores {
		anon, e := s.client.Get(s.endpoint + "/" + s.bucket + "/" + key)
		if e != nil {
			t.Fatal("anonymous request")
		}
		anon.Body.Close()
		if anon.StatusCode != 403 {
			t.Fatal("public read")
		}
		untrusted, e := Open(s.bucket)
		if e != nil {
			t.Fatal(e)
		}
		untrusted.client.Transport.(*http.Transport).TLSClientConfig.RootCAs = x509.NewCertPool()
		if r, e := untrusted.exchange(ctx, http.MethodGet, key, nil); e == nil {
			r.Body.Close()
			t.Fatal("untrusted TLS")
		}
		cross := *s
		cross.creds = stores[1-i].creds
		for _, m := range []string{http.MethodGet, http.MethodPut} {
			r, e := cross.exchange(ctx, m, key, nil)
			if e != nil {
				t.Fatal(e)
			}
			r.Body.Close()
			if r.StatusCode != 403 {
				t.Fatal(m, r.StatusCode)
			}
		}
	}
}
