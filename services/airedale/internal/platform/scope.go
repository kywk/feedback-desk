// Package platform manages Airedale's transaction-local tenant context.
package platform

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// NewID produces a random UUIDv7 with millisecond precision.
func NewID() pgtype.UUID {
	var id pgtype.UUID
	binary.BigEndian.PutUint64(id.Bytes[:8], uint64(time.Now().UnixMilli())<<16)
	rand.Read(id.Bytes[6:])
	id.Bytes[6] = id.Bytes[6]&15 | 0x70
	id.Bytes[8] = id.Bytes[8]&63 | 0x80
	id.Valid = true
	return id
}

type Scope struct {
	OrganizationID, WorkspaceID, UserID pgtype.UUID
}

type Database interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

// WithScope accepts only authenticated scope IDs. The caller still verifies
// live membership, source access and optimistic row versions inside fn.
func WithScope(ctx context.Context, db Database, s Scope, fn func(pgx.Tx) error) error {
	for _, id := range []pgtype.UUID{s.OrganizationID, s.WorkspaceID, s.UserID} {
		if !id.Valid || id.Bytes[6]>>4 != 7 || id.Bytes[8]>>6 != 2 {
			return errors.New("invalid Airedale scope")
		}
	}
	return pgx.BeginTxFunc(ctx, db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// set_config(..., true) is parameterized SET LOCAL. Routes belong to Receiver.
		_, err := tx.Exec(ctx, `SELECT set_config('app.organization_id',$1,true),
 set_config('app.workspace_id',$2,true), set_config('app.user_id',$3,true),
 set_config('app.route_id','',true), set_config('TimeZone','UTC',true)`,
			s.OrganizationID.String(), s.WorkspaceID.String(), s.UserID.String())
		if err != nil {
			return err
		}
		return fn(tx)
	})
}
