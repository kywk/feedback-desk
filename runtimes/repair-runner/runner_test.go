package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

func object(kind string, b []byte) []byte {
	h := sha1.New()
	fmt.Fprintf(h, "%s %d%c", kind, len(b), 0)
	h.Write(b)
	return h.Sum(nil)
}

const before = "package src\nfunc Filter(x int) int { return 0 }\n"
const suite = `package src
import ("testing";"os";"net")
func TestUnit(t *testing.T){
 if os.Getuid()!=65534 {t.Fatal()}
 if _,err:=os.Stat("/var/run/docker.sock"); !os.IsNotExist(err){t.Fatal()}
 if os.WriteFile("/var/tmp/probe",nil,0600)==nil{t.Fatal()}
 ifaces,err:=net.Interfaces(); if err!=nil||len(ifaces)!=1||ifaces[0].Name!="lo"{t.Fatal()}
 if Filter(0)!=0{t.Fatal()}
}
func TestRegression(t *testing.T){if Filter(2)!=2{t.Fatal()}}
`

func fixture(t *testing.T, body string) (string, Request) {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	patch := []byte("diff --git a/src/filter.go b/src/filter.go\n--- a/src/filter.go\n+++ b/src/filter.go\n@@ -1,2 +1,2 @@\n package src\n-func Filter(x int) int { return 0 }\n+func Filter(x int) int { " + body + " }\n")
	tree := []byte{}
	for _, file := range []struct{ name, b string }{{"filter.go", before}, {"filter_test.go", suite}} {
		tree = append(tree, []byte("100644 "+file.name+"\x00")...)
		tree = append(tree, object("blob", []byte(file.b))...)
	}
	top := object("tree", append([]byte("40000 src\x00"), object("tree", tree)...))
	commit := []byte(fmt.Sprintf("tree %x\nauthor Synthetic <test@example.invalid> 0 +0000\ncommitter Synthetic <test@example.invalid> 0 +0000\n\nfixture\n", top))
	r := Request{"1", "01900000-0000-7000-8000-000000000012", 1, fmt.Sprintf("%x", object("commit", commit)), []string{"src/filter.go"}, digest(patch), []string{"unit", "regression"}, time.Now().UTC().Add(2 * time.Minute), "none"}
	dir := root + "/" + r.AttemptID
	for _, d := range []string{"", "/out", "/base", "/base/src"} {
		if e := os.Mkdir(dir+d, 0700); e != nil {
			t.Fatal(e)
		}
	}
	for n, b := range map[string][]byte{"patch": patch, "commit": commit, "base/src/filter.go": []byte(before), "base/src/filter_test.go": []byte(suite)} {
		if e := os.WriteFile(dir+"/"+n, b, 0400); e != nil {
			t.Fatal(e)
		}
	}
	for _, d := range []string{"/base/src", "/base"} {
		if e := os.Chmod(dir+d, 0500); e != nil {
			t.Fatal(e)
		}
	}
	t.Cleanup(func() {
		os.Chmod(dir+"/base", 0700)
		os.Chmod(dir+"/base/src", 0700)
		os.Chmod(dir+"/out/evidence", 0700)
	})
	return root, r
}
func TestLive(t *testing.T) {
	if os.Getenv("LIVE") != "1" {
		t.Skip("requires pinned local image")
	}
	bin := t.TempDir() + "/repair-runner"
	if err := exec.Command("go", "build", "-o", bin, ".").Run(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body, status string
		count        int
	}{{"return x", "passed", 2}, {"return x*2", "failed", 1}, {"for {}", "timed_out", 0}, {"for {}", "cancelled", 0}} {
		t.Run(tc.status, func(t *testing.T) {
			root, r := fixture(t, tc.body)
			if tc.status == "timed_out" {
				r.Deadline = time.Now().UTC().Add(4 * time.Second)
			}
			b, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, root)
			cmd.Stdin = bytes.NewReader(b)
			var stdout bytes.Buffer
			cmd.Stdout = &stdout
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			if tc.status == "cancelled" {
				time.AfterFunc(4*time.Second, func() { cmd.Process.Signal(syscall.SIGTERM) })
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			var out Output
			if json.Unmarshal(stdout.Bytes(), &out) != nil || out.Version != r.Version || out.AttemptID != r.AttemptID || out.BaseCommit != r.BaseCommit {
				t.Fatal("transport")
			}
			t.Logf("%+v", out)
			if out.Status != tc.status || !out.Reclaimed || len(out.PassedChecks) != tc.count {
				t.Fatal("result")
			}
			dir := root + "/" + r.AttemptID
			if string(input(dir+"/base/src/filter.go")) != before {
				t.Fatal("base changed")
			}
			if tc.count > 0 {
				if digest(input(dir+"/out/evidence/diff")) != out.DiffDigest || digest(input(dir+"/out/evidence/report")) != out.ReportDigest || len(out.ChangedPaths) != 1 || out.ChangedPaths[0] != "src/filter.go" {
					t.Fatal("archive")
				}
			} else if out.ReportDigest != "" || out.DiffDigest != "" || len(out.ChangedPaths) > 0 {
				t.Fatal("late evidence")
			}
		})
	}
}
func TestPrepare(t *testing.T) {
	root, r := fixture(t, "return x")
	if _, ok := prepare(context.Background(), t.TempDir(), root+"/"+r.AttemptID, r); !ok {
		t.Fatal("fixture")
	}
	b, _ := json.Marshal(r)
	if _, ok := decode(strings.NewReader(string(b))); !ok {
		t.Fatal("decode")
	}
}

func TestRefusal(t *testing.T) {
	for _, kind := range []string{"fourth", "budget", "network", "command", "missing", "drift", "patch", "scope", "traversal", "link", "weaken", "rename", "config", "init"} {
		t.Run(kind, func(t *testing.T) {
			root, r := fixture(t, "return x")
			dir := root + "/" + r.AttemptID
			setPatch := func(p string) {
				if e := os.Remove(dir + "/patch"); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(dir+"/patch", []byte(p), 0400); e != nil {
					t.Fatal(e)
				}
				r.PatchDigest = digest([]byte(p))
			}
			switch kind {
			case "fourth":
				r.Number = 4
			case "budget":
				r.Deadline = time.Now().Add(31 * time.Minute)
			case "network":
				r.Network = "host"
			case "command":
				r.Checks = []string{"unit", "echo"}
			case "missing":
				r.Checks = r.Checks[:1]
			case "drift":
				r.BaseCommit = strings.Repeat("a", 40)
			case "patch":
				r.PatchDigest = "sha256:" + strings.Repeat("a", 64)
			case "scope":
				r.AllowedPaths = []string{"other/**"}
			case "traversal":
				r.AllowedPaths = []string{"../src/**"}
			case "link":
				if e := os.Remove(dir + "/patch"); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink("commit", dir+"/patch"); e != nil {
					t.Fatal(e)
				}
			case "weaken":
				r.AllowedPaths = []string{"**"}
				setPatch("diff --git a/src/filter_test.go b/src/filter_test.go\n--- a/src/filter_test.go\n+++ b/src/filter_test.go\n@@ -1,3 +1,3 @@\n package src\n import (\"testing\";\"os\";\"net\")\n-func TestUnit(t *testing.T){\n+func TestUnit(t *testing.T){ t.Skip()\n")
			case "rename":
				setPatch("diff --git a/src/filter.go b/src/out.go\nsimilarity index 100%\nrename from src/filter.go\nrename to src/out.go\n")
			case "config":
				r.AllowedPaths = []string{"**"}
				setPatch("diff --git a/go.mod b/go.mod\nnew file mode 100644\n--- /dev/null\n+++ b/go.mod\n@@ -0,0 +1 @@\n+module fake\n")
			case "init":
				setPatch(strings.Replace(string(input(dir+"/patch")), "+func Filter", "+func init(){}; func Filter", 1))
			}
			out := run(context.Background(), root, r)
			if out.Status != "blocked" || !out.Reclaimed || out.DiffDigest != "" || out.ReportDigest != "" {
				t.Fatal(out)
			}
		})
	}
}
func TestStrict(t *testing.T) {
	_, r := fixture(t, "return x")
	b, _ := json.Marshal(r)
	good := string(b)
	for _, bad := range []string{good + good, good[:len(good)-1], strings.Replace(good, "{", "{\"number\":1,", 1), strings.Replace(good, "{", "{\"extra\":true,", 1), strings.Replace(good, "\"unit\"", "null", 1), strings.Replace(good, "unit", "regression", 1), strings.Replace(good, "network", "Network", 1), strings.Replace(good, "Z\"", "+00:00\"", 1)} {
		if _, ok := decode(strings.NewReader(bad)); ok {
			t.Fatal("accepted malformed request")
		}
	}
	for _, log := range []string{`{"Action":"skip"}`, `{"Action":"pass"}`, `{"Action":"pass","Test":"TestUnit"}`} {
		if report, _ := verify([]byte(log), []string{"TestUnit"}, true); report != nil {
			t.Fatal("weak report")
		}
	}
}

func TestSignalAtDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		deadline := time.Now().Add(4 * time.Second)
		cancel()
		if out := run(ctx, "", Request{Deadline: deadline}); out.Status != "cancelled" {
			t.Fatalf("got %s before deadline", out.Status)
		}

		time.Sleep(4 * time.Second)
		// SIGTERM won the race with the runner's deadline timer.
		atDeadline, signal := context.WithCancel(t.Context())
		signal()
		out := run(atDeadline, "", Request{Deadline: deadline})
		if out.Status != "timed_out" {
			t.Fatalf("got %s at deadline", out.Status)
		}
	})
}

func TestCreateTimeout(t *testing.T) {
	id := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	seen := map[string]bool{}
	for _, tc := range []struct {
		name              string
		remove, reclaimed bool
	}{
		{"owned", true, true}, {"missing", false, false}, {"multiple", false, false},
		{"short", false, false}, {"wrongID", false, false}, {"wrongName", false, false},
		{"wrongLabel", false, false}, {"wrongImage", false, false}, {"volume", false, false},
		{"started", false, false}, {"running", false, false}, {"unknown", false, false},
		{"wrongReceipt", true, false}, {"stillPresent", true, false}, {"lost", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var name, label string
			removed := false
			docker := func(ctx context.Context, in []byte, args ...string) ([]byte, error) {
				if in != nil {
					t.Fatal("unexpected input")
				}
				switch strings.Join(args, " ") {
				case "ps -aq --no-trunc --filter label=" + ownerLabel + "=" + label:
					switch tc.name {
					case "missing":
						return nil, nil
					case "multiple":
						return []byte(id + "\n" + other), nil
					case "short":
						return []byte(id[:12]), nil
					}
					return []byte(id + "\n"), nil
				case "container inspect --format {{json .}} " + id:
					body := fmt.Sprintf(`{"Id":"%s","Name":"/%s","Image":"%s","Config":{"Labels":{"%s":"%s"}},"Mounts":[],"State":{"Status":"created","Running":false,"StartedAt":"0001-01-01T00:00:00Z"}}`, id, name, image, ownerLabel, label)
					switch tc.name {
					case "wrongID":
						body = strings.Replace(body, id, other, 1)
					case "wrongName":
						body = strings.Replace(body, name, "foreign", 1)
					case "wrongLabel":
						body = strings.Replace(body, label, "foreign", 1)
					case "wrongImage":
						body = strings.Replace(body, image, "foreign", 1)
					case "volume":
						body = strings.Replace(body, "[]", `[{"Type":"volume","Destination":"/tmp"}]`, 1)
					case "started":
						body = strings.Replace(body, "0001-", "2026-", 1)
					case "running":
						body = strings.Replace(body, "false", "true", 1)
					case "unknown":
						return nil, context.DeadlineExceeded
					}
					return []byte(body), nil
				case "rm " + id:
					if !tc.remove || removed {
						t.Fatal("unexpected removal")
					}
					removed = true
					if tc.name == "wrongReceipt" {
						return []byte(other), nil
					}
					return []byte(id + "\n"), nil
				case "ps -aq --no-trunc --filter id=" + id:
					if !removed || tc.name == "wrongReceipt" {
						t.Fatal("unexpected verification")
					}
					if tc.name == "stillPresent" {
						return []byte(id), nil
					}
					if tc.name == "lost" {
						return nil, context.DeadlineExceeded
					}
					return nil, nil
				default:
					if args[0] != "create" || name != "" {
						t.Fatal("unexpected command", args[0])
					}
					var ok bool
					name, ok = strings.CutPrefix(args[1], "--name=")
					if !ok || name == "" || seen[name] {
						t.Fatal("invalid name")
					}
					label, ok = strings.CutPrefix(args[2], "--label="+ownerLabel+"=")
					if !ok || label == "" || seen[label] {
						t.Fatal("invalid label")
					}
					seen[name], seen[label] = true, true
					return nil, context.DeadlineExceeded
				}
			}
			report, passed, reclaimed := runSandbox(context.Background(), snapshot{}, docker)
			if report != nil || passed != nil || reclaimed != tc.reclaimed || removed != tc.remove {
				t.Fatalf("removed=%t reclaimed=%t", removed, reclaimed)
			}
		})
	}
}

func TestPrivateRoot(t *testing.T) {
	root, r := fixture(t, "return x")
	alias := t.TempDir() + "/link"
	if err := os.Symlink(root, alias); err != nil {
		t.Fatal(err)
	}
	if !privateRoot(root) {
		t.Fatal("private root denied")
	}
	for _, bad := range []string{"", ".", root + "/.", alias, alias + "/" + r.AttemptID} {
		if privateRoot(bad) {
			t.Fatal("accepted", bad)
		}
	}
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if privateRoot(root) {
		t.Fatal("shared root")
	}
	// Invalid digest also prevents reaching any container operation.
	r.PatchDigest = digest(nil)
	attempt := root + "/" + r.AttemptID
	if out := run(t.Context(), root, r); out.Status != "blocked" {
		t.Fatal(out)
	}
	if _, err := os.Lstat(attempt + "/out/evidence"); !os.IsNotExist(err) {
		t.Fatal("wrote before validating root")
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", root+"/missing")
	tmp, err := scratch(attempt)
	if err != nil || !strings.HasPrefix(tmp, attempt+"/repair-") || !directory(tmp, 0700) {
		t.Fatal("scratch escaped attempt", tmp, err)
	}
	if err := os.Remove(tmp); err != nil {
		t.Fatal(err)
	}
	if _, err := scratch(alias + "/" + r.AttemptID); err == nil {
		t.Fatal("scratch followed symlink")
	}
	if out := run(t.Context(), root, r); out.Status != "blocked" || !out.Reclaimed {
		t.Fatal(out)
	}
	entries, err := os.ReadDir(attempt)
	if err != nil || len(entries) != 4 || !directory(attempt+"/out/evidence", 0700) {
		t.Fatal("scratch not reclaimed or prepare skipped", entries, err)
	}
}
