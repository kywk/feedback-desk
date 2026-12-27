package connection

import (
	"context"

	"airedale/internal/secrets"
	"github.com/jackc/pgx/v5"
)

type Grant struct {
	ConnectionID, Kind, Endpoint, InstanceKey   string
	SecretRef, SecretVersion, ResourceRef, Mode string
	Actions                                     []string
	Version, GrantVersion                       int64
}

// Resolve holds both rows and the current secret version until the caller's
// transaction ends. Callers must also check resource, action and saved versions.
func Resolve(ctx context.Context, tx pgx.Tx, org, ws, grantID string) (Grant, error) {
	var g Grant
	err := tx.QueryRow(ctx, `SELECT c.id,c.kind,c.endpoint,c.instance_key,c.secret_id,c.secret_version,
 g.resource_ref,g.mode,g.actions,c.row_version,g.row_version
 FROM connection_grants g JOIN connections c ON c.organization_id=g.organization_id AND c.id=g.connection_id
 WHERE g.organization_id=$1 AND g.workspace_id=$2 AND g.id=$3 AND g.revoked_at IS NULL
 AND c.enabled AND c.instance_key=g.instance_key
 AND (c.private_workspace_id IS NULL OR c.private_workspace_id=g.workspace_id)
 FOR SHARE OF c,g`, org, ws, grantID).Scan(&g.ConnectionID, &g.Kind, &g.Endpoint, &g.InstanceKey, &g.SecretRef, &g.SecretVersion, &g.ResourceRef, &g.Mode, &g.Actions, &g.Version, &g.GrantVersion)
	if err != nil {
		return Grant{}, err
	}
	version, err := secrets.ReferenceVersion(ctx, tx, org, g.SecretRef)
	if err != nil {
		return Grant{}, err
	}
	if version != g.SecretVersion || !Approved(org, g.Kind, g.Endpoint) {
		return Grant{}, pgx.ErrNoRows
	}
	return g, nil
}
