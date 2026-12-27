// Package source authorizes external bindings inside the caller's transaction.
package source

import (
	"context"
	"encoding/json"
	"os"
	"slices"

	"airedale/internal/connection"
	"airedale/internal/secrets"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

type Binding struct {
	Grant                                       connection.Grant
	ID, Kind, GrantID, ProjectRef, ConnectionID string
	Version                                     int64
	Config                                      json.RawMessage
}

// Resolve locks the live binding and its original grant. The caller still
// checks saved versions, user identity and live project/issue permissions.
func Resolve(ctx context.Context, tx pgx.Tx, org, ws, bindingID string) (Binding, error) {
	b := Binding{ID: bindingID}
	err := tx.QueryRow(ctx, `SELECT kind,grant_id,connection_id,project_ref,row_version,config
 FROM source_bindings WHERE organization_id=$1 AND workspace_id=$2 AND id=$3
 AND kind IN ('jira','gitlab') AND enabled AND deleted_at IS NULL FOR SHARE`, org, ws, bindingID).
		Scan(&b.Kind, &b.GrantID, &b.ConnectionID, &b.ProjectRef, &b.Version, &b.Config)
	if err != nil {
		return Binding{}, err
	}
	return Authorize(ctx, tx, org, ws, b)
}

// Authorize also checks proposed configurations before creation or update.
// A successful transport probe alone grants no project or write permissions.
func Authorize(ctx context.Context, tx pgx.Tx, org, ws string, b Binding) (Binding, error) {
	g, err := connection.Resolve(ctx, tx, org, ws, b.GrantID)
	if err != nil {
		return Binding{}, err
	}
	if g.ConnectionID != b.ConnectionID || g.Kind != b.Kind || g.ResourceRef != b.ProjectRef {
		return Binding{}, pgx.ErrNoRows
	}
	var config struct {
		Mode        string
		Permissions struct{ Level string }
		Native      struct{ Deployment, Ingress, VerifySecretRef string }
	}
	project := tracker.Config{Kind: g.Kind, Project: b.ProjectRef}
	if !project.ValidProject() || json.Unmarshal(b.Config, &config) != nil ||
		!allows(g, config.Mode, config.Permissions.Level) ||
		!tracker.ValidDeployment(g.Kind, g.Endpoint, config.Native.Deployment) {
		return Binding{}, pgx.ErrNoRows
	}
	var healthy bool
	err = tx.QueryRow(ctx, `SELECT true FROM connections WHERE organization_id=$1 AND id=$2 AND health='healthy'
 AND checked_at IS NOT NULL AND checks->>'transport'='allowed' FOR SHARE`, org, g.ConnectionID).Scan(&healthy)
	if err != nil {
		return Binding{}, err
	}
	b.Grant = g
	if config.Mode != "api" {
		if err := verifyHook(ctx, tx, org, ws, b, config.Native.Ingress, config.Native.VerifySecretRef); err != nil {
			return Binding{}, err
		}
	} else if config.Native.Ingress != "" || config.Native.VerifySecretRef != "" {
		return Binding{}, pgx.ErrNoRows
	}
	return b, nil
}

func allows(g connection.Grant, mode, level string) bool {
	has := func(action string) bool { return slices.Contains(g.Actions, action) }
	if !has("read") || (g.Mode != "hybrid" && g.Mode != mode) {
		return false
	}
	switch mode {
	case "api":
		if !has("sync") {
			return false
		}
	case "webhook":
		if !has("webhook") {
			return false
		}
	case "hybrid":
		if !has("sync") || !has("webhook") {
			return false
		}
	default:
		return false
	}
	switch level {
	case "read":
		return true
	case "comment":
		return has("comment")
	case "update":
		return has("comment") && has("update")
	default:
		return false // The grant vocabulary has no transition action.
	}
}

// Vault references are organization-wide. Knowledge of a UUID does not
// authorize a workspace to use that secret as a webhook verifier.
type hookGrant struct {
	OrganizationID, WorkspaceID, ConnectionID, InstanceKey, ProjectRef, Ingress, SecretRef, SecretVersion string
}

func verifyHook(ctx context.Context, tx pgx.Tx, org, ws string, b Binding, ingress, ref string) error {
	var grants []hookGrant
	if (ingress != "direct" && ingress != "receiver") || ref == "" || ref == b.Grant.SecretRef ||
		json.Unmarshal([]byte(os.Getenv("AIREDALE_SOURCE_VERIFIERS")), &grants) != nil {
		return pgx.ErrNoRows
	}
	var version string
	for _, g := range grants {
		if g.OrganizationID != org || g.SecretRef != ref {
			continue
		}
		if version != "" || g.WorkspaceID != ws || g.ConnectionID != b.ConnectionID || g.InstanceKey != b.Grant.InstanceKey ||
			g.ProjectRef != b.ProjectRef || g.Ingress != ingress || g.SecretVersion == "" {
			return pgx.ErrNoRows
		}
		version = g.SecretVersion
	}
	if version == "" {
		return pgx.ErrNoRows
	}
	current, err := secrets.ReferenceVersion(ctx, tx, org, ref)
	if err != nil {
		return err
	}
	if current != version {
		return pgx.ErrNoRows
	}
	return nil
}
