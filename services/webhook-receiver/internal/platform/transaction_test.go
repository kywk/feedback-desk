package platform

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestReceiver(t *testing.T) {
	port := os.Getenv("T03_PORT")
	if port == "" {
		t.Skip("run sh db/test.sh with a fresh cluster")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, "host=127.0.0.1 dbname=receiver user=receiver_app sslmode=disable port="+port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var a, b pgtype.UUID
	if err := conn.QueryRow(ctx, `SELECT a.id,b.id FROM routes a, routes b WHERE a.connection_ref='a' AND b.connection_ref='b'`).Scan(&a, &b); err != nil {
		t.Fatal(err)
	}

	run := func(route pgtype.UUID, code, sql string, args ...any) {
		t.Helper()
		err := WithRoute(ctx, conn, route, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			if err == nil && tag.RowsAffected() != 1 {
				t.Fatalf("%s: %s", sql, tag)
			}
			return err
		})
		if code == "" && err == nil {
			return
		}
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code || (code == "P0001" && pgErr.Message != "lease_lost") {
			t.Fatalf("%s: want %q, got %v", sql, code, err)
		}
	}
	const insert = `INSERT INTO deliveries(id,route_id,event_id,digest,envelope,received_at,available_at,expires_at)
        VALUES($1,$2,$3,'hash','{}',now(),now(),now()+interval '1 hour')`
	id := NewID()
	run(a, "", insert, id, a, "e")
	run(a, "23505", insert, NewID(), a, "e")
	run(a, "23514", insert, NewID(), a, " \t")
	run(a, "42501", insert, NewID(), b, "x")
	run(b, "", insert, NewID(), b, "e")
	run(b, "", "SELECT 1 FROM deliveries WHERE event_id='e' AND id<>$1", id)
	run(a, "", "SELECT 1 FROM deliveries WHERE event_id='e'")
	run(a, "", "SELECT 1 FROM flyway_schema_history WHERE version='1' AND success")
	for _, sql := range []string{"CREATE TABLE forbidden(i int)", "CREATE TEMP TABLE forbidden(i int)",
		"DELETE FROM flyway_schema_history", "UPDATE routes SET enabled=false", "DELETE FROM deliveries",
		"UPDATE deliveries SET digest='x'", "DELETE FROM delivery_receipts", "SET ROLE receiver_migrator"} {
		run(a, "42501", sql)
	}
	var n int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM deliveries").Scan(&n); err != nil || n != 0 {
		t.Fatalf("scope leaked: %d %v", n, err)
	}
	if err := WithRoute(ctx, conn, pgtype.UUID{}, nil); err == nil {
		t.Fatal("missing route accepted")
	}

	const claim = `UPDATE deliveries SET state='leased',lease_owner='worker',lease_token=lease_token+1,
        lease_until=clock_timestamp()+$2::interval WHERE id=$1`
	const ack = `INSERT INTO delivery_receipts(id,route_id,delivery_id,consumer_ref,operation_key,lease_token,receipt_id,digest,outcome)
        VALUES($1,$2,$3,$4,'ack-key',$5,$6,'request-hash','acked')`
	receipt := NewID()
	confirm := func(route pgtype.UUID, code, owner string, token int64) {
		t.Helper()
		run(route, code, ack, NewID(), route, id, owner, token, receipt)
	}
	run(a, "", claim, id, "200 milliseconds")
	time.Sleep(220 * time.Millisecond)
	confirm(a, "P0001", "worker", 1)
	run(a, "", claim, id, "5 minutes")
	confirm(a, "P0001", "worker", 1)
	confirm(a, "P0001", "other", 2)
	confirm(b, "23503", "worker", 2)
	run(a, "P0001", claim, id, "1 hour")
	run(a, "P0001", `UPDATE deliveries SET state='acked',acked_at=now(),lease_owner=NULL,lease_until=NULL`)
	confirm(a, "", "worker", 2)
	confirm(a, "23505", "worker", 2)
	run(a, "", `SELECT 1 FROM deliveries JOIN delivery_receipts r ON r.delivery_id=deliveries.id
        WHERE state='acked' AND row_version=4 AND receipt_id=$1 AND acked_at=acknowledged_at`, receipt)
	run(b, "", "SELECT 1 WHERE NOT EXISTS (SELECT FROM delivery_receipts)")
}
