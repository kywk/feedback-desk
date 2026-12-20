// Package objectstore confines each Collie S3 client to one deployment principal.
package objectstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

const (
	Evidence  = "collie-evidence"
	Artifacts = "collie-artifacts"
)

var ErrExists = errors.New("object already exists")
var unavailable = errors.New("object unavailable")

type Store struct {
	endpoint, bucket string
	creds            aws.Credentials
	client           *http.Client
}

// Open returns nil only for deployments without S3. Never fall back after
// partial configuration, an authorization failure or an ambiguous PUT.
func Open(bucket string) (*Store, error) {
	if bucket != Evidence && bucket != Artifacts {
		return nil, unavailable
	}
	endpoint := os.Getenv("COLLIE_S3_ENDPOINT")
	ca := os.Getenv("COLLIE_S3_CA_FILE")
	file := os.Getenv(strings.ToUpper(strings.ReplaceAll(bucket, "-", "_")) + "_SECRET_FILE")
	if endpoint == "" && ca == "" && file == "" {
		return nil, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || endpoint != "https://"+u.Host {
		return nil, unavailable
	}
	pem, err := os.ReadFile(ca)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(pem) {
		return nil, unavailable
	}
	raw, err := os.ReadFile(file)
	secret := strings.TrimSpace(string(raw))
	if err != nil || len(secret) < 8 || strings.ContainsAny(secret, " \t\r\n") {
		return nil, unavailable
	}
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
		},
	}
	return &Store{endpoint: endpoint, bucket: bucket, creds: aws.Credentials{AccessKeyID: bucket, SecretAccessKey: secret}, client: client}, nil
}

var keyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+(/[a-zA-Z0-9_-]+)+$`)

func (s *Store) exchange(ctx context.Context, method, key string, b []byte) (*http.Response, error) {
	if s == nil || !keyPattern.MatchString(key) || len(key) > 1024 {
		return nil, unavailable
	}
	req, err := http.NewRequestWithContext(ctx, method, s.endpoint+"/"+s.bucket+"/"+key, bytes.NewReader(b))
	if err != nil {
		return nil, unavailable
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(b))
	req.Header.Set("X-Amz-Content-Sha256", sum)
	if method == http.MethodPut {
		req.Header.Set("If-None-Match", "*")
	}
	if v4.NewSigner().SignHTTP(ctx, s.creds, req, sum, "s3", "us-east-1", time.Now().UTC()) != nil {
		return nil, unavailable
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, unavailable
	}
	return resp, nil
}

func (s *Store) validSize(n int64) bool {
	return s != nil && n >= 0 && (s.bucket == Evidence && n <= 16<<20 || s.bucket == Artifacts && n > 0 && n <= 2<<20)
}

func (s *Store) Put(ctx context.Context, key string, b []byte, want string) error {
	if !s.validSize(int64(len(b))) || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != want {
		return unavailable
	}
	resp, err := s.exchange(ctx, http.MethodPut, key, b)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusPreconditionFailed {
		return ErrExists
	}
	if resp.StatusCode != http.StatusOK {
		return unavailable
	}
	return nil
}

func (s *Store) Read(ctx context.Context, key string, size int64, want string) ([]byte, error) {
	if !s.validSize(size) {
		return nil, unavailable
	}
	resp, err := s.exchange(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, unavailable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, size+1))
	if err != nil || ctx.Err() != nil || int64(len(b)) != size || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != want {
		return nil, unavailable
	}
	return b, nil
}
