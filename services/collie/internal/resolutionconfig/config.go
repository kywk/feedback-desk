// Package resolutionconfig binds management to a trusted local policy observer.
package resolutionconfig

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"collie/internal/platform"
	"collie/internal/resolution"
	auto "collie/internal/resolutionauto"
	"collie/internal/source"
	v "collie/internal/verification"
)

type policy struct {
	db      platform.Beginner
	dir     string
	key     ed25519.PublicKey
	sources map[string]fs.FS
	worker  string
}

func FromEnv(db platform.Beginner, reader source.Reader) (resolution.Config, error) {
	c := resolution.ConfigFromEnv(reader)
	dir, raw, endpoint := os.Getenv("COLLIE_RESOLUTION_DIR"), os.Getenv("COLLIE_RESOLUTION_VERIFY_KEY"), os.Getenv("COLLIE_WHIPPET_ORIGIN")
	if dir == "" && raw == "" && endpoint == "" {
		return c, nil
	}
	p, err := fromPolicy(db, c.Sources)
	if err != nil {
		return resolution.Config{}, err
	}
	c.Analyze = p.analyze
	if endpoint != "" {
		// Dedicated origin (checked by whippet.New), no proxy, redirects or reused connections.
		client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 12 * time.Second}
		_, err = auto.Bind(&c, auto.Options{DB: db, Endpoint: endpoint, HTTP: client, Check: p.check, Worker: p.workerFor, RecoveryUser: p.worker})
		if err != nil {
			return resolution.Config{}, err
		}
	}
	return c, nil
}

func digest(value any) string {
	b, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b))
}

// A signature covers the purpose and exact request hash as well as the response.
// Never use user-controlled path components or cache a previous decision.
type envelope[T any] struct {
	Key                   string
	ObservedAt, ExpiresAt time.Time
	Value                 T
}

func read[T any](p policy, now time.Time, purpose string, args ...any) (T, error) {
	var zero T
	key := digest([]any{purpose, args})
	if key == "" {
		return zero, v.ErrDenied
	}
	path := filepath.Join(p.dir, key[7:]+".signed")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return zero, v.ErrDenied
	}
	f, err := os.Open(path)
	if err != nil {
		return zero, v.ErrDenied
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil || len(data) > 1<<20 || len(data) <= ed25519.SignatureSize {
		return zero, v.ErrDenied
	}
	msg := data[ed25519.SignatureSize:]
	var e envelope[T]
	if !ed25519.Verify(p.key, msg, data[:ed25519.SignatureSize]) || json.Unmarshal(msg, &e) != nil || e.Key != key || e.ObservedAt.After(now) || now.Sub(e.ObservedAt) > time.Minute || !now.Before(e.ExpiresAt) || e.ExpiresAt.Sub(e.ObservedAt) > time.Minute {
		return zero, v.ErrDenied
	}
	canonical, err := json.Marshal(e)
	if err != nil || !bytes.Equal(msg, canonical) {
		return zero, v.ErrDenied
	}
	return e.Value, nil
}

func fromPolicy(db platform.Beginner, sources map[string]fs.FS) (policy, error) {
	dir, raw := os.Getenv("COLLIE_RESOLUTION_DIR"), os.Getenv("COLLIE_RESOLUTION_VERIFY_KEY")
	key, err := base64.StdEncoding.DecodeString(raw)
	info, statErr := os.Lstat(dir)
	if err != nil || len(key) != ed25519.PublicKeySize || !filepath.IsAbs(dir) || statErr != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return policy{}, v.ErrDenied
	}
	return policy{db, dir, key, sources, os.Getenv("COLLIE_WORKER_USER")}, nil
}
