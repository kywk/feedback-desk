package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"
)

var unavailable = errors.New("vault unavailable")
var versionPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var refPattern = regexp.MustCompile(`^[A-Za-z0-9_./:-]+$`)

// Config is injected at startup. External maps approved references
// to immutable, version-specific files mounted by a secret manager.
type Config struct {
	Pool     *pgxpool.Pool `json:"-"`
	MAC      []byte
	Keys     map[string][]byte
	External map[string]map[string]string
}

func (c Config) valid() bool {
	if len(c.MAC) != 32 || len(c.Keys["v1"]) != 32 {
		return false
	}
	seen := map[string]bool{string(c.MAC): true}
	for name, key := range c.Keys {
		if len(key) != 32 || !versionPattern.MatchString(name) || seen[string(key)] {
			return false
		}
		seen[string(key)] = true
	}
	return true
}

func (c Config) mac(v ...string) []byte {
	h := hmac.New(sha256.New, c.MAC)
	json.NewEncoder(h).Encode(v)
	return h.Sum(nil)
}

func aead(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, unavailable
	}
	b, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCMWithRandomNonce(b)
}

type envelope struct {
	Master        string
	Wrapped, Data []byte
}

func (c Config) seal(master string, aad, value []byte) ([]byte, error) {
	kek, e := aead(c.Keys[master])
	if e != nil {
		return nil, e
	}
	dek := make([]byte, 32)
	defer clear(dek)
	rand.Read(dek)
	data, e := aead(dek)
	if e != nil {
		return nil, e
	}
	return json.Marshal(envelope{master, kek.Seal(nil, nil, dek, aad), data.Seal(nil, nil, value, aad)})
}

func (c Config) open(master string, blob, aad []byte) ([]byte, error) {
	var v envelope
	if json.Unmarshal(blob, &v) != nil || v.Master != master {
		return nil, unavailable
	}
	kek, e := aead(c.Keys[v.Master])
	if e != nil {
		return nil, e
	}
	dek, e := kek.Open(nil, nil, v.Wrapped, aad)
	if e != nil {
		return nil, unavailable
	}
	defer clear(dek)
	data, e := aead(dek)
	if e != nil {
		return nil, e
	}
	return data.Open(nil, nil, v.Data, aad)
}

func (c Config) external(org, ref string) ([]byte, error) {
	path := c.External[org][ref]
	if !filepath.IsAbs(path) || !refPattern.MatchString(ref) {
		return nil, ErrInvalid
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, unavailable
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return nil, unavailable
	}
	v, e := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if e != nil || len(v) > 1<<20 || len(bytes.TrimSpace(v)) == 0 {
		clear(v)
		return nil, unavailable
	}
	return v, nil
}
