package auth

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestInvalidScope(t *testing.T) {
	actor := VerifiedIdentity{"a", "source", "user"}
	for _, id := range []VerifiedIdentity{{}, {"a", "", "user"}, {"a", "source", " "}, {"b", "source", "user"}} {
		checkDenied(t, nil, id, "a", "shared")
	}
	checkDenied(t, nil, actor, "a", "")
}

func checkDenied(t *testing.T, db Queryer, actor VerifiedIdentity, org, project string) {
	t.Helper()
	got, err := ReadProject(t.Context(), db, actor, org, project)
	if !errors.Is(err, ErrDenied) || got != (Project{}) {
		t.Fatalf("expected denial without data, got %+v, %v", got, err)
	}
}

// On an isolated Flyway V1 database, configure PG* for collie_migrator
// (must be able to SET ROLE collie_app), then run
// COLLIE_TEST_AUTH=1 go test -count=2 -v ./internal/auth
func TestE16Postgres(t *testing.T) {
	if os.Getenv("COLLIE_TEST_AUTH") == "" {
		t.Skip("set COLLIE_TEST_AUTH=1 and PG* for an isolated migrated database as collie_migrator")
	}
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal("open failed")
	}
	defer db.Close()
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal("cannot begin test transaction")
	}
	defer tx.Rollback()
	exec := func(query string) {
		t.Helper()
		if _, err := tx.ExecContext(ctx, query); err != nil {
			t.Fatalf("fixture failed: %v", err)
		}
	}
	exec(`
        INSERT INTO public.organizations (id, name) VALUES ('e16-a','A'), ('e16-b','B');
        INSERT INTO public.projects (organization_id, id, name) VALUES
            ('e16-a','shared','Same'), ('e16-b','shared','Same'), ('e16-a','other','Other');
        INSERT INTO public.project_members
            (organization_id, project_id, source_instance, account_id, can_read, can_review, can_manage)
        VALUES
            ('e16-a','shared','src','user',true,true,false),
            ('e16-b','shared','src','user',true,false,true),
            ('e16-b','shared','src','guest',true,false,false),
            ('e16-a','other','src','guest',true,false,false);
        SET LOCAL ROLE collie_app`)

	a := VerifiedIdentity{"e16-a", "src", "user"}
	b := VerifiedIdentity{"e16-b", "src", "user"}
	for _, tc := range []struct {
		actor VerifiedIdentity
		want  Project
	}{
		{a, Project{"e16-a", "shared", "Same", true, false}},
		{b, Project{"e16-b", "shared", "Same", false, true}},
	} {
		got, err := ReadProject(ctx, tx, tc.actor, tc.want.OrganizationID, tc.want.ID)
		if err != nil || got != tc.want {
			t.Fatalf("want %+v, got %+v, %v", tc.want, got, err)
		}
	}
	checkDenied(t, tx, a, "e16-b", "shared")
	checkDenied(t, tx, b, "e16-a", "shared")
	checkDenied(t, tx, a, "e16-a", "other")
	checkDenied(t, tx, VerifiedIdentity{"e16-a", "src", "guest"}, "e16-a", "shared")
	checkDenied(t, tx, VerifiedIdentity{"e16-a", "src", "unknown"}, "e16-a", "shared")
	checkDenied(t, tx, VerifiedIdentity{"e16-a", "unknown", "user"}, "e16-a", "shared")

	exec(`RESET ROLE;
        UPDATE public.project_members SET can_read = false, can_manage = true
        WHERE organization_id = 'e16-a' AND project_id = 'shared' AND source_instance = 'src' AND account_id = 'user';
        SET LOCAL ROLE collie_app`)
	checkDenied(t, tx, a, "e16-a", "shared")

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if got, err := ReadProject(canceled, tx, b, "e16-b", "shared"); !errors.Is(err, context.Canceled) || got != (Project{}) {
		t.Fatalf("expected cancellation without data, got %+v, %v", got, err)
	}
}
