package repairworker

import (
	"os"
	"path/filepath"
	"syscall"

	"collie/internal/repair"
	"collie/internal/repairobjects"
	"collie/internal/repairsandbox"
	"collie/internal/source"
)

// NewSandbox creates one supervisor for Stage, Run and Inspect.
func NewSandbox(scope source.Scope, root string) (*repairsandbox.Adapter, error) {
	objects, err := repairobjects.New(scope, root)
	if err != nil {
		return nil, err
	}
	bin := filepath.Join(root, "repair-runner")
	info, err := os.Lstat(bin)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0122 != 0100 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, repair.ErrStopped
	}
	dir, err := os.MkdirTemp(root, "attempts-")
	if err != nil {
		return nil, err
	}
	return repairsandbox.New(dir, bin, objects)
}
