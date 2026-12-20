package identity

import (
	"context"
	"errors"
	"os"
	"strings"

	"dbcheck"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrVerification = errors.New("database verification failed")
var denied = errors.New("account operation refused")

// Authenticate independently of the app session. Only the verified app pool
// touches business tables. Never accept a claimed actor from command input.
func operator(ctx context.Context, p *pgxpool.Pool) (string, error) {
	manifest := os.Getenv("DB_MANIFEST")
	if manifest == "" {
		manifest = "db/manifest.json"
	}
	if dbcheck.Verify(ctx, p, "collie", manifest) != nil {
		return "", ErrVerification
	}
	cfg := p.Config().ConnConfig.Copy()
	cfg.User = os.Getenv("COLLIE_OPS_USER")
	cfg.Password = os.Getenv("COLLIE_OPS_PASSWORD")
	cfg.RequireAuth = "scram-sha-256"
	if cfg.User == "" || cfg.Password == "" {
		return "unverified", denied
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return "unverified", denied
	}
	defer conn.Close(ctx)
	var actor string
	var allowed bool
	err = p.QueryRow(ctx, `select 'pg:'||r.oid::text,exists(
 select from pg_catalog.pg_auth_members m join pg_catalog.pg_roles g on m.roleid=g.oid
 where m.member=r.oid and g.rolname='collie_account_ops' and not g.rolcanlogin)
 from pg_catalog.pg_stat_activity a join pg_catalog.pg_roles r on a.usesysid=r.oid
 where a.pid=$1 and a.datname=current_database() and r.rolname=$2 and r.rolcanlogin
 and not (r.rolsuper or r.rolbypassrls or r.rolcreaterole or r.rolcreatedb or r.rolreplication)`, int32(conn.PgConn().PID()), cfg.User).Scan(&actor, &allowed)
	if err != nil {
		return "unverified", denied
	}
	if !allowed {
		return actor, denied
	}
	return actor, nil
}

func refuse(ctx context.Context, p *pgxpool.Pool, actor, action string) error {
	if actor == "" {
		return ErrVerification
	}
	_, err := p.Exec(ctx, `insert into system_audit(id,actor_ref,action,target_ref,trace_id,outcome)
 values($1,$2,$3,'account',$4,'denied')`, id(), actor, action, id())
	if err != nil {
		return errors.New("account audit failed")
	}
	return denied
}

// Recover issues a ten-minute secret or consumes it with a replacement password.
func Recover(ctx context.Context, p *pgxpool.Pool, login string, issue bool, code, password string) (string, error) {
	action := "recovery.complete"
	if issue {
		action = "recovery.issue"
	}
	actor, err := operator(ctx, p)
	if err != nil {
		return "", refuse(ctx, p, actor, action)
	}
	var issued string
	err = pgx.BeginTxFunc(ctx, p, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var user string
		if err := tx.QueryRow(ctx, `select id from users where login=$1 and kind='human'
 and disabled_at is null and password_hash is not null for update`, login).Scan(&user); err != nil {
			return err
		}
		if issue {
			issued = secret()
			if _, err := tx.Exec(ctx, "update credentials set revoked_at=clock_timestamp() where user_id=$1 and kind='recovery' and revoked_at is null", user); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `insert into credentials(id,user_id,kind,digest,expires_at)
 values($1,$2,'recovery',$3,clock_timestamp()+interval '10 minutes')`, id(), user, digest(issued)); err != nil {
				return err
			}
		} else {
			if code == "" || len(password) < 12 || len(password) > 4096 || strings.TrimSpace(password) == "" {
				return denied
			}
			tag, err := tx.Exec(ctx, `update credentials set revoked_at=clock_timestamp(),last_used_at=clock_timestamp()
 where user_id=$1 and kind='recovery' and digest=$2 and revoked_at is null and last_used_at is null and expires_at>clock_timestamp()`, user, digest(code))
			if err != nil || tag.RowsAffected() != 1 {
				return denied
			}
			hash, err := HashPassword(password)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "update users set password_hash=$2 where id=$1", user, hash); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "update credentials set revoked_at=clock_timestamp() where user_id=$1 and revoked_at is null", user); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `insert into system_audit(id,actor_ref,action,target_ref,trace_id,outcome)
 values($1,$2,$3,$4,$5,'recorded')`, id(), actor, action, user, id())
		return err
	})
	if err != nil {
		return "", refuse(ctx, p, actor, action)
	}
	return issued, nil
}
