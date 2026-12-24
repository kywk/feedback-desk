// Package a2a implements outbound external A2A only.
package a2a

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"collie-contracts/routing"
	"collie/internal/agent"
)

const (
	Extension = "urn:collie:external:execution:1"
	limit     = 2 << 20
)

var ErrUnknown = errors.New("external a2a: reconcile before retry")
var segment = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,199}$`)

func digest(b []byte) string    { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func id(parts ...string) string { b, _ := json.Marshal(parts); return digest(b) }

// Config is server-resolved for a single authorized provider version.
// Address is an explicit administrator pin, never resolved from card data.
type Config struct {
	Source, Protocol, Kind, Organization, Workspace, Provider string
	Version                                                   int64
	Endpoint, Service, Alias, AuthScheme                      string
	Address                                                   netip.Addr
	Secret                                                    func(context.Context) (string, error)
	Mode, CardDigest, Dir                                     string
	PublicKey                                                 ed25519.PublicKey
	VerifyEvidence                                            EvidenceCheck
}
type Client struct {
	cfg    Config
	origin string
	http   *http.Client
	roots  *x509.CertPool
}

func New(c Config) (*Client, error) {
	route, ok := routing.Resolve(c.Source, c.Protocol)
	u, err := url.Parse(c.Endpoint)
	if !ok || route.Executor != routing.ExternalA2A || route.ConnectionKind != c.Kind ||
		err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Hostname() == "localhost" ||
		c.Endpoint != "https://"+u.Host+u.Path || strings.ContainsAny(c.Endpoint, "\\%?#") ||
		!c.Address.IsGlobalUnicast() || c.Address.Is4In6() || c.Address.Zone() != "" ||
		c.Secret == nil || (c.AuthScheme != "bearer" && c.AuthScheme != "api_key") || c.Version < 1 || strings.TrimSpace(c.Service) == "" ||
		!slices.Contains([]string{"execution", "consultation", "disabled"}, c.Mode) {
		return nil, agent.ErrDenied
	}
	for _, v := range []string{c.Organization, c.Workspace, c.Provider, c.Alias} {
		if !segment.MatchString(v) {
			return nil, agent.ErrDenied
		}
	}
	if u.Path != "" {
		for _, part := range strings.Split(u.Path[1:], "/") {
			if !segment.MatchString(part) {
				return nil, agent.ErrDenied
			}
		}
	}
	if ip, e := netip.ParseAddr(u.Hostname()); e == nil && ip != c.Address {
		return nil, agent.ErrDenied
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	addr := net.JoinHostPort(c.Address.String(), port)
	c.PublicKey = slices.Clone(c.PublicKey)
	tr := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		}}
	return &Client{cfg: c, origin: "https://" + u.Host, http: &http.Client{Transport: tr, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) formal() bool {
	return c.cfg.Mode == "execution" && len(c.cfg.PublicKey) == ed25519.PublicKeySize && filepath.IsAbs(c.cfg.Dir) && c.cfg.VerifyEvidence != nil
}

func (c *Client) call(ctx context.Context, endpoint, key string, body any, formal bool) ([]byte, error) {
	method := http.MethodGet
	var b []byte
	if body != nil {
		method = http.MethodPost
		var err error
		b, err = json.Marshal(body)
		if err != nil || len(b) > limit {
			return nil, agent.ErrInvalid
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, agent.ErrInvalid
	}
	secret, err := c.cfg.Secret(ctx)
	if err != nil || strings.TrimSpace(secret) == "" || strings.ContainsAny(secret, "\r\n") {
		return nil, agent.ErrDenied
	}
	if c.cfg.AuthScheme == "bearer" {
		req.Header.Set("Authorization", "Bearer "+secret)
	} else {
		req.Header.Set("X-API-Key", secret)
	}
	req.Header.Set("A2A-Version", "1.0")
	if formal {
		req.Header.Set("A2A-Extensions", Extension)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/a2a+json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, ErrUnknown
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, agent.ErrDenied
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, ErrUnknown
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit || !uniqueJSON(raw) {
		return nil, ErrUnknown
	}
	return raw, nil
}

// Reject ambiguous names before decoding either the wire object or signed bytes.
func uniqueJSON(b []byte) bool {
	if !utf8.Valid(b) || !json.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 64 {
			return false
		}
		tok, err := d.Token()
		if err != nil {
			return false
		}
		if tok != json.Delim('{') && tok != json.Delim('[') {
			return true
		}
		seen := map[string]bool{}
		for d.More() {
			if tok == json.Delim('{') {
				k, err := d.Token()
				if err != nil {
					return false
				}
				name := strings.ToLower(k.(string))
				if seen[name] {
					return false
				}
				seen[name] = true
			}
			if !value(depth + 1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return value(0)
}
