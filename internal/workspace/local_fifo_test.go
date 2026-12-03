//go:build !windows

package workspace

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A FIFO at the file's path is refused without blocking on it.
func TestLoadLocalRefusesFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, LocalConfigFile), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if _, err := LoadLocal(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("err = %v, want not a regular file", err)
	}
}
