package source

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"unicode/utf8"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// DirectRoute is selected only by an explicitly provisioned binding. The
// binding itself is the service actor, never a member from the notification.
type DirectRoute struct {
	hookGrant
	BindingID string
}

func LookupDirect(binding string) (DirectRoute, platform.Scope, error) {
	var routes []DirectRoute
	var route DirectRoute
	var s platform.Scope
	raw := []byte(os.Getenv("AIREDALE_SOURCE_VERIFIERS"))
	if !UniqueJSON(raw) || json.Unmarshal(raw, &routes) != nil {
		return route, s, pgx.ErrNoRows
	}
	for _, r := range routes {
		if !strings.EqualFold(r.BindingID, binding) {
			continue
		}
		if route.BindingID != "" || r.Ingress != "direct" || r.BindingID != binding || r.SecretRef == "" || r.SecretVersion == "" {
			return DirectRoute{}, s, pgx.ErrNoRows
		}
		route = r
	}
	if route.BindingID == "" || s.OrganizationID.Scan(route.OrganizationID) != nil || s.WorkspaceID.Scan(route.WorkspaceID) != nil || s.UserID.Scan(route.BindingID) != nil ||
		s.OrganizationID.String() != route.OrganizationID || s.WorkspaceID.String() != route.WorkspaceID || s.UserID.String() != binding {
		return DirectRoute{}, platform.Scope{}, pgx.ErrNoRows
	}
	return route, s, nil
}

func (r DirectRoute) Matches(b Binding, provider string) bool {
	var cfg struct {
		Mode   string
		Native struct{ Ingress, VerifySecretRef string }
	}
	return b.ID == r.BindingID && b.Kind == provider && b.ConnectionID == r.ConnectionID && b.ProjectRef == r.ProjectRef && b.Grant.InstanceKey == r.InstanceKey &&
		json.Unmarshal(b.Config, &cfg) == nil && (cfg.Mode == "webhook" || cfg.Mode == "hybrid") && cfg.Native.Ingress == "direct" && cfg.Native.VerifySecretRef == r.SecretRef
}

// UniqueJSON rejects ambiguous keys even inside ignored extension fields.
func UniqueJSON(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var visit func(int) bool
	visit = func(depth int) bool {
		if depth > 64 {
			return false
		}
		token, err := d.Token()
		if err != nil {
			return false
		}
		if token != json.Delim('{') && token != json.Delim('[') {
			return true
		}
		seen := map[string]bool{}
		for d.More() {
			if token == json.Delim('{') {
				k, _ := d.Token()
				key := strings.ToLower(k.(string))
				if seen[key] {
					return false
				}
				seen[key] = true
			}
			if !visit(depth + 1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return visit(0)
}
