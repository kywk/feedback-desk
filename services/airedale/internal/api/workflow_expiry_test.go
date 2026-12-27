package api

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Exercise the conditional update with temporary relations so we can inject
// incomplete event histories without weakening the V1 publication guards.
func TestResumeExpiredPM(t *testing.T) {
	socket := os.Getenv("WORKER_TEST_SOCKET")
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" || !strings.HasPrefix(socket, "/") {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	ctx := t.Context()
	cfg, err := pgx.ParseConfig("user=postgres dbname=worker_final sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host, cfg.Fallbacks = socket, nil
	db, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	q := request{ctx: ctx, tx: tx, actor: "owner"}
	exec := func(sql string) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`SET LOCAL search_path=pg_temp;
 CREATE TEMP TABLE reports AS SELECT 'ticket' AS id,1 AS workspace_id,4 AS revision,'expired' AS status,'owner' AS reporter_ref,false AS takeover;
 CREATE TEMP TABLE tickets AS SELECT 'ticket' AS id,'4' AS source_revision,'paused' AS control,true AS write_blocked,
 'completed' AS progress,2 AS control_version,1 AS round,'i1' AS input_revision;
 CREATE TEMP TABLE organizations AS SELECT 1 AS id,'active' AS state;
 CREATE TEMP TABLE workspaces AS SELECT 1 AS id,1 AS organization_id,'active' AS state,true AS auto_triage;
 CREATE TEMP TABLE analysis_policies AS SELECT 1 AS workspace_id,1 AS organization_id,
 '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}'::jsonb AS policy;
 CREATE TEMP TABLE pm_publications AS SELECT 'ticket' AS ticket_id,'reply' AS kind,'receipt' AS receipt_id;
 CREATE TEMP TABLE report_events(report_id text, revision int,kind text,actor_ref text,payload jsonb,snapshot jsonb);
 INSERT INTO report_events VALUES
 ('ticket',2,'ticket.updated','agent:pm','{"action":"request_confirmation","receiptId":"receipt"}',
 '{"control":"active","progress":"waiting_confirmation","controlVersion":1,"round":1,"inputRevision":"i1"}'),
 ('ticket',3,'ticket.reminded','system:confirmation','{}',NULL),
 ('ticket',4,'ticket.closed','system:confirmation','{"closureReason":"expired","previousControl":"active"}',
 '{"control":"paused","progress":"completed","controlVersion":2,"round":1,"inputRevision":"i1"}')`)
	for name, change := range map[string]string{
		"noExpiry":      "DELETE FROM report_events WHERE kind='ticket.closed'",
		"wrongActor":    "UPDATE report_events SET actor_ref='staff' WHERE kind='ticket.closed'",
		"oldSource":     "UPDATE tickets SET source_revision='3'",
		"newInput":      "UPDATE tickets SET input_revision='i2'",
		"newRound":      "UPDATE tickets SET round=2",
		"awaitingHuman": "UPDATE tickets SET control='awaiting_human'",
		"missing":       "UPDATE report_events SET payload=payload-'previousControl'",
		"paused":        `UPDATE report_events SET payload=payload||'{"previousControl":"paused"}'::jsonb`,
		"stale":         "UPDATE tickets SET control_version=3",
		"manual":        "UPDATE tickets SET control='manual_takeover'",
		"takeover":      "UPDATE reports SET takeover=true",
		"other":         "UPDATE reports SET reporter_ref='other'",
		"disabled":      "UPDATE workspaces SET auto_triage=false",
		"revoked":       "DELETE FROM analysis_policies",
		"noReceipt":     "DELETE FROM pm_publications",
		"humanAnswer":   `INSERT INTO report_events VALUES('ticket',3,'ticket.updated','staff','{"action":"request_confirmation"}',NULL)`,
	} {
		t.Run(name, func(t *testing.T) {
			exec("SAVEPOINT negative")
			defer exec("ROLLBACK TO negative; RELEASE negative")
			exec(change)
			if q.resumeExpiredPM("ticket") {
				t.Fatal("unexpected unlock")
			}
		})
	}
	if !q.resumeExpiredPM("ticket") || q.resumeExpiredPM("ticket") {
		t.Fatal("expected exactly one unlock")
	}
	if err := q.row("SELECT 1 FROM tickets WHERE control='active' AND NOT write_blocked AND control_version=3").Scan(nil); err != nil {
		t.Fatal(err)
	}
}
