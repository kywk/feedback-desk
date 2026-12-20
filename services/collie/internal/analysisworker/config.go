package analysisworker

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	rt "agent-runtime"
	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/google/uuid"
)

// Deployment-approved PM route and optional independent RD route. No endpoint or secret is taken from task input.
type config struct {
	RD                                                                               *config
	Proofs                                                                           map[string]string
	Binding, Provider, Definition, Instruction, Target, Protocol, Endpoint, Currency string
	Version                                                                          int64
	SummarySHA256                                                                    []string
	Guide, Key, Journal                                                              string
	MaxOutput, InputPrice, OutputPrice, FramingTokens                                int64
	Parent                                                                           string
	PublicKey                                                                        ed25519.PublicKey
	Instance, Listen                                                                 string
	revision                                                                         string
}

func validID(v string) bool {
	id, err := uuid.Parse(v)
	return err == nil && id.Version() == 7 && id.Variant() == uuid.RFC4122 && id.String() == v
}

func private(path string, dir bool) bool {
	f, err := os.Lstat(path)
	return filepath.IsAbs(path) && err == nil && f.Mode().Perm()&0077 == 0 && ((dir && f.IsDir()) || (!dir && f.Mode().IsRegular()))
}

func load(path string) (config, error) {
	var c config
	if !private(path, false) {
		return c, agent.ErrDenied
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || !c.valid() {
		return config{}, agent.ErrInvalid
	}
	c.revision = fmt.Sprintf("%x", sha256.Sum256(b))
	if d := c.RD; d != nil {
		if d.RD != nil || !d.valid() || d.Binding != c.Binding || d.Currency != c.Currency || d.Definition == c.Definition || (d.Listen != "" && c.Listen != "" && (d.Listen != c.Listen || d.Protocol != c.Protocol)) {
			return config{}, agent.ErrInvalid
		}
		d.revision = c.revision
	}
	return c, nil
}

var segment = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,199}$`)

func (c config) valid() bool {
	for _, v := range []string{c.Binding, c.Provider, c.Definition, c.Instruction} {
		if !validID(v) {
			return false
		}
	}
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || c.Version < 1 || strings.TrimSpace(c.Target) == "" || strings.TrimSpace(c.Currency) == "" || len(c.SummarySHA256) == 0 {
		return false
	}
	for _, s := range c.SummarySHA256 {
		if b, err := hex.DecodeString(s); err != nil || len(b) != 32 || s != strings.ToLower(s) {
			return false
		}
	}
	if c.Protocol == "mcp" || c.Protocol == "bridge" {
		a, err := netip.ParseAddrPort(c.Listen)
		return strings.HasPrefix(c.Listen, "127.0.0.1:") && err == nil && a.Port() > 0 && validID(c.Instance) && c.Key == ""
	}
	if c.Listen != "" || c.Instance != "" || !private(c.Journal, true) || strings.TrimSpace(c.Key) == "" || strings.ContainsAny(c.Key, "\r\n") {
		return false
	}
	switch c.Protocol {
	case "responses", "chat_completions":
		return strings.TrimSpace(c.Guide) != "" && c.MaxOutput > 0 && c.InputPrice > 0 && c.OutputPrice > 0 && c.FramingTokens > 0 && c.FramingTokens <= 1<<30
	case "a2a_1.0":
		return c.Endpoint == "https://"+u.Host && segment.MatchString(c.Parent) && segment.MatchString(c.Target) && len(c.PublicKey) == ed25519.PublicKeySize
	}
	return false
}

func (c config) key(context.Context) (string, error) { return c.Key, nil }
func (c config) matches(r agent.Route) bool {
	switch c.Protocol {
	case "responses", "chat_completions":
		if r.Source != "managed" {
			return false
		}
	case "a2a_1.0":
		if r.Source != "corgi" {
			return false
		}
	case "mcp", "bridge":
		if r.Source != "external" {
			return false
		}
	default:
		return false
	}
	return r.Provider == c.Provider && r.ProviderVersion == c.Version && r.Definition == c.Definition && r.Target == c.Target && r.Protocol == c.Protocol && r.Instance == c.Instance && r.Instruction == c.Instruction && len(r.Knowledge) == 0
}
func (c config) Resolve(_ context.Context, _ platform.Scope, r agent.Route) (rt.Config, string, error) {
	if r.Source != "managed" || !c.matches(r) {
		return rt.Config{}, "", agent.ErrDenied
	}
	return rt.Config{BaseURL: c.Endpoint, Model: c.Target, Protocol: c.Protocol, Currency: c.Currency, MaxTurns: 1, MaxOutput: c.MaxOutput, InputPrice: c.InputPrice, OutputPrice: c.OutputPrice, Capabilities: []string{"text"}, Key: c.key,
		Bound: func(_ string, b []byte) (int64, error) { return int64(len(b)) + c.FramingTokens, nil }}, c.Guide, nil
}
func (config) Knowledge(context.Context, platform.Scope, string) (string, error) {
	return "", agent.ErrDenied
}
