// Package provider checks workspace definitions against live grants and catalog snapshots.
package provider

import (
	"context"
	"errors"
	"slices"
	"strings"

	"airedale/internal/gateway"
	"github.com/jackc/pgx/v5"
)

var ErrDenied = errors.New("agent provider unavailable")

type Candidate struct {
	Connection   gateway.Connection
	Target       gateway.Target
	Role         string
	Capabilities []string
}

// Lookup is for reconciliation only. A disabled binding keeps its remote identity.
// The caller must compare the result to the original attempt before use.
func Lookup(ctx context.Context, tx pgx.Tx, providerID string) (gateway.Connection, error) {
	var c gateway.Connection
	err := tx.QueryRow(ctx, `SELECT organization_id,workspace_id,id,grant_id,kind,protocol,
 coalesce(parent_ref,''),coalesce(subproject_ref,''),connection_version
 FROM providers WHERE id=$1 FOR SHARE`, providerID).Scan(&c.OrganizationID, &c.WorkspaceID, &c.ProviderID, &c.GrantID, &c.Kind, &c.Protocol, &c.ParentRef, &c.SubprojectRef, &c.Version)
	if err != nil {
		return gateway.Connection{}, err
	}
	if c.Version <= 0 {
		return gateway.Connection{}, ErrDenied
	}
	live, err := gateway.Resolve(c)
	if err != nil || !live.Approved || live.Version != c.Version {
		return gateway.Connection{}, ErrDenied
	}
	return live, nil
}

func Resolve(ctx context.Context, tx pgx.Tx, definitionID string) (Candidate, error) {
	var v Candidate
	var pid string
	err := tx.QueryRow(ctx, `SELECT p.id,d.role,d.capabilities,t.item
 FROM agent_definitions d JOIN providers p ON (p.organization_id,p.workspace_id,p.id)=(d.organization_id,d.workspace_id,d.provider_id)
 CROSS JOIN LATERAL jsonb_array_elements(p.catalog) t(item)
 WHERE d.id=$1 AND p.enabled AND p.binding_state='active' AND p.sync_state='ready'
 AND p.dispatch_allowed AND p.last_success_at IS NOT NULL AND t.item->>'alias'=d.target
 AND d.created_at >= coalesce((t.item->>'validFrom')::timestamptz,'-infinity')
 FOR SHARE OF p,d`, definitionID).Scan(&pid, &v.Role, &v.Capabilities, &v.Target)
	if err != nil {
		return Candidate{}, err
	}
	if !Selectable(v.Target, v.Role, v.Capabilities) {
		return Candidate{}, ErrDenied
	}
	v.Connection, err = Lookup(ctx, tx, pid)
	if err != nil {
		return Candidate{}, err
	}
	if v.Connection.Kind == "external" || v.Connection.Kind == "corgi" {
		if v.Connection.Protocol != "a2a_1.0" || v.Target.CardDigest == "" || (v.Connection.CardDigest != "" && v.Connection.CardDigest != v.Target.CardDigest) {
			return Candidate{}, ErrDenied
		}
		v.Connection.CardDigest = v.Target.CardDigest
	}
	return v, nil
}

func Selectable(t gateway.Target, role string, caps []string) bool {
	if t.State != "available" || (t.Mode != "execution" && t.Mode != "consultation") || !slices.Contains(t.Roles, role) {
		return false
	}
	for _, cap := range caps {
		if !slices.Contains(t.Capabilities, cap) {
			return false
		}
	}
	return true
}

// Check the complete snapshot before replacing any previously usable targets.
func ValidCatalog(c gateway.Connection, cat gateway.Catalog) bool {
	if c.Kind != "corgi" && (cat.ParentRef != "" || cat.SubprojectRef != "" || c.ParentRef != "" || c.SubprojectRef != "") {
		return false
	}
	if c.Kind == "corgi" && (cat.ParentRef != c.ParentRef || strings.TrimSpace(cat.SubprojectRef) == "" || (c.SubprojectRef != "" && c.SubprojectRef != cat.SubprojectRef)) {
		return false
	}
	seen := map[string]bool{}
	for _, t := range cat.Targets {
		if strings.TrimSpace(t.Alias) == "" || seen[t.Alias] || strings.TrimSpace(t.Name) == "" ||
			!slices.Contains([]string{"available", "unavailable", "stale", "denied"}, t.State) ||
			!slices.Contains([]string{"execution", "consultation", "disabled"}, t.Mode) ||
			!unique(t.Roles) || !unique(t.Capabilities) {
			return false
		}
		for _, r := range t.Roles {
			if !slices.Contains([]string{"pm", "rd", "reviewer", "qa"}, r) {
				return false
			}
		}
		seen[t.Alias] = true
	}
	return true
}

func unique(values []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if strings.TrimSpace(v) == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
