//go:build !linux && !darwin

package keptfiles

import (
	"io/fs"
	"os"
)

// removeDirAt has no removal of folders only here, so it checks first.
func removeDirAt(dir *os.Root, _ *os.File, name string) error {
	info, err := dir.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return &fs.PathError{Op: "remove", Path: name, Err: errNotFolder}
	}
	return dir.Remove(name)
}
