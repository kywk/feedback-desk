package evidence

import (
	"context"
	"database/sql"
	"io"
	"os"
	"strings"
)

type local struct{ root *os.Root }

// NewLocal requires a dedicated private directory. No path is supplied by the caller of Stage.
func NewLocal(db *sql.DB, dir string, check Check) (*Store, error) {
	if db == nil || check == nil {
		return nil, ErrDenied
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, ErrStorage
	}
	info, err := root.Stat(".")
	if err != nil || info.Mode().Perm()&0077 != 0 {
		root.Close()
		return nil, ErrStorage
	}
	return &Store{db, &local{root}, check}, nil
}

func (l *local) close() error { return l.root.Close() }

func (l *local) put(ctx context.Context, key, output string) error {
	if ctx.Err() != nil || !hostRef.MatchString(key) {
		return ErrStorage
	}
	f, err := l.root.OpenFile(strings.TrimPrefix(key, "collie/"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ErrStorage
	}
	_, err = f.WriteString(output)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return ErrStorage
	}
	return nil
}

func (l *local) get(ctx context.Context, key string, size int64) (string, error) {
	if ctx.Err() != nil || !hostRef.MatchString(key) {
		return "", ErrStorage
	}
	name := strings.TrimPrefix(key, "collie/")
	info, err := l.root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != size {
		return "", ErrStorage
	}
	f, err := l.root.Open(name)
	if err != nil {
		return "", ErrStorage
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, size))
	return string(data), err
}
