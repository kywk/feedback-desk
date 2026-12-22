package corgi

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"collie/internal/agent"
	sdk "github.com/whippet/corgi/sdks/go"
)

var b64 = base64.RawURLEncoding.Strict()

func decode(s string) []byte {
	b, err := b64.DecodeString(s)
	if err != nil || b64.EncodeToString(b) != s {
		return nil
	}
	return b
}

func (g *Gateway) pinned(keys sdk.JWKS) (sdk.JWK, error) {
	seen := map[string]bool{}
	var match sdk.JWK
	for _, k := range keys.Keys {
		if k.Kid == "" || seen[k.Kid] {
			return sdk.JWK{}, agent.ErrDenied
		}
		seen[k.Kid] = true
		if bytes.Equal(decode(k.X), g.cfg.PublicKey) {
			if match.Kid != "" || k.Kty != "OKP" || k.Crv != "Ed25519" || k.Use != "" && k.Use != "sig" || k.Alg != "" && k.Alg != "EdDSA" {
				return sdk.JWK{}, agent.ErrDenied
			}
			match = k
		}
	}
	if match.Kid == "" {
		return sdk.JWK{}, agent.ErrDenied
	}
	return match, nil
}

// Fixed Gateway cards contain ASCII property names, strings, booleans,
// arrays and objects. Restrict JCS to this subset, rejecting other values.
func cardPayload(doc sdk.Object) ([]byte, error) {
	delete(doc, "signatures")
	var valid func(any) bool
	valid = func(v any) bool {
		switch x := v.(type) {
		case string:
			return !strings.ContainsAny(x, "\u2028\u2029\ufffd")
		case bool:
			return true
		case []any:
			for _, item := range x {
				if !valid(item) {
					return false
				}
			}
		case map[string]any:
			for k, item := range x {
				for _, r := range k {
					if r > 127 {
						return false
					}
				}
				if !valid(item) {
					return false
				}
			}
		default:
			return false
		}
		return true
	}
	if !valid(map[string]any(doc)) {
		return nil, agent.ErrInvalid
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func verifyCard(raw []byte, key sdk.JWK, a sdk.Agent) (Target, error) {
	var doc sdk.Object
	var c struct {
		Name, Description, Version            string
		DefaultInputModes, DefaultOutputModes []string
		SupportedInterfaces                   []struct{ URL, ProtocolBinding, ProtocolVersion string }
		Capabilities                          struct {
			Extensions []struct {
				URI      string
				Required bool
			}
		}
		Skills []struct {
			ID   string
			Tags []string
		}
		Signatures []map[string]string
	}
	var zero Target
	if json.Unmarshal(raw, &doc) != nil || json.Unmarshal(raw, &c) != nil || len(c.Signatures) != 1 || len(c.Signatures[0]) != 2 {
		return zero, agent.ErrDenied
	}
	sig := c.Signatures[0]
	header := decode(sig["protected"])
	var h sdk.Object
	payload, err := cardPayload(doc)
	if err != nil || !uniqueJSON(header) || json.Unmarshal(header, &h) != nil || len(h) != 3 || h["alg"] != "EdDSA" || h["kid"] != key.Kid || h["typ"] != "JOSE" ||
		!ed25519.Verify(decode(key.X), []byte(sig["protected"]+"."+b64.EncodeToString(payload)), decode(sig["signature"])) {
		return zero, agent.ErrDenied
	}
	// Only the pinned Gateway Bearer scheme is supported.
	schemes := map[string]any{"bearer": map[string]any{"httpAuthSecurityScheme": map[string]any{"scheme": "bearer"}}}
	requirements := []any{map[string]any{"schemes": map[string]any{"bearer": map[string]any{}}}}
	if !reflect.DeepEqual(doc["securitySchemes"], schemes) || !reflect.DeepEqual(doc["securityRequirements"], requirements) {
		return zero, agent.ErrDenied
	}
	if c.Name != a.Alias || c.Version == "" || !slices.Contains(c.DefaultInputModes, "application/json") || !slices.Contains(c.DefaultOutputModes, "application/json") {
		return zero, agent.ErrDenied
	}
	receipt, httpOK := false, false
	for _, e := range c.Capabilities.Extensions {
		if e.URI == sdk.ReceiptURI {
			if receipt {
				return zero, agent.ErrDenied
			}
			receipt = true
		} else if e.Required {
			return zero, agent.ErrDenied
		}
	}
	base := strings.TrimSuffix(a.CardURL, "/.well-known/agent-card.json")
	for _, i := range c.SupportedInterfaces {
		if i.ProtocolVersion != "1.0" {
			return zero, agent.ErrDenied
		}
		switch i.ProtocolBinding {
		case "HTTP+JSON":
			if i.URL != base+"/http/v1" || httpOK {
				return zero, agent.ErrDenied
			}
			httpOK = true
		case "JSONRPC":
			if i.URL != base+"/a2a" {
				return zero, agent.ErrDenied
			}
		default:
			return zero, agent.ErrDenied
		}
	}
	if !receipt || !httpOK || len(c.Skills) != 1 || c.Skills[0].ID != a.Alias {
		return zero, agent.ErrDenied
	}
	return Target{Alias: a.Alias, Name: c.Name, Version: c.Version, Description: c.Description, Capabilities: c.Skills[0].Tags}, nil
}
