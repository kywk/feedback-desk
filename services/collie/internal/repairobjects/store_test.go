package repairobjects

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"collie/internal/repair"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestArtifactScope(t *testing.T) {
	if os.Getenv("Q59_LIVE") != "1" {
		t.Skip("fresh isolated V1 and MinIO only")
	}
	ctx := t.Context()
	cfg, e := pgxpool.ParseConfig(os.Getenv("Q59_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" || cfg.ConnConfig.Database != "collie" || os.Getenv("COLLIE_S3_ENDPOINT") != "https://127.0.0.1:9000" {
		t.Fatal("isolated loopback only")
	}
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("pool")
	}
	defer pool.Close()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	scope := source.Scope{Pool: pool, Org: id(), Workspace: id(), User: id()}
	e = scope.Within(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into organizations(id,slug,name,state) values($1,$2,'synthetic','active')`, scope.Org, id()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)`, scope.Workspace, scope.Org)
		return err
	})
	if e != nil {
		t.Fatal("fixture")
	}
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil || os.Chmod(root, 0700) != nil {
		t.Fatal("root")
	}
	s, e := New(scope, root)
	if e != nil || s.remote == nil {
		t.Fatal("storage")
	}
	x := repair.Execution{WorkspaceID: scope.Workspace, TaskID: id(), RepairID: id()}
	x.Target.RepositoryID = id()
	x.Target.BaseCommit = strings.Repeat("a", 40)
	x.Request = repair.Request{BaseCommit: x.Target.BaseCommit, AttemptID: id()}
	for _, kind := range []string{"diff", "report"} {
		b := []byte("synthetic " + kind)
		oid, e := s.Seal(ctx, x, kind, b)
		if e != nil {
			t.Fatal("seal", kind)
		}
		got, e := s.Read(ctx, x, oid)
		if e != nil || string(got) != string(b) {
			t.Fatal("read", kind)
		}
		if _, e = s.Seal(ctx, x, kind, b); e == nil {
			t.Fatal("overwrite")
		}
		other := x
		other.Request.AttemptID = id()
		if _, e = s.Read(ctx, other, oid); e == nil {
			t.Fatal("cross attempt")
		}
		other = x
		other.WorkspaceID = id()
		if _, e = s.Read(ctx, other, oid); e == nil {
			t.Fatal("cross workspace")
		}
		if _, e = s.readObject(ctx, x, oid, "wrong"); e == nil {
			t.Fatal("wrong kind")
		}
	}
}
