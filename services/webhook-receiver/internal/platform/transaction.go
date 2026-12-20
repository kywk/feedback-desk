package platform

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// NewID generates a UUIDv7 with a millisecond timestamp and random suffix.
func NewID() pgtype.UUID {
	id := pgtype.UUID{Valid: true}
	rand.Read(id.Bytes[:])
	ms := time.Now().UnixMilli()
	for i := 5; i >= 0; i-- {
		id.Bytes[i] = byte(ms)
		ms >>= 8
	}
	id.Bytes[6] = id.Bytes[6]&0x0f | 0x70
	id.Bytes[8] = id.Bytes[8]&0x3f | 0x80
	return id
}

// WithRoute binds an authenticated route to a fresh transaction on a connection or pool.
// Receiver has no organization, workspace or local user. Never inherit those settings.
func WithRoute(ctx context.Context, db interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}, route pgtype.UUID, fn func(pgx.Tx) error) error {
	if !route.Valid || route.Bytes[6]>>4 != 7 || route.Bytes[8]>>6 != 2 {
		return errors.New("invalid receiver route")
	}
	return pgx.BeginTxFunc(ctx, db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		// set_config(..., true) is parameterized SET LOCAL.
		if _, err := tx.Exec(ctx, `SELECT set_config('app.route_id',$1,true),
            set_config('app.organization_id','',true), set_config('app.workspace_id','',true),
            set_config('app.user_id','',true)`, route.String()); err != nil {
			return err
		}
		return fn(tx)
	})
}
