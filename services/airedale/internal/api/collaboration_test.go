package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func localStorage(t *testing.T) {
	var files sync.Map
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/synthetic/") || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.Header.Get("X-Amz-Date") == "" {
			w.WriteHeader(403)
			return
		}
		if r.Method == "PUT" {
			b, err := io.ReadAll(r.Body)
			if err != nil || digest(string(b)) != r.Header.Get("X-Amz-Content-Sha256") {
				w.WriteHeader(400)
				return
			}
			files.Store(r.URL.Path, b)
			return
		}
		v, ok := files.Load(r.URL.Path)
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Write(v.([]byte))
	}))
	t.Cleanup(s.Close)
	t.Setenv("AIREDALE_S3_ENDPOINT", s.URL)
	t.Setenv("AIREDALE_S3_BUCKET", "synthetic")
	t.Setenv("AIREDALE_S3_REGION", "local")
	t.Setenv("AIREDALE_S3_ACCESS_KEY", token())
	t.Setenv("AIREDALE_S3_SECRET_KEY", token())
}
