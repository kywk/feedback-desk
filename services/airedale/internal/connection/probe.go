package connection

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"time"
)

type Result struct {
	Health, Reason string
	Checks         map[string]string
}

func UnknownChecks() map[string]string {
	return map[string]string{"transport": "unknown", "identity": "unknown", "discover": "unknown", "invoke": "unknown", "read": "unknown", "cancel": "unknown", "createSubproject": "unknown"}
}

// Probe makes one read-only request. A successful GET does not establish
// identity, invocation rights, or any other provider-specific capability.
func Probe(ctx context.Context, org, kind, endpoint, scheme string, secret []byte) Result {
	return probe(ctx, org, kind, endpoint, scheme, secret, nil)
}

func probe(ctx context.Context, org, kind, endpoint, scheme string, secret []byte, config *tls.Config) Result {
	r := Result{"failed", "denied", UnknownChecks()}
	r.Checks["transport"] = "denied"
	ip := approvedIP(org, kind, endpoint)
	if ip == "" || len(secret) == 0 {
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return r
	}
	switch scheme {
	case "api_key":
		req.Header.Set("X-API-Key", string(secret))
	case "", "bearer":
		req.Header.Set("Authorization", "Bearer "+string(secret))
	default:
		return r
	}
	port := req.URL.Port()
	if port == "" {
		port = "443"
	}
	transport := &http.Transport{
		TLSClientConfig: config, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32768,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
		},
	}
	// RoundTrip never follows Location or reads cookies from a jar.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		r.Reason = "unavailable"
		r.Checks["transport"] = "unavailable"
		if errors.Is(err, context.DeadlineExceeded) {
			r.Reason = "timeout"
		}
		return r
	}
	defer resp.Body.Close()
	r.Checks["transport"] = "allowed"
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		r.Health, r.Reason = "healthy", ""
	case resp.StatusCode == 401 || resp.StatusCode == 403:
		r.Reason = "unauthorized"
		r.Checks["identity"] = "denied"
	case resp.StatusCode >= 500 || resp.StatusCode == 429:
		r.Reason = "unavailable"
	}
	return r
}
