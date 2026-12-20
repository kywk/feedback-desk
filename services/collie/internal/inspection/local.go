package inspection

import (
	"bytes"
	"compress/zlib"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

var component = regexp.MustCompile(`^[A-Za-z0-9._@+-]+$`)
var oid = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

func safe(name string) bool {
	if len(name) > 1024 {
		return false
	}
	for _, s := range strings.Split(name, "/") {
		if !component.MatchString(s) || s == "." || s == ".." || strings.EqualFold(s, ".git") {
			return false
		}
	}
	return true
}

// Walk from / with pinned directory descriptors, never following a link.
// O_NONBLOCK prevents a substituted FIFO from hanging the inspector.
func open(dir string, file string) (*os.File, error) {
	return walk(dir, file, false)
}
func walk(dir, file string, directory bool) (*os.File, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(dir, "/")+"/"+file, "/")
	for i, p := range parts {
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
		if directory || i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		}
		next, e := unix.Openat(fd, p, flags, 0)
		unix.Close(fd)
		if e != nil {
			return nil, e
		}
		fd = next
	}
	f := os.NewFile(uintptr(fd), file)
	var st unix.Stat_t
	if unix.Fstat(fd, &st) != nil || !directory && (st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1) {
		f.Close()
		return nil, denied
	}
	return f, nil
}

func read(dir, file string, limit int64) ([]byte, error) {
	f, e := open(dir, file)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, denied
	}
	return b, nil
}

func hash(b []byte, n int) string {
	if n == 40 {
		return fmt.Sprintf("%x", sha1.Sum(b))
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Never load Git config, hooks, filters,
// replacement refs or alternate object stores.
func (store *objects) object(id, kind string) ([]byte, error) {
	if !oid.MatchString(id) {
		return nil, denied
	}
	data, e := read(store.dir, ".git/objects/"+id[:2]+"/"+id[2:], 4<<20)
	if errors.Is(e, os.ErrNotExist) {
		return store.lookup(id, kind, 0)
	}
	if e != nil {
		return nil, e
	}
	z, e := zlib.NewReader(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	defer z.Close()
	raw, e := io.ReadAll(io.LimitReader(z, (4<<20)+1))
	header, body, ok := bytes.Cut(raw, []byte{0})
	if e != nil || len(raw) > 4<<20 || !ok || string(header) != fmt.Sprintf("%s %d", kind, len(body)) || hash(raw, len(id)) != id {
		return nil, denied
	}
	return body, nil
}

func entry(tree []byte, name string, n int) (string, string, error) {
	var mode, id string
	for len(tree) > 0 {
		item, rest, ok := bytes.Cut(tree, []byte{0})
		m, key, split := bytes.Cut(item, []byte(" "))
		if !ok || !split || len(rest) < n {
			return "", "", denied
		}
		if strings.EqualFold(string(key), name) {
			if id != "" || string(key) != name {
				return "", "", denied
			}
			mode, id = string(m), hex.EncodeToString(rest[:n])
		}
		tree = rest[n:]
	}
	if id == "" {
		return "", "", denied
	}
	return mode, id, nil
}

func verify(dir, branch, base string, paths []string) error {
	return snapshot(dir, branch, base, paths, nil)
}

type File struct {
	Data       []byte
	Executable bool
}

func snapshot(dir, branch, base string, paths []string, files map[string]File) error {
	root := os.Getenv("COLLIE_REPOSITORY_ROOT")
	if !filepath.IsAbs(root) || root == "/" || filepath.Clean(root) != root || filepath.Clean(dir) != dir || !strings.HasPrefix(dir, root+"/") || !safe(branch) || strings.HasPrefix(branch, "-") || strings.Contains(branch, "..") || !oid.MatchString(base) || len(paths) == 0 {
		return denied
	}
	for _, part := range strings.Split(branch, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") || strings.HasSuffix(part, ".") {
			return denied
		}
	}
	check := func() bool {
		ref := "refs/heads/" + branch
		h, e := read(dir, ".git/HEAD", 1100)
		b, err := read(dir, ".git/"+ref, 65)
		if e != nil || string(h) != "ref: "+ref+"\n" {
			return false
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err == nil && string(b) == base+"\n"
		}
		packed, err := read(dir, ".git/packed-refs", 4<<20)
		if err != nil {
			return false
		}
		found := false
		for line := range strings.SplitSeq(string(packed), "\n") {
			id, key, _ := strings.Cut(line, " ")
			if key == ref {
				if found || id != base {
					return false
				}
				found = true
			}
		}
		return found
	}
	if !check() {
		return denied
	}
	store := objects{dir: dir, budget: 128 << 20}
	commit, e := store.object(base, "commit")
	first, _, ok := bytes.Cut(commit, []byte("\n"))
	tree, found := strings.CutPrefix(string(first), "tree ")
	if e != nil || !ok || !found || len(tree) != len(base) {
		return denied
	}
	cache := map[string][]byte{}
	total := 0
	for _, name := range paths {
		if !safe(name) {
			return denied
		}
		id := tree
		parts := strings.Split(name, "/")
		for i, part := range parts {
			if cache[id] == nil {
				body, e := store.object(id, "tree")
				total += len(body)
				if e != nil || total > 16<<20 {
					return denied
				}
				cache[id] = body
			}
			mode, next, e := entry(cache[id], part, len(base)/2)
			if e != nil {
				return denied
			}
			if i < len(parts)-1 {
				if mode != "40000" {
					return denied
				}
				id = next
				continue
			}
			if mode != "100644" && mode != "100755" {
				return denied
			}
			blob, e := store.object(next, "blob")
			total += len(blob)
			if e != nil || total > 16<<20 {
				return denied
			}
			if files != nil {
				files[name] = File{blob, mode == "100755"}
			}
			f, e := open(dir, name)
			if e != nil {
				return denied
			}
			info, statErr := f.Stat()
			data, readErr := io.ReadAll(io.LimitReader(f, int64(len(blob))+1))
			f.Close()
			if statErr != nil || readErr != nil || (info.Mode()&0100 != 0) != (mode == "100755") || !bytes.Equal(data, blob) {
				return denied
			}
		}
	}
	if !check() {
		return denied
	}
	return nil
}
