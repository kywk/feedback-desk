package sourcesync

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"

	"airedale/internal/platform"
	"airedale/internal/secrets"
	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

// Direct commits the receipt and the authorized snapshot atomically. On
// revocation commit only the fence, never a successful delivery.
func Direct(ctx context.Context, db platform.Database, vault *secrets.Vault, binding, provider string, headers http.Header, raw []byte) (string, error) {
	route, scope, err := source.LookupDirect(binding)
	if err != nil {
		return "", err
	}
	w := worker{db: db, scope: scope, org: route.OrganizationID, ws: route.WorkspaceID, vault: vault}
	var rid string
	var denied bool
	err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		if err := lockWorkspace(ctx, tx, w.org, w.ws); err != nil {
			return err
		}
		b, err := source.Resolve(ctx, tx, w.org, w.ws, binding)
		if err != nil {
			return err
		}
		if !route.Matches(b, provider) {
			return pgx.ErrNoRows
		}
		var verified bool
		err = vault.WithVersion(ctx, tx, w.org, route.SecretRef, route.SecretVersion, func(secret []byte) error {
			verified = authentic(b.Kind, headers, raw, secret)
			return nil
		})
		if err != nil {
			return err
		}
		if !verified {
			return ErrSignature
		}
		event, h, err := parseNative(b, headers, raw)
		if err != nil {
			return err
		}
		proof := fmt.Sprintf("%x", sha256.Sum256(raw))
		var issue tracker.Issue
		err = w.authorized(ctx, tx, b, func(c tracker.Config) error {
			i, err := tracker.Read(ctx, c, h.ExternalID)
			if err != nil {
				return err
			}
			if !h.matches(b.Kind, i) {
				return tracker.ErrConflict
			}
			matched, err := tracker.Matches(ctx, c, i, b.Config)
			if err != nil {
				return err
			}
			if !matched {
				return tracker.ErrDenied
			}
			issue = i
			return nil
		})
		if errors.Is(err, tracker.ErrDenied) {
			denied = true
			return w.fence(ctx, tx, b.ID, h.ExternalID)
		}
		if err != nil {
			return err
		}
		var saved string
		err = tx.QueryRow(ctx, `SELECT r.id,r.request_digest FROM source_deliveries d JOIN operation_receipts r
 ON (r.organization_id,r.workspace_id,r.id)=(d.organization_id,d.workspace_id,d.receipt_id)
 WHERE d.organization_id=$1 AND d.workspace_id=$2 AND d.connection_id=$3 AND d.event_id=$4`, w.org, w.ws, b.ConnectionID, event).Scan(&rid, &saved)
		if err == nil {
			if saved != proof {
				return tracker.ErrConflict
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		if rid != "" {
			return nil
		}
		if _, err = Apply(ctx, tx, w.org, w.ws, b, issue); err != nil {
			return err
		}
		rid, err = receipt(ctx, tx, w.org, w.ws, b.ID, "receive"+provider, b.ConnectionID, event, proof)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO source_deliveries(organization_id,workspace_id,connection_id,event_id,receipt_id)
 VALUES($1,$2,$3,$4,$5)`, w.org, w.ws, b.ConnectionID, event, rid)
		return err
	})
	if err != nil {
		return "", err
	}
	if denied {
		return "", tracker.ErrDenied
	}
	return rid, nil
}
