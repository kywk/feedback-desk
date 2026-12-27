package git

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"airedale/internal/platform"
	"airedale/internal/repairobjects"
	"airedale/internal/repairsandbox"
)

type lab struct {
	sync.Mutex
	dir                        string
	l                          Intent
	posts, pushes              int
	rows                       []map[string]any
	mode, base, marker, deploy string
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
			if len(data) < 4 || !strings.HasPrefix(string(data[4:]), strings.Repeat("0", len(f.base))+" "+f.l.HeadCommit+" refs/heads/"+f.l.Branch+"\x00") {
				w.WriteHeader(400)
				return
			}
			if f.mode == "race" {
				run(ctx, f.dir, nil, "update-ref", "refs/heads/"+f.l.Branch, f.base)
			}
			raw, err := run(ctx, f.dir, data, "receive-pack", "--stateless-rpc", ".")
			if err != nil {
				w.WriteHeader(500)
				return
			}
			w.Header().Set("Content-Type", "application/x-git-receive-pack-result")
			if f.mode == "lostPush" {
				panic(http.ErrAbortHandler)
			}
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
		if json.NewDecoder(r.Body).Decode(&m) != nil || len(m) != 4 || m["description"] != f.marker || m["target_branch"] != "main" || m["source_branch"] != f.l.Branch {
			w.WriteHeader(400)
			return
		}
		m["iid"] = 42
		m["project_id"] = 7
		m["source_project_id"] = 7
		m["target_project_id"] = 7
		m["state"] = "opened"
		m["sha"] = f.l.HeadCommit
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
	case "GET /api/v4/projects/7/deployments":
		if r.URL.Query().Get("environment") != "qa" || r.URL.Query().Get("per_page") != "1" {
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, `[{"id":9,"environment":{"name":"qa"},"status":"success","sha":"%s","finished_at":"2025-01-02T00:00:00Z"}]`, f.deploy)
	default:
		w.WriteHeader(404)
	}
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func newID() string                       { return platform.NewID().String() }
func allow(context.Context, string) error { return nil }
func fixture(t *testing.T, format string) (Input, *lab) {
	t.Helper()
	ctx := t.Context()
	f := &lab{dir: t.TempDir(), rows: []map[string]any{}}
	server := httptest.NewTLSServer(f)
	t.Cleanup(server.Close)
	git := func(in []byte, args ...string) []byte {
		b, e := run(ctx, f.dir, in, args...)
		must(t, e)
		return b
	}
	git(nil, "init", "--bare", "--template=", "--initial-branch=main", "--object-format="+format, ".")
	add := func(name string, data []byte) {
		blob := strings.TrimSpace(string(git(data, "hash-object", "-w", "--stdin")))
		git(nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+name)
	}
	root := t.TempDir()
	must(t, os.Chmod(root, 0700))
	t.Setenv("AIREDALE_REPAIR_OBJECTS", root)
	s := repairobjects.Scope{OrganizationID: newID(), WorkspaceID: newID(), TicketID: newID(), InputRevision: "rev"}
	dir := fmt.Sprintf("%s/%s/%s/%s/%x", root, s.OrganizationID, s.WorkspaceID, s.TicketID, sha256.Sum256([]byte(s.InputRevision)))
	repo := newID()
	path := dir + "/" + repo
	must(t, os.MkdirAll(path+"/base/src", 0700))
	for name, body := range map[string]string{"src/filter.go": "package src\nfunc N()int{return 1}\n", "src/filter_test.go": "package src\nimport \"testing\"\nfunc TestUnit(t *testing.T){}\nfunc TestRegression(t *testing.T){}\n"} {
		add(name, []byte(body))
		must(t, os.WriteFile(path+"/base/"+name, []byte(body), 0400))
	}
	must(t, os.Chmod(path+"/base/src", 0500))
	must(t, os.Chmod(path+"/base", 0500))
	t.Cleanup(func() { os.Chmod(path+"/base", 0700); os.Chmod(path+"/base/src", 0700) })
	tree := strings.TrimSpace(string(git(nil, "write-tree")))
	f.base = strings.TrimSpace(string(git(nil, "commit-tree", tree, "-m", "fixture")))
	git(nil, "update-ref", "refs/heads/main", f.base)
	must(t, os.WriteFile(path+"/commit", git(nil, "cat-file", "commit", f.base), 0400))
	add("src/filter.go", []byte("package src\nfunc N()int{return 2}\n"))
	diff := git(nil, "diff", "--cached", "--full-index", f.base, "--")
	report := []byte("unit TestUnit pass\nunit pass\nregression TestRegression pass\nregression pass\n")
	target := repairobjects.Target{RepositoryID: repo, Branch: "main", BaseCommit: f.base, AllowedPaths: []string{"src/filter.go"}, DeployOrder: 1}
	i := Input{Scope: s, Target: target, PlanID: newID(), OperationID: newID(), TaskID: newID(), AttemptID: newID(), PatchID: newID(), DiffDigest: hash(diff), ReportDigest: hash(report), ChangedPaths: target.AllowedPaths, PassedChecks: []string{"unit", "regression"}}
	write := func(name string, v any, mode os.FileMode) {
		b, e := json.Marshal(v)
		must(t, e)
		must(t, os.WriteFile(name, b, mode))
	}
	write(dir+"/targets.json", map[string]any{"Scope": s, "Targets": []repairobjects.Target{target}}, 0400)
	attempt := path + "/" + i.TaskID + "/" + i.AttemptID
	must(t, os.MkdirAll(attempt, 0700))
	write(attempt+"/"+i.PatchID+".json", map[string]any{"Scope": s, "Target": target, "TaskID": i.TaskID, "AttemptID": i.AttemptID, "PatchID": i.PatchID, "PatchDigest": hash(diff), "Patch": diff}, 0400)
	store, e := repairobjects.New(s, func(context.Context, repairsandbox.Execution) error { return nil })
	must(t, e)
	x := repairsandbox.Execution{WorkspaceID: s.WorkspaceID, RepositoryID: repo, TaskID: i.TaskID, Target: repairsandbox.Target{BaseCommit: f.base, AllowedPaths: target.AllowedPaths}, Request: repairsandbox.Request{AttemptID: i.AttemptID, BaseCommit: f.base, AllowedPaths: target.AllowedPaths, PatchDigest: hash(diff)}}
	_, e = store.Resolve(ctx, x, []string{i.PatchID})
	must(t, e)
	i.DiffID, e = store.Seal(ctx, x, "diff", diff)
	must(t, e)
	i.ReportID, e = store.Seal(ctx, x, "report", report)
	must(t, e)
	ca := root + "/cert"
	must(t, os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	write(root+"/projects", []project{{OrganizationID: s.OrganizationID, WorkspaceID: s.WorkspaceID, RepositoryID: repo, Origin: server.URL, ProjectPath: "group/demo", ProjectID: 7, Token: "synthetic", Environment: "qa", EnvironmentID: newID(), CAFile: ca}}, 0600)
	t.Setenv("AIREDALE_GIT_PROJECTS", root+"/projects")
	return i, f
}

func TestReconcileAndObserve(t *testing.T) {
	ctx := t.Context()
	i, f := fixture(t, "sha1")
	d, l, e := Prepare(ctx, i, allow)
	must(t, e)
	f.Lock()
	f.l = l
	f.marker = d.marker()
	f.mode = "lostPush"
	f.Unlock()
	if d.Push(ctx) == nil || d.Push(ctx) == nil {
		t.Fatal("lost ACK or repeated push")
	}
	d, e = Resume(ctx, i, l, allow)
	must(t, e)
	must(t, d.Pushed(ctx))
	f.Lock()
	f.mode = "drop"
	f.Unlock()
	if _, e = d.CreateMR(ctx); e == nil {
		t.Fatal("lost MR ACK")
	}
	if _, e = d.CreateMR(ctx); e == nil {
		t.Fatal("repeated MR")
	}
	d, e = Resume(ctx, i, l, allow)
	must(t, e)
	ref, e := d.Lookup(ctx)
	must(t, e)
	if ref != "mr-42" {
		t.Fatal(ref)
	}
	o, e := d.Observe(ctx, ref)
	must(t, e)
	if o.MergedCommit != "" {
		t.Fatal(o)
	}
	f.Lock()
	m := f.rows[0]
	m["state"] = "merged"
	m["merge_commit_sha"] = l.HeadCommit
	m["merged_at"] = "2025-01-01T00:00:00Z"
	m["merge_user"] = map[string]any{"id": 1, "bot": false}
	m["merge_when_pipeline_succeeds"] = false
	f.deploy = f.base
	f.Unlock()
	_, e = run(ctx, f.dir, nil, "update-ref", "refs/heads/main", l.HeadCommit)
	must(t, e)
	o, e = d.Observe(ctx, ref)
	must(t, e)
	if o.MergedCommit != l.HeadCommit || o.DeployedCommit != f.base || o.DeployedAt.IsZero() {
		t.Fatal(o)
	}
	f.Lock()
	f.deploy = l.HeadCommit
	f.Unlock()
	o, e = d.Observe(ctx, ref)
	must(t, e)
	if o.DeployedCommit != l.HeadCommit {
		t.Fatal(o)
	}
	f.Lock()
	m["merge_when_pipeline_succeeds"] = true
	f.Unlock()
	if _, e = d.Observe(ctx, ref); e == nil {
		t.Fatal("auto merge")
	}
	f.Lock()
	defer f.Unlock()
	if f.posts != 1 || f.pushes != 1 {
		t.Fatal(f.posts, f.pushes)
	}
}

func TestWriteGuards(t *testing.T) {
	for _, mode := range []string{"ok", "race", "push", "mr", "more", "ambiguous", "drift", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			format := "sha1"
			if mode == "ok" {
				format = "sha256"
			}
			i, f := fixture(t, format)
			gate := func(ctx context.Context, action string) error {
				if action == mode {
					return ErrStopped
				}
				return nil
			}
			d, l, e := Prepare(ctx, i, gate)
			must(t, e)
			f.Lock()
			f.l = l
			f.marker = d.marker()
			f.mode = mode
			f.Unlock()
			switch mode {
			case "drift":
				_, e = run(ctx, f.dir, nil, "update-ref", "-d", "refs/heads/main")
				must(t, e)
			case "revoked":
				t.Setenv("AIREDALE_GIT_PROJECTS", "")
			}
			e = d.Push(ctx)
			if mode == "ok" || mode == "mr" {
				must(t, e)
				ref, e := d.CreateMR(ctx)
				if mode == "ok" {
					must(t, e)
					if ref != "mr-42" {
						t.Fatal(ref)
					}
					f.Lock()
					f.rows = append(f.rows, f.rows[0])
					f.Unlock()
					if _, e = d.Lookup(ctx); e == nil {
						t.Fatal("duplicate MR")
					}
				} else if e == nil {
					t.Fatal("MR despite revoked grant")
				}
			} else if e == nil {
				t.Fatal("unexpected push")
			}
			f.Lock()
			defer f.Unlock()
			pushes, posts := 0, 0
			if mode == "race" || mode == "ok" || mode == "mr" {
				pushes = 1
			}
			if mode == "ok" {
				posts = 1
			}
			if f.pushes != pushes || f.posts != posts {
				t.Fatal(f.pushes, f.posts)
			}
		})
	}
}

func TestIntentBinding(t *testing.T) {
	ctx := t.Context()
	i, f := fixture(t, "sha1")
	_, l, e := Prepare(ctx, i, allow)
	must(t, e)
	for _, change := range []func(*Input){
		func(v *Input) { v.Locator = "https://example.invalid/group/demo" },
		func(v *Input) { v.Target.Branch = "other" },
		func(v *Input) { v.PatchID = newID() },
		func(v *Input) { v.ReportDigest = v.DiffDigest },
		func(v *Input) { v.DiffID = v.ReportID },
		func(v *Input) { v.ChangedPaths = []string{"src/filter_test.go"} },
		func(v *Input) { v.PassedChecks = []string{"unit"} },
		func(v *Input) { v.PlanID = newID() },
	} {
		bad := i
		change(&bad)
		if _, e := Resume(ctx, bad, l, allow); e == nil {
			t.Fatal("unbound input")
		}
	}
	l.HeadCommit = f.base
	if _, e := Resume(ctx, i, l, allow); e == nil {
		t.Fatal("tampered intent")
	}
	must(t, os.Chmod(os.Getenv("AIREDALE_GIT_PROJECTS"), 0644))
	if _, _, e := Prepare(ctx, i, allow); e == nil {
		t.Fatal("world readable config")
	}
}
