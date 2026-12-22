package analysisworker

import (
	"bytes"
	"collie-contracts/routing"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	rt "agent-runtime"
	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/verificationagent/remote"
	"github.com/google/uuid"
)

// Deployment-approved PM route and optional independent RD route. No endpoint or secret is taken from task input.
type config struct {
	Alternatives                                                                     []config
	Remote                                                                           remote.Approval
	AllowFallback                                                                    bool
	Connection, Grant                                                                string
	ConnectionVersion, GrantVersion                                                  int64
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
	seen := map[string]bool{}
	listeners := map[string]string{}
	for _, base := range []*config{&c, c.RD} {
		if base == nil {
			continue
		}
		for i := -1; i < len(base.Alternatives); i++ {
			d := base
			if i >= 0 {
				d = &base.Alternatives[i]
				if len(d.Alternatives) > 0 || !maps.Equal(d.Proofs, base.Proofs) {
					return config{}, agent.ErrInvalid
				}
			}
			if d != &c && d.RD != nil || !d.valid() || d.Binding != c.Binding || d.Currency != c.Currency || seen[d.Definition] {
				return config{}, agent.ErrInvalid
			}
			seen[d.Definition] = true
			if d.Listen != "" {
				if prev := listeners[d.Listen]; prev != "" && prev != d.Protocol {
					return config{}, agent.ErrInvalid
				}
				listeners[d.Listen] = d.Protocol
			}
			d.revision = c.revision
		}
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
		return segment.MatchString(c.Target) && c.remote("org", "workspace", "pm").Valid()
	}
	return false
}

func (c config) key(context.Context) (string, error) { return c.Key, nil }
func (c config) matches(r agent.Route) bool {
	route, ok := routing.Resolve(r.Source, r.Protocol)
	if !ok || (route.Executor == routing.Claim) != (r.Instance != "") {
		return false
	}
	if c.Protocol == "a2a_1.0" && !c.Remote.Matches(r) {
		return false
	}
	if c.Protocol != "a2a_1.0" && r.Pin.Version > 0 && (c.Connection == "" || c.Grant == "" || c.Connection != r.Pin.Connection || c.ConnectionVersion != r.Pin.ConnectionVersion || c.Grant != r.Pin.Grant || c.GrantVersion != r.Pin.GrantVersion) {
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

func (c config) remote(org, ws, role string) remote.Config {
	return remote.Config{Approval: c.Remote, Org: org, Workspace: ws, Role: role, Provider: c.Provider, Version: c.Version, Endpoint: c.Endpoint, Alias: c.Target, Parent: c.Parent, PublicKey: c.PublicKey, Key: c.Key, Dir: c.Journal}
}
func (c config) options() []config { return append([]config{c}, c.Alternatives...) }
func (c config) instance() string {
	if len(c.Alternatives) > 0 {
		return ""
	}
	return c.Instance
}
