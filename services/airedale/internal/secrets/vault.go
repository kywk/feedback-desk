package secrets

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrInvalid = errors.New("invalid vault input")

type Vault struct{ config Config }

const readerCheck = `SELECT current_user='airedale_vault' AND session_user=current_user
 AND row_security_active('public.vault_versions')
 AND has_table_privilege('public.vault_versions','SELECT')
 AND NOT has_any_column_privilege('public.vault_versions','INSERT,UPDATE')
 AND NOT has_table_privilege('public.vault_versions','DELETE,TRUNCATE')`

func New(c Config) (*Vault, error) {
	if c.Pool == nil || !c.valid() {
		return nil, unavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ok bool
	if c.Pool.QueryRow(ctx, readerCheck).Scan(&ok) != nil || !ok {
		return nil, unavailable
	}
	c.MAC = bytes.Clone(c.MAC)
	c.Keys = maps.Clone(c.Keys)
	for k, v := range c.Keys {
		c.Keys[k] = bytes.Clone(v)
	}
	c.External = maps.Clone(c.External)
	for k, v := range c.External {
		c.External[k] = maps.Clone(v)
	}
	return &Vault{c}, nil
}

func (v *Vault) HasKey(version string) bool {
	return v != nil && len(v.config.Keys[version]) == 32
}

// Proof binds the write-only input to one actor, target and idempotency key.
func (v *Vault) Proof(actor, op, target, key, provider, value string) string {
	return base64.RawURLEncoding.EncodeToString(v.config.mac("input", actor, op, target, key, provider, value))
}

type reference struct {
	Ref string
	MAC []byte
}

func (c Config) encode(org, provider, aad, value string) ([]byte, error) {
	switch provider {
	case "builtin":
		return []byte(value), nil
	case "external":
		raw, err := c.external(org, value)
		if err != nil {
			return nil, err
		}
		defer clear(raw)
		return json.Marshal(reference{value, c.mac("external", aad, value, base64.StdEncoding.EncodeToString(raw))})
	}
	return nil, ErrInvalid
}

func (c Config) decode(org, provider, aad string, plain []byte) ([]byte, error) {
	if provider == "builtin" {
		return plain, nil
	}
	defer clear(plain)
	var r reference
	if provider != "external" || json.Unmarshal(plain, &r) != nil {
		return nil, unavailable
	}
	raw, err := c.external(org, r.Ref)
	if err != nil || !hmac.Equal(r.MAC, c.mac("external", aad, r.Ref, base64.StdEncoding.EncodeToString(raw))) {
		clear(raw)
		return nil, unavailable
	}
	return raw, nil
}

func binding(org, id, provider, version, master string) string {
	return org + "/" + id + "/" + provider + "/" + version + "/" + master
}

// Append only writes ciphertext through the caller's authorized app transaction.
func (v *Vault) Append(ctx context.Context, tx pgx.Tx, org, id, provider, version, value string) error {
	var master string
	if tx.QueryRow(ctx, "SELECT key_version FROM vault_master WHERE singleton FOR SHARE").Scan(&master) != nil || !v.HasKey(master) {
		return unavailable
	}
	aad := binding(org, id, provider, version, master)
	plain, err := v.config.encode(org, provider, aad, value)
	if err != nil {
		return err
	}
	defer clear(plain)
	blob, err := v.config.seal(master, []byte(aad), plain)
	if err != nil {
		return unavailable
	}
	_, err = tx.Exec(ctx, `INSERT INTO vault_versions(organization_id,secret_id,key_version,master_version,ciphertext) VALUES($1,$2,$3,$4,$5)`, org, id, version, master, blob)
	return err
}

// ReferenceVersion pins the current version after the caller checks live
// organization or workspace grants in this same transaction.
func ReferenceVersion(ctx context.Context, tx pgx.Tx, org, secretID string) (string, error) {
	var version string
	err := tx.QueryRow(ctx, `SELECT key_version FROM vault_secrets WHERE organization_id=$1 AND id=$2 FOR SHARE`, org, secretID).Scan(&version)
	return version, err
}

// WithVersion requires a live authorization held by tx for this exact reference.
// Only the current committed version is visible. Never return the bytes to the transport.
func (v *Vault) WithVersion(ctx context.Context, tx pgx.Tx, org, secretID, version string, use func([]byte) error) error {
	if v == nil || v.config.Pool == nil || use == nil {
		return unavailable
	}
	var provider, user string
	if tx.QueryRow(ctx, `SELECT provider,scope_id('user_id')::text FROM vault_secrets
 WHERE organization_id=$1 AND id=$2 AND key_version=$3 FOR SHARE`, org, secretID, version).Scan(&provider, &user) != nil {
		return unavailable
	}
	var blob []byte
	var master string
	err := pgx.BeginTxFunc(ctx, v.config.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(reader pgx.Tx) error {
		var ok bool
		if reader.QueryRow(ctx, readerCheck).Scan(&ok) != nil || !ok {
			return unavailable
		}
		if _, err := reader.Exec(ctx, `SELECT set_config('app.organization_id',$1,true),set_config('app.user_id',$2,true)`, org, user); err != nil {
			return err
		}
		return reader.QueryRow(ctx, `SELECT master_version,ciphertext FROM public.vault_versions
 WHERE organization_id=$1 AND secret_id=$2 AND key_version=$3`, org, secretID, version).Scan(&master, &blob)
	})
	if err != nil {
		return unavailable
	}
	aad := binding(org, secretID, provider, version, master)
	plain, err := v.config.open(master, blob, []byte(aad))
	if err != nil {
		return unavailable
	}
	raw, err := v.config.decode(org, provider, aad, plain)
	if err != nil {
		return unavailable
	}
	defer clear(raw)
	if use(raw) != nil {
		return unavailable
	}
	return nil
}

func (v *Vault) Cursor(org, user, id string) string {
	return id + "." + base64.RawURLEncoding.EncodeToString(v.config.mac("page", org, user, id))
}
