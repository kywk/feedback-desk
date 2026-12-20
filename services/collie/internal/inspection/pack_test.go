package inspection

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestPacked(t *testing.T) {
	git, e := exec.LookPath("git")
	if e != nil {
		t.Skip("Git fixture generator unavailable")
	}
	dir, base := fixture(t)
	for _, args := range [][]string{{"repack", "-ad"}, {"pack-refs", "--all"}} {
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=", "GIT_DIR=" + dir + "/.git", "GIT_CONFIG_GLOBAL=/dev/null"}
		if out, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%v %s", e, out)
		}
	}
	if _, e := os.Stat(dir + "/.git/objects/" + base[:2] + "/" + base[2:]); !os.IsNotExist(e) {
		t.Fatal("loose commit")
	}
	if e := verify(dir, "main", base, []string{"src/file"}); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(dir+"/.git/refs/heads/main", []byte(strings.Repeat("a", 40)+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if verify(dir, "main", base, []string{"src/file"}) == nil {
		t.Fatal("ignored loose override")
	}
}
func TestDelta(t *testing.T) {
	s := objects{budget: 100}
	data, e := s.delta([]byte("sample"), []byte{6, 5, 0x91, 1, 3, 2, 'l', 'e'})
	if e != nil || string(data) != "ample" {
		t.Fatal(e)
	}
	for _, bad := range [][]byte{{6, 1, 0}, {6, 1, 0x91, 7, 1}, {6, 1, 2, 1}, {6, 2, 1, 1}} {
		if _, e := s.delta([]byte("sample"), bad); e == nil {
			t.Fatal("accepted invalid delta")
		}
	}
}
func TestBinding(t *testing.T) {
	host := "https://demo.invalid"
	ssh := "ssh://demo.invalid/a/b"
	if !bound(ssh, host, ssh) || !bound(host+"/a/b", host, "a/b") {
		t.Fatal("valid binding")
	}
	for _, loc := range []string{"ssh://other.invalid/a/b", "https://user@demo.invalid/a", "https://demo.invalid/a/../b", "file:///tmp/x", "https://demo.invalid/a?x"} {
		if bound(loc, host, loc) {
			t.Fatal("unsafe binding")
		}
	}
	if bound(ssh, host, "a/b") {
		t.Fatal("implicit ssh")
	}
}

func TestGitDeltas(t *testing.T) {
	git, e := exec.LookPath("git")
	if e != nil {
		t.Skip("Git fixture generator unavailable")
	}
	for _, ofs := range []bool{false, true} {
		dir, _ := fixture(t)
		run := func(input string, args ...string) string {
			cmd := exec.Command(git, args...)
			cmd.Dir = dir
			cmd.Env = []string{"HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=", "GIT_DIR=" + dir + "/.git", "GIT_CONFIG_GLOBAL=/dev/null"}
			cmd.Stdin = strings.NewReader(input)
			out, e := cmd.Output()
			if e != nil {
				t.Fatal(e)
			}
			return strings.TrimSpace(string(out))
		}
		a := strings.Repeat("synthetic line\n", 1000)
		b := a + "suffix"
		x := run(a, "hash-object", "-w", "--stdin")
		y := run(b, "hash-object", "-w", "--stdin")
		args := []string{"pack-objects", "--window=10"}
		if ofs {
			args = append(args, "--delta-base-offset")
		}
		pack := run(x+"\n"+y+"\n", append(args, ".git/objects/pack/pack")...)
		stats := run("", "verify-pack", "-v", ".git/objects/pack/pack-"+pack+".idx")
		if !strings.Contains(stats, "chain length = 1:") {
			t.Fatal("missing delta")
		}
		store := objects{dir: dir, budget: 128 << 20}
		for id, want := range map[string]string{x: a, y: b} {
			got, err := store.lookup(id, "blob", 0)
			if err != nil || string(got) != want {
				t.Fatal(ofs, err)
			}
		}
	}
}
