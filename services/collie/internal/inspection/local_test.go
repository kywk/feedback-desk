package inspection

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (string, string) {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("COLLIE_REPOSITORY_ROOT", root)
	dir := root + "/demo"
	write := func(name string, data []byte) {
		if e := os.MkdirAll(filepath.Dir(dir+"/"+name), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(dir+"/"+name, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	obj := func(kind, body string) string {
		raw := []byte(fmt.Sprintf("%s %d\x00%s", kind, len(body), body))
		id := hash(raw, 40)
		var b bytes.Buffer
		z := zlib.NewWriter(&b)
		z.Write(raw)
		z.Close()
		write(".git/objects/"+id[:2]+"/"+id[2:], b.Bytes())
		return id
	}
	binary := func(id string) string { b, _ := hex.DecodeString(id); return string(b) }
	blob := obj("blob", "sample")
	sub := obj("tree", "100644 file\x00"+binary(blob))
	tree := obj("tree", "40000 src\x00"+binary(sub))
	base := obj("commit", "tree "+tree+"\nauthor Test <test@example.invalid> 1 +0000\ncommitter Test <test@example.invalid> 1 +0000\n\nfixture\n")
	write(".git/HEAD", []byte("ref: refs/heads/main\n"))
	write(".git/refs/heads/main", []byte(base+"\n"))
	write("src/file", []byte("sample"))
	return dir, base
}

func TestLocal(t *testing.T) {
	dir, base := fixture(t)
	check := func(id, name string, want bool) {
		t.Helper()
		if (verify(dir, "main", id, []string{name}) == nil) != want {
			t.Fatal(name)
		}
	}
	check(base, "src/file", true)
	check(strings.Repeat("a", 40), "src/file", false)
	for _, p := range []string{"src/../file", "src", "src/missing", "src/File", ".Git/HEAD", "/src/file", "src/*", "src//file"} {
		check(base, p, false)
	}
	if e := os.WriteFile(dir+"/src/file", []byte("dirty"), 0600); e != nil {
		t.Fatal(e)
	}
	check(base, "src/file", false)
	if e := os.WriteFile(dir+"/src/file", []byte("sample"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(dir+"/src", dir+"/other"); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink("other", dir+"/src"); e != nil {
		t.Fatal(e)
	}
	check(base, "src/file", false)
	if permitted([]string{"src/file", "private/file"}, []string{"src/**"}) {
		t.Fatal("partial grant")
	}
}
