package evidence

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// S3Config targets a private bucket on an operator-approved HTTPS origin.
// Supply explicit least-privilege credentials. No ambient provider discovery.
type S3Config struct {
	Endpoint, Region, Bucket, AccessKeyID, SecretAccessKey string
}

type s3 struct {
	cfg    S3Config
	client *http.Client
}

func NewS3(db *sql.DB, cfg S3Config, check Check) (*Store, error) {
	u, err := url.Parse(cfg.Endpoint)
	if db == nil || check == nil || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		cfg.Endpoint != "https://"+u.Host || !regexp.MustCompile("^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$").MatchString(cfg.Bucket) ||
		!regexp.MustCompile("^[a-z0-9-]+$").MatchString(cfg.Region) || !id.MatchString(cfg.AccessKeyID) || cfg.SecretAccessKey == "" {
		return nil, ErrDenied
	}
	client := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Store{db, &s3{cfg, client}, check}, nil
}

func (s *s3) close() error { return nil }

func mac(key []byte, value string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(value))
	return h.Sum(nil)
}

// SigV4 for path-style requests with fixed ASCII names and no query parameters.
func (s *s3) sign(req *http.Request, hash string, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	scope := day + "/" + s.cfg.Region + "/s3/aws4_request"
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", hash)
	headers := "host:" + req.URL.Host + "\n"
	names := "host"
	if req.Method == http.MethodPut {
		req.Header.Set("If-None-Match", "*")
		headers += "if-none-match:*\n"
		names += ";if-none-match"
	}
	headers += "x-amz-content-sha256:" + hash + "\nx-amz-date:" + stamp + "\n"
	names += ";x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{req.Method, req.URL.EscapedPath(), "", headers, names, hash}, "\n")
	message := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + digest(canonical)
	key := []byte("AWS4" + s.cfg.SecretAccessKey)
	for _, part := range strings.Split(scope, "/") {
		key = mac(key, part)
	}
	signature := hex.EncodeToString(mac(key, message))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.cfg.AccessKeyID+"/"+scope+", SignedHeaders="+names+", Signature="+signature)
}

func (s *s3) request(ctx context.Context, method, key, output string) (*http.Response, error) {
	if !hostRef.MatchString(key) {
		return nil, ErrStorage
	}
	req, err := http.NewRequestWithContext(ctx, method, s.cfg.Endpoint+"/"+s.cfg.Bucket+"/"+key, strings.NewReader(output))
	if err != nil {
		return nil, ErrStorage
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-store")
	s.sign(req, digest(output), time.Now())
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, ErrStorage
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, ErrStorage
	}
	return resp, nil
}

func (s *s3) put(ctx context.Context, key, output string) error {
	resp, err := s.request(ctx, http.MethodPut, key, output)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

func (s *s3) get(ctx context.Context, key string, size int64) (string, error) {
	resp, err := s.request(ctx, http.MethodGet, key, "")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.ContentLength >= 0 && resp.ContentLength != size {
		return "", ErrStorage
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, size+1))
	return string(data), err
}
