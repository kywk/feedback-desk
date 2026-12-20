package git

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"collie/internal/repair"
)

type lab struct {
	sync.Mutex
	dir           string
	l             repair.Lookup
	posts, pushes int
	rows          []map[string]any
	mode          string
}

func (f *lab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	ctx := r.Context()
	if strings.HasPrefix(r.URL.Path, "/group/demo.git/") {
		_, secret, ok := r.BasicAuth()
		if !ok || secret != "synthetic" {
			w.WriteHeader(401)
			return
		}
		if r.URL.RequestURI() == "/group/demo.git/info/refs?service=git-receive-pack" && r.Method == "GET" {
			raw, err := run(ctx, f.dir, nil, "receive-pack", "--stateless-rpc", "--advertise-refs", ".")
			if err != nil {
				w.WriteHeader(500)
				return
			}
			w.Header().Set("Content-Type", "application/x-git-receive-pack-advertisement")
			fmt.Fprint(w, pkt("# service=git-receive-pack\n")+"0000")
			w.Write(raw)
			return
		}
		if r.URL.Path == "/group/demo.git/git-receive-pack" && r.Method == "POST" {
			f.pushes++
			data, _ := io.ReadAll(r.Body)
			if !strings.HasPrefix(string(data[4:]), strings.Repeat("0", 40)+" "+f.l.Commit+" refs/heads/"+f.l.Branch+"\x00") {
				w.WriteHeader(400)
				return
			}
			if f.mode == "race" {
				run(ctx, f.dir, nil, "update-ref", "refs/heads/"+f.l.Branch, f.l.BaseCommit)
			}
			raw, err := run(ctx, f.dir, data, "receive-pack", "--stateless-rpc", ".")
			if err != nil {
				w.WriteHeader(500)
				return
			}
			w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
			w.Write(raw)
			return
		}
	}
	if r.Header.Get("PRIVATE-TOKEN") != "synthetic" {
		w.WriteHeader(401)
		return
	}
	enc := json.NewEncoder(w)
	switch r.Method + " " + r.URL.Path {
	case "GET /api/v4/projects/7":
		if f.mode == "ambiguous" {
			fmt.Fprint(w, `{"id":8,"id":7,"path_with_namespace":"group/demo"}`)
			return
		}
		enc.Encode(map[string]any{"id": 7, "path_with_namespace": "group/demo"})
	case "GET /api/v4/projects/7/merge_requests":
		if r.URL.Query().Get("source_branch") != f.l.Branch || r.URL.Query().Get("state") != "all" {
			w.WriteHeader(400)
			return
		}
		w.Header().Set("X-Total", fmt.Sprint(len(f.rows)))
		if f.mode == "more" {
			w.Header().Set("X-Next-Page", "2")
		}
		enc.Encode(f.rows)
	case "POST /api/v4/projects/7/merge_requests":
		f.posts++
		var m map[string]any
		if json.NewDecoder(r.Body).Decode(&m) != nil || len(m) != 4 || m["description"] != marker(f.l) || m["target_branch"] != "main" || m["source_branch"] != f.l.Branch {
			w.WriteHeader(400)
			return
		}
		m["iid"] = 42
		m["project_id"] = 7
		m["source_project_id"] = 7
		m["target_project_id"] = 7
		m["state"] = "opened"
		m["sha"] = f.l.Commit
		f.rows = append(f.rows, m)
		if f.mode == "drop" {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(201)
		enc.Encode(m)
	case "GET /api/v4/projects/7/repository/branches/main", "GET /api/v4/projects/7/repository/branches/" + f.l.Branch:
		name := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/7/repository/branches/")
		raw, _ := run(ctx, f.dir, nil, "rev-parse", "refs/heads/"+name)
		enc.Encode(map[string]any{"name": name, "commit": map[string]string{"id": strings.TrimSpace(string(raw))}})
	default:
		w.WriteHeader(404)
	}
}

func fixture(t *testing.T, mode string) (*Delivery, *lab) {
	t.Helper()
	ctx := t.Context()
	f := &lab{dir: t.TempDir(), rows: []map[string]any{}, mode: mode}
	server := httptest.NewTLSServer(f)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	raw, err := os.ReadFile("../../../../contracts/agents/r8.examples.json")
	var sample struct {
		Valid struct {
			Execution repair.Execution
			Output    repair.Output
		}
	}
	if err != nil || json.Unmarshal(raw, &sample) != nil {
		t.Fatal("fixture")
	}
	e, o := sample.Valid.Execution, sample.Valid.Output
	git := func(in []byte, args ...string) []byte {
		out, err := run(ctx, f.dir, in, args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	git(nil, "init", "--bare", "--template=", "--initial-branch=main", ".")
	add := func(content []byte) {
		blob := strings.TrimSpace(string(git(content, "hash-object", "-w", "--stdin")))
		git(nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+",src/filter.go")
	}
	old := []byte("package src\nconst N = 1\n")
	add(old)
	tree := strings.TrimSpace(string(git(nil, "write-tree")))
	base := strings.TrimSpace(string(git(nil, "commit-tree", tree, "-m", "synthetic")))
	git(nil, "update-ref", "refs/heads/main", base)
	add([]byte("package src\nconst N = 2\n"))
	s := Snapshot{Commit: git(nil, "cat-file", "commit", base), Files: map[string][]byte{"src/filter.go": old}, Diff: git(nil, "diff", "--cached", "--full-index", base, "--")}
	e.Target.BaseCommit = base
	e.Request.BaseCommit = base
	o.BaseCommit = base
	o.DiffDigest = hash(s.Diff)
	b := Binding{OrganizationID: e.TicketID, SubjectID: e.TaskID, WorkspaceID: e.WorkspaceID, RepositoryID: e.Target.RepositoryID, OperationID: e.RunID, Origin: server.URL, ProjectPath: "group/demo", ProjectID: 7, BaseBranch: "main"}
	consumed := false
	gate := func(_ context.Context, _ Binding, _ repair.Execution, _ repair.Output, _ repair.Lookup, step Step) error {
		if string(step) == mode {
			return ErrStopped
		}
		if step == Push {
			if consumed {
				return ErrStopped
			}
			consumed = true
		}
		return nil
	}
	d, err := New(b, e, o, "synthetic", roots, gate, func(context.Context) (Snapshot, error) { return s, nil })
	if err != nil {
		t.Fatal(err)
	}
	return d, f
}

func TestDelivery(t *testing.T) {
	for _, mode := range []string{"ok", "drop", "race", "push", "mr", "more", "drift", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			d, f := fixture(t, mode)
			l, err := d.Prepare(ctx, d.e, d.o)
			if err != nil {
				t.Fatal("prepare", err)
			}
			f.l = l
			if mode == "drift" {
				run(ctx, f.dir, nil, "update-ref", "-d", "refs/heads/main")
			}
			bad := l
			bad.RequestDigest = hash(nil)
			if _, err = d.Create(ctx, bad); err == nil {
				t.Fatal("tamper")
			}
			r, err := d.Create(ctx, l)
			if mode == "ok" {
				if err != nil || r.State != "recorded" || r.MRRef != "mr-42" {
					t.Fatal(r, err)
				}
			} else if err == nil || r.State != "reconciling" || r.Lookup != l || r.MRRef != "" {
				t.Fatal(r, err)
			}
			if _, err = d.Create(ctx, l); err == nil {
				t.Fatal("replayed")
			}
			f.Lock()
			defer f.Unlock()
			expected := 0
			if mode == "ok" || mode == "drop" {
				expected = 1
			}
			if f.posts != expected || f.pushes > 1 {
				t.Fatal(f.posts, f.pushes)
			}
			if mode == "race" {
				raw, _ := run(ctx, f.dir, nil, "rev-parse", "refs/heads/"+l.Branch)
				if strings.TrimSpace(string(raw)) != l.BaseCommit {
					t.Fatal("overwrote branch")
				}
			}
			if expected == 0 {
				return
			}
			raw, _ := run(ctx, f.dir, nil, "show", l.Commit+":src/filter.go")
			parent, _ := run(ctx, f.dir, nil, "rev-parse", l.Commit+"^")
			if string(raw) != "package src\nconst N = 2\n" || strings.TrimSpace(string(parent)) != l.BaseCommit {
				t.Fatal("wrong tree or parent")
			}
			reader, err := New(d.b, d.e, d.o, d.token, d.roots, d.gate, nil)
			if err != nil {
				t.Fatal(err)
			}
			lookup := func(want bool) {
				f.Unlock()
				r, err := reader.Lookup(ctx, l)
				f.Lock()
				if (err == nil) != want || r.Lookup != l || want && (r.MRRef != "mr-42" || r.State != "recorded") || !want && (r.MRRef != "" || r.State != "reconciling") {
					t.Fatal(r, err)
				}
			}
			lookup(true)
			row := f.rows[0]
			f.rows = nil
			lookup(false)
			f.rows = []map[string]any{row, row}
			lookup(false)
			f.rows = f.rows[:1]
			f.mode = "more"
			lookup(false)
			f.mode = ""
			for _, key := range []string{"description", "sha", "source_branch", "target_branch", "state", "source_project_id", "target_project_id", "project_id", "iid"} {
				old := row[key]
				row[key] = nil
				lookup(false)
				row[key] = old
			}
			if f.posts != 1 || f.pushes != 1 {
				t.Fatal("writes during reconciliation")
			}
		})
	}
}

func TestIsolation(t *testing.T) {
	d, f := fixture(t, "")
	ctx := t.Context()
	s, _ := d.snapshot(ctx)
	s.Files["src/filter.go"] = []byte("drift")
	if _, err := d.Prepare(ctx, d.e, d.o); err == nil {
		t.Fatal("wrong tree")
	}
	s.Files["src/filter.go"] = []byte("package src\nconst N = 1\n")
	s.Diff[0] = 'X'
	if _, err := d.Prepare(ctx, d.e, d.o); err == nil {
		t.Fatal("wrong digest")
	}
	s.Diff[0] = 'd'
	d.e.Target.AllowedPaths = []string{"other/**"}
	d.e.Request.AllowedPaths = d.e.Target.AllowedPaths
	if _, err := New(d.b, d.e, d.o, d.token, d.roots, d.gate, d.snapshot); err == nil {
		t.Fatal("outside scope")
	}
	if f.posts+f.pushes != 0 {
		t.Fatal("prepare wrote remote")
	}
}

func TestRepositoryBinding(t *testing.T) {
	d, _ := fixture(t, "")
	other, _ := fixture(t, "")
	other.b.RepositoryID = other.e.PolicyID
	other.e.Target.RepositoryID = other.b.RepositoryID
	ctx := t.Context()
	if _, err := other.Prepare(ctx, d.e, d.o); err == nil {
		t.Fatal("foreign execution")
	}
	l, err := d.Prepare(ctx, d.e, d.o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = other.Create(ctx, l); err == nil {
		t.Fatal("foreign create")
	}
	if other.valid(l) {
		t.Fatal("foreign lookup")
	}
	for _, field := range []*string{&d.b.SubjectID, &d.b.OrganizationID, &d.e.VersionID, &d.e.PlanDigest, &d.e.TargetID, &d.o.DiffDigest, &d.b.Origin} {
		original := *field
		*field += "x"
		if d.valid(l) {
			t.Fatal("unbound intent")
		}
		*field = original
	}
}
