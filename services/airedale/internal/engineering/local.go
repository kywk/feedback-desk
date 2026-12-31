package engineering

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// LocalCopy is the synthetic adapter's isolated tree. It accepts only
// operator-supplied snapshots indexed by scope ID. No repository URL,
// commands, hooks or user-supplied filesystem paths enter the runner.
type LocalCopy struct {
	tree   *os.Root
	base   map[string]string
	head   string
	branch string
}

func snapshotDigest(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func syntheticID(key string) bool {
	u, err := uuid.Parse(key)
	return err == nil && u.Version() == 7 && u.String() == key
}

// Provision never adopts a pre-existing copy, even on retry. The operator
// retains an interrupted copy until the operation has been reconciled.
func Provision(root *os.Root, key, branch string, files map[string][]byte) (*LocalCopy, error) {
	if !syntheticID(key) || branch != "task/"+key || len(files) == 0 {
		return nil, fs.ErrInvalid
	}
	if err := root.Mkdir(key, 0700); err != nil {
		return nil, err
	}
	dir, err := root.OpenRoot(key)
	if err != nil {
		return nil, err
	}
	c := &LocalCopy{tree: dir, branch: branch, base: map[string]string{}}
	for scope, data := range files {
		if !syntheticID(scope) {
			dir.Close()
			return nil, fs.ErrInvalid
		}
		if err := dir.WriteFile(scope, data, 0600); err != nil {
			dir.Close()
			return nil, err
		}
		c.base[scope] = snapshotDigest(data)
	}
	c.head = snapshotDigest(c.base)
	return c, nil
}

func (c *LocalCopy) Close() error { return c.tree.Close() }

func (c *LocalCopy) Modify(scope string, content []byte) error {
	if c.base[scope] == "" {
		return fs.ErrPermission
	}
	info, err := c.tree.Lstat(scope)
	if err != nil || !info.Mode().IsRegular() {
		return fs.ErrPermission
	}
	return c.tree.WriteFile(scope, content, 0600)
}

type Difference struct {
	Scopes []string
	Digest string
	Clean  bool
	tree   string
}

// Diff scans all entries, so an undeclared path cannot disappear from review.
func (c *LocalCopy) Diff() (Difference, error) {
	files, err := fs.ReadDir(c.tree.FS(), ".")
	if err != nil || len(files) != len(c.base) {
		return Difference{}, fs.ErrInvalid
	}
	actual := map[string]string{}
	scopes := []string{}
	for _, file := range files {
		key := file.Name()
		if !file.Type().IsRegular() || c.base[key] == "" {
			return Difference{}, fs.ErrPermission
		}
		data, err := c.tree.ReadFile(key)
		if err != nil {
			return Difference{}, err
		}
		actual[key] = snapshotDigest(data)
		if actual[key] != c.base[key] {
			scopes = append(scopes, key)
		}
	}
	tree := snapshotDigest(actual)
	return Difference{Scopes: scopes, Digest: "sha256:" + snapshotDigest([]any{c.base, actual}), Clean: tree == c.head, tree: tree}, nil
}

// Seal records a synthetic revision only if the tested bytes still match.
func (c *LocalCopy) Seal(tested Difference) (string, error) {
	d, err := c.Diff()
	if err != nil || d.Clean || d.Digest != tested.Digest || !slices.Equal(d.Scopes, tested.Scopes) {
		return "", errors.New("unverified working copy")
	}
	c.head = d.tree
	return snapshotDigest([]string{c.branch, c.head}), nil
}

// Artifact is a local CI receipt for a pinned synthetic merge. Credentials,
// provider endpoints and production actions are outside this adapter.
func (c *LocalCopy) Artifact(merge, profile string) (string, error) {
	d, err := c.Diff()
	if err != nil || !d.Clean || !syntheticID(profile) || len(merge) != 64 || strings.Trim(merge, "0123456789abcdef") != "" {
		return "", fs.ErrInvalid
	}
	return "sha256:" + snapshotDigest([]string{merge, profile, c.head}), nil
}

// Cleanup is called by the owner only for an authorized cleanup request.
// Recheck identity and contents immediately before removing just the files
// provisioned by this instance. Never recursively remove a directory.
func (c *LocalCopy) Cleanup(root *os.Root, key string) error {
	if c.branch != "task/"+key {
		return fs.ErrPermission
	}
	current, err := root.Lstat(key)
	if err != nil || !current.IsDir() || current.Mode().Perm() != 0700 {
		return fs.ErrPermission
	}
	owned, err := c.tree.Stat(".")
	if err != nil || !os.SameFile(current, owned) {
		return fs.ErrPermission
	}
	diff, err := c.Diff()
	if err != nil || !diff.Clean {
		return fs.ErrPermission
	}
	for scope := range c.base {
		if err := c.tree.Remove(scope); err != nil {
			return err
		}
	}
	return root.Remove(key)
}
