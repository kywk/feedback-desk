package identity

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Bootstrap(ctx context.Context, pool *pgxpool.Pool, login, password string) (string, error) {
	actor, err := operator(ctx, pool)
	if err != nil {
		return "", refuse(ctx, pool, actor, "bootstrap")
	}
	result, err := bootstrap(ctx, pool, login, password, actor)
	if err != nil {
		return "", refuse(ctx, pool, actor, "bootstrap")
	}
	return result, nil
}

func bootstrap(ctx context.Context, pool *pgxpool.Pool, login, password, actor string) (string, error) {
	if blank(login) || len(password) < 12 {
		return "", status(400)
	}
	hash, e := HashPassword(password)
	if e != nil {
		return "", e
	}
	tx, e := begin(ctx, pool)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "select pg_advisory_xact_lock(740204)"); e != nil {
		return "", e
	}
	var used bool
	if e = tx.QueryRow(ctx, "select exists(select from users) or exists(select from organizations)").Scan(&used); e != nil {
		return "", e
	}
	if used {
		return "", status(409)
	}
	u, o := id(), id()
	if e = scope(ctx, tx, u, o, ""); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, "insert into users(id,kind,login,display_name,password_hash,platform_admin) values($1,'human',$2,$2,$3,true)", u, login, hash); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, "insert into organizations(id,slug,name,state) values($1,'default','Default','active')", o); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, "insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'admin','active')", id(), o, u); e != nil {
		return "", e
	}
	if e = audit(ctx, tx, actor, "bootstrap", u, id()); e != nil {
		return "", e
	}
	return o, tx.Commit(ctx)
}
