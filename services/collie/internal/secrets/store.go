package secrets

import (
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type metadata struct {
	ID       string     `json:"secretId"`
	Provider string     `json:"provider"`
	Version  string     `json:"keyVersion"`
	Rotated  *time.Time `json:"rotatedAt,omitempty"`
}

func (m metadata) tag() string { return `"` + m.ID + "-" + m.Version + `"` }
func (m metadata) aad(org string) string {
	return org + "/" + m.ID + "/" + m.Provider + "/" + m.Version
}

func current(ctx context.Context, tx pgx.Tx, q request, lock string) (metadata, error) {
	var m metadata
	e := tx.QueryRow(ctx, "select id,provider,key_version,rotated_at from secrets where organization_id=$1 and id=$2 "+lock, q.Org, q.ID).Scan(&m.ID, &m.Provider, &m.Version, &m.Rotated)
	if errors.Is(e, pgx.ErrNoRows) {
		return m, status(404)
	}
	return m, e
}

func (p processor) cursor(q request, last string) string {
	return base64.RawURLEncoding.EncodeToString(append([]byte(last), p.mac("page", q.Org, q.User, last)...))
}
func (p processor) read(ctx context.Context, tx pgx.Tx, q request) (result, error) {
	out := result{Status: 200}
	switch q.Operation {
	case "master":
		if q.Org != "" {
			return result{}, status(403)
		}
		version, tag, e := p.master(ctx, tx, "")
		out.Tag = tag
		out.Data, _ = json.Marshal(map[string]string{"keyVersion": version})
		return out, e
	case "read":
		m, e := current(ctx, tx, q, "")
		out.Tag = m.tag()
		out.Data, _ = json.Marshal(m)
		return out, e
	}
	if q.Limit < 1 || q.Limit > 100 {
		return result{}, status(400)
	}
	last := uuid.Nil.String()
	if q.Cursor != "" {
		v, e := base64.RawURLEncoding.DecodeString(q.Cursor)
		if e != nil || len(v) != 68 || p.cursor(q, string(v[:36])) != q.Cursor {
			return result{}, status(400)
		}
		last = string(v[:36])
	}
	rows, e := tx.Query(ctx, "select id,provider,key_version,rotated_at from secrets where organization_id=$1 and id>$2 order by id limit $3", q.Org, last, q.Limit+1)
	if e != nil {
		return result{}, e
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[metadata])
	if e != nil {
		return result{}, e
	}
	var next any
	if len(items) > q.Limit {
		items = items[:q.Limit]
		next = p.cursor(q, items[len(items)-1].ID)
	}
	out.Data, _ = json.Marshal(map[string]any{"items": items, "nextCursor": next})
	return out, nil
}

type reference struct {
	Ref string
	MAC []byte
}

func (p processor) store(ctx context.Context, tx pgx.Tx, q request, f map[string]string) (metadata, error) {
	m := metadata{ID: id(), Provider: f["provider"], Version: id()}
	if q.Org == "" || len(f) != 2 {
		return m, status(422)
	}
	if q.Operation == "rotate" {
		old, e := current(ctx, tx, q, "for update")
		if e != nil {
			return m, e
		}
		if old.tag() != q.Match {
			return m, status(412)
		}
		if old.Provider != m.Provider {
			return m, status(422)
		}
		m.ID = old.ID
	}
	var blob []byte
	var ref *string
	aad := m.aad(q.Org)
	switch m.Provider {
	case "builtin":
		if f["value"] == "" {
			return m, status(422)
		}
		master, _, e := p.master(ctx, tx, "for share")
		if e != nil {
			return m, e
		}
		blob, e = p.seal(master, []byte(aad), []byte(f["value"]))
		if e != nil {
			return m, e
		}
	case "external":
		name := f["secretRef"]
		v, e := p.external(q.Org, name)
		if e != nil {
			return m, e
		}
		defer clear(v)
		raw, _ := json.Marshal(reference{name, p.mac("external", aad, name, base64.StdEncoding.EncodeToString(v))})
		s := string(raw)
		ref = &s
	default:
		return m, status(422)
	}
	if q.Operation == "create" {
		_, e := tx.Exec(ctx, "insert into secrets(id,organization_id,provider,key_version,ciphertext,secret_ref) values($1,$2,$3,$4,$5,$6)", m.ID, q.Org, m.Provider, m.Version, blob, ref)
		return m, e
	}
	_, e := tx.Exec(ctx, `insert into vault_versions(id,organization_id,secret_id,key_version,ciphertext,secret_ref)
 select $3,organization_id,id,key_version,ciphertext,secret_ref from secrets where organization_id=$1 and id=$2`, q.Org, m.ID, id())
	if e != nil {
		return m, e
	}
	e = tx.QueryRow(ctx, `update secrets set key_version=$3,ciphertext=$4,secret_ref=$5,rotated_at=clock_timestamp()
 where organization_id=$1 and id=$2 returning rotated_at`, q.Org, m.ID, m.Version, blob, ref).Scan(&m.Rotated)
	return m, e
}

// resolve is processor-only. The caller must authorize the transaction first.
// Never expose the result through the management transport.
func (p processor) resolve(ctx context.Context, tx pgx.Tx, org, resource, version string) ([]byte, error) {
	m := metadata{ID: resource, Version: version}
	var blob []byte
	var ref *string
	e := tx.QueryRow(ctx, `select provider,ciphertext,secret_ref from secrets where organization_id=$1 and id=$2 and key_version=$3
 union all select s.provider,v.ciphertext,v.secret_ref from vault_versions v join secrets s on s.organization_id=v.organization_id and s.id=v.secret_id
 where v.organization_id=$1 and v.secret_id=$2 and v.key_version=$3`, org, resource, version).Scan(&m.Provider, &blob, &ref)
	if e != nil {
		return nil, unavailable
	}
	if m.Provider == "builtin" {
		return p.open(blob, []byte(m.aad(org)))
	}
	var r reference
	if ref == nil || json.Unmarshal([]byte(*ref), &r) != nil {
		return nil, unavailable
	}
	v, e := p.external(org, r.Ref)
	if e != nil || !hmac.Equal(r.MAC, p.mac("external", m.aad(org), r.Ref, base64.StdEncoding.EncodeToString(v))) {
		clear(v)
		return nil, unavailable
	}
	return v, nil
}
