package corgi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"collie/internal/agent"
	sdk "github.com/whippet/corgi/sdks/go"
)

// Each operation owns its transport. In particular, recovery fetches the card
// again inside the SDK, so validate it before allowing the subsequent lookup.
type capture struct {
	http.Transport
	raw  []byte
	card func([]byte) error
}

func (c *capture) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := c.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, responseLimit+1))
	if err != nil || len(raw) > responseLimit {
		return nil, ErrUnknown
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if !uniqueJSON(raw) {
			return nil, agent.ErrInvalid
		}
		if strings.HasSuffix(req.URL.Path, "/.well-known/agent-card.json") {
			if c.card == nil || c.card(raw) != nil {
				return nil, agent.ErrDenied
			}
		}
	}
	c.raw = raw
	res.Body = io.NopCloser(bytes.NewReader(raw))
	return res, nil
}

// Reject duplicate fields (including case aliases accepted by Go structs),
// malformed UTF-8, excessive nesting and trailing documents.
func uniqueJSON(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 100 {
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
				name := strings.ToUpper(k.(string))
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

func remoteError(err error) error {
	var p *sdk.ProblemDetail
	if errors.Is(err, agent.ErrDenied) || errors.As(err, &p) && (p.Status == 401 || p.Status == 403) {
		return agent.ErrDenied
	}
	return ErrUnknown
}

func (g *Gateway) client(ctx context.Context) (*sdk.Client, *capture, error) {
	key, err := g.cfg.Key(ctx)
	if err != nil || strings.TrimSpace(key) == "" || strings.TrimSpace(key) != key {
		return nil, nil, agent.ErrDenied
	}
	principal := id(g.binding(), key)
	if g.principal == "" {
		g.principal = principal
	} else if g.principal != principal {
		return nil, nil, agent.ErrDenied
	}
	c := sdk.NewClient(g.cfg.Origin, key)
	tr := &capture{Transport: http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 1 << 16}}
	c.HTTPClient = &http.Client{Transport: tr}
	c.Timeout = 15 * time.Second
	return c, tr, nil
}
