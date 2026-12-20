package secrets

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type status int

func (s status) Error() string { return http.StatusText(int(s)) }

type processor struct {
	Config
	pool *pgxpool.Pool
}

func Handler(pool *pgxpool.Pool, c Config) (http.Handler, error) {
	if !c.valid() {
		return nil, unavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var ok bool
	if pool.QueryRow(ctx, "select current_user='collie_vault' and session_user=current_user and row_security_active('public.secrets')").Scan(&ok) != nil || !ok {
		return nil, unavailable
	}
	if _, e := pool.Exec(ctx, "insert into vault_master(id,key_version) values($1,'v1') on conflict do nothing", id()); e != nil {
		return nil, unavailable
	}
	var active string
	if pool.QueryRow(ctx, "select key_version from vault_master").Scan(&active) != nil || c.Keys[active] == nil {
		return nil, unavailable
	}
	p := processor{c, pool}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q request
		var res result
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 3<<20)).Decode(&q) == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
			defer cancel()
			var err error
			res, err = p.run(ctx, q)
			if err != nil {
				var code status
				if errors.As(err, &code) {
					res = result{Status: int(code)}
				} else {
					res = result{Status: 503}
				}
			}
		}
		json.NewEncoder(w).Encode(res)
	}), nil
}

func (q request) org() any {
	if q.Org == "" {
		return nil
	}
	return q.Org
}

func (q request) authorize(ctx context.Context, tx pgx.Tx) error {
	var code int
	err := tx.QueryRow(ctx, "select public.vault_authorize($1,$2,$3,$4)", q.User, q.Credential, q.Proof, q.org()).Scan(&code)
	if err != nil {
		return err
	}
	if code != 200 {
		return status(code)
	}
	return nil
}

func (p processor) run(ctx context.Context, q request) (result, error) {
	tx, e := p.pool.Begin(ctx)
	if e != nil {
		return result{}, e
	}
	defer tx.Rollback(ctx)
	var ok bool
	e = tx.QueryRow(ctx, `select current_user='collie_vault' and session_user=current_user and row_security_active('public.secrets')`).Scan(&ok)
	if e != nil || !ok {
		return result{}, unavailable
	}
	if e = q.authorize(ctx, tx); e != nil {
		return result{}, e
	}
	var out result
	switch q.Operation {
	case "master", "read", "list":
		out, e = p.read(ctx, tx, q)
	case "create", "rotate", "switch":
		out, e = p.write(ctx, tx, q)
	default:
		return result{}, status(400)
	}
	if e != nil {
		return result{}, e
	}
	if e = q.authorize(ctx, tx); e != nil {
		return result{}, e
	}
	return out, tx.Commit(ctx)
}

func parse(body []byte) (map[string]string, error) {
	d := json.NewDecoder(bytes.NewReader(body))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return nil, status(400)
	}
	fields := map[string]string{}
	for d.More() {
		k, e := d.Token()
		if e != nil {
			return nil, status(400)
		}
		key, ok := k.(string)
		if !ok {
			return nil, status(400)
		}
		if _, dup := fields[key]; dup {
			return nil, status(400)
		}
		v, e := d.Token()
		s, ok := v.(string)
		if e != nil || !ok || strings.TrimSpace(s) == "" {
			return nil, status(422)
		}
		fields[key] = s
	}
	if _, e := d.Token(); e != nil {
		return nil, status(400)
	}
	return fields, nil
}

func (p processor) write(ctx context.Context, tx pgx.Tx, q request) (result, error) {
	if q.Key == "" {
		return result{}, status(400)
	}
	if q.Operation != "create" && q.Match == "" {
		return result{}, status(428)
	}
	fields, e := parse(q.Body)
	if e != nil {
		return result{}, e
	}
	b, _ := json.Marshal(fields)
	op := p.mac("operation", q.User, q.Org, q.Operation, q.ID, q.Key)
	input := p.mac("input", fmt.Sprintf("%x", op), q.Match, string(b))
	if _, e = tx.Exec(ctx, "select pg_advisory_xact_lock($1)", int64(binary.BigEndian.Uint64(op))); e != nil {
		return result{}, e
	}
	var previous []byte
	out := result{Status: 200}
	e = tx.QueryRow(ctx, "select input_mac,response from vault_receipts where operation_hash=$1", op).Scan(&previous, &out.Data)
	if e == nil {
		if !hmac.Equal(previous, input) {
			return result{}, status(409)
		}
		return out, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return result{}, e
	}
	target := "master-key"
	audit := "insert into system_audit(id,actor_ref,action,target_ref,trace_id,outcome) values($1,$2,$3,$4,$5,'recorded')"
	args := []any{id(), q.User, "vault." + q.Operation, target, id()}
	if q.Operation == "switch" {
		version := fields["targetVersion"]
		if q.Org != "" || len(fields) != 1 || !versionPattern.MatchString(version) || p.Keys[version] == nil {
			return result{}, status(422)
		}
		current, tag, e := p.master(ctx, tx, "for update")
		if e != nil {
			return result{}, e
		}
		if tag != q.Match {
			return result{}, status(412)
		}
		if current == version {
			return result{}, status(422)
		}
		if _, e = tx.Exec(ctx, "update vault_master set key_version=$1", version); e != nil {
			return result{}, e
		}
		out.Data, _ = json.Marshal(map[string]string{"keyVersion": version})
		args[3] = version
	} else {
		m, e := p.store(ctx, tx, q, fields)
		if e != nil {
			return result{}, e
		}
		out.Data, _ = json.Marshal(m)
		audit = "insert into audit_logs(id,actor_ref,action,target_ref,trace_id,outcome,organization_id) values($1,$2,$3,$4,$5,'recorded',$6)"
		args[3] = m.ID
		args = append(args, q.Org)
	}
	if _, e = tx.Exec(ctx, audit, args...); e != nil {
		return result{}, e
	}
	_, e = tx.Exec(ctx, "insert into vault_receipts(operation_hash,organization_id,actor_id,input_mac,response,id) values($1,$2,$3,$4,$5,$6)", op, q.org(), q.User, input, out.Data, id())
	return out, e
}

func (p processor) master(ctx context.Context, tx pgx.Tx, lock string) (string, string, error) {
	var version string
	var revision int64
	e := tx.QueryRow(ctx, "select key_version,row_version from vault_master "+lock).Scan(&version, &revision)
	if e != nil || p.Keys[version] == nil {
		return "", "", unavailable
	}
	return version, fmt.Sprintf(`"master-%d"`, revision), nil
}
