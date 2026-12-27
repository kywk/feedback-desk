// Package externalaccount verifies source identities and resolves live personal credentials.
package externalaccount

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"airedale/internal/connection"
	"airedale/internal/secrets"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Verify returns the signed issue time so a revoked proof cannot rebind the account.
// The independent verifier signs the JSON array after checking source ownership.
func Verify(org, ws, user, cid, instance, externalID, proof string, now time.Time) (time.Time, bool) {
	stamp, encoded, _ := strings.Cut(proof, ".")
	issued, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || stamp != strconv.FormatInt(issued, 10) || issued > now.Unix() || issued <= now.Unix()-300 {
		return time.Time{}, false
	}
	b64 := base64.RawURLEncoding.Strict()
	key, err := b64.DecodeString(os.Getenv("AIREDALE_EXTERNAL_VERIFIER_KEY"))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return time.Time{}, false
	}
	sig, err := b64.DecodeString(encoded)
	if err != nil || len(sig) != ed25519.SignatureSize || b64.EncodeToString(sig) != encoded {
		return time.Time{}, false
	}
	payload, _ := json.Marshal([]string{"airedale.external.v1", org, ws, user, cid, instance, externalID, stamp})
	return time.Unix(issued, 0), ed25519.Verify(key, payload, sig)
}

// Resolve requires a current workspace read grant. Callers accessing an issue
// must also authorize the specific source binding, project and action.
func Resolve(ctx context.Context, tx pgx.Tx, org, ws, cid string) (connection.Grant, error) {
	var gid string
	err := tx.QueryRow(ctx, `SELECT g.id FROM connection_grants g JOIN connections c
 ON c.organization_id=g.organization_id AND c.id=g.connection_id AND c.instance_key=g.instance_key
 WHERE g.organization_id=$1 AND g.workspace_id=$2 AND g.connection_id=$3
 AND c.kind IN ('jira','gitlab') AND g.revoked_at IS NULL AND 'read'=ANY(g.actions)
 ORDER BY g.id LIMIT 1 FOR SHARE OF c,g`, org, ws, cid).Scan(&gid)
	if err != nil {
		return connection.Grant{}, err
	}
	return connection.Resolve(ctx, tx, org, ws, gid)
}

func identities(ctx context.Context, tx pgx.Tx, org, ws, member, cid, instance string) ([]string, connection.Grant, error) {
	g, err := Resolve(ctx, tx, org, ws, cid)
	if err != nil {
		return nil, g, err
	}
	if instance != g.InstanceKey {
		return nil, g, pgx.ErrNoRows
	}
	rows, err := tx.Query(ctx, `SELECT a.external_user_id FROM external_accounts a
 JOIN workspace_members m ON m.organization_id=a.organization_id AND m.workspace_id=a.workspace_id AND m.id=a.member_id
 JOIN organization_members o ON o.organization_id=m.organization_id AND o.id=m.member_id
 JOIN users u ON u.id=o.user_id
 WHERE a.organization_id=$1 AND a.workspace_id=$2 AND a.member_id=$3 AND a.connection_id=$4
 AND a.instance_key=$5 AND a.revoked_at IS NULL AND a.verified_at IS NOT NULL
 AND m.state='active' AND o.state='active' AND u.disabled_at IS NULL AND u.kind='human'
 ORDER BY a.external_user_id FOR SHARE OF a,m,o,u`, org, ws, member, cid, instance)
	if err != nil {
		return nil, g, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return ids, g, err
}

func IDs(ctx context.Context, tx pgx.Tx, org, ws, member, cid, instance string) ([]string, error) {
	ids, _, err := identities(ctx, tx, org, ws, member, cid, instance)
	return ids, err
}

type credential struct {
	OrganizationID, WorkspaceID, ConnectionID, InstanceKey, ExternalUserID, SecretRef, SecretVersion string
}

func personalSecret(org, ws, cid, instance, actor, serviceRef string) (credential, error) {
	var refs []credential
	if json.Unmarshal([]byte(os.Getenv("AIREDALE_EXTERNAL_CREDENTIALS")), &refs) != nil {
		return credential{}, pgx.ErrNoRows
	}
	var found credential
	for _, r := range refs {
		if r.OrganizationID != org || r.WorkspaceID != ws || r.ConnectionID != cid || r.InstanceKey != instance || r.ExternalUserID != actor {
			continue
		}
		var ref pgtype.UUID
		if found.SecretRef != "" || ref.Scan(r.SecretRef) != nil || ref.String() != r.SecretRef || r.SecretVersion == "" || strings.EqualFold(r.SecretRef, serviceRef) {
			return credential{}, pgx.ErrNoRows
		}
		found = r
	}
	if found.SecretRef == "" {
		return credential{}, pgx.ErrNoRows
	}
	// Do not disclose a token to a second site even if its user ID matches.
	for _, r := range refs {
		if r.OrganizationID == org && strings.EqualFold(r.SecretRef, found.SecretRef) && (r.InstanceKey != instance || r.ConnectionID != cid || r.ExternalUserID != actor) {
			return credential{}, pgx.ErrNoRows
		}
	}
	return found, nil
}

// WithToken never falls back to a service identity. The tracker must verify
// actorID against its authenticated user before operating on the source.
func WithToken(ctx context.Context, tx pgx.Tx, vault *secrets.Vault, org, ws, member, cid, instance string, use func(actorID string, token []byte) error) error {
	ids, g, err := identities(ctx, tx, org, ws, member, cid, instance)
	if err != nil {
		return err
	}
	if len(ids) != 1 || use == nil {
		return pgx.ErrNoRows
	}
	ref, err := personalSecret(org, ws, cid, instance, ids[0], g.SecretRef)
	if err != nil {
		return err
	}
	return vault.WithVersion(ctx, tx, org, ref.SecretRef, ref.SecretVersion, func(raw []byte) error { return use(ids[0], raw) })
}
