//go:build !windows

package workspace

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A FIFO at .cg.json counts as a file that can't be read, without blocking.
func TestInspectFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, ConfigFile), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if _, err := Inspect(dir); !Held(err) {
		t.Errorf("Inspect: %v, want a file that can't be read", err)
	}
	if cfg, err := Detect(dir); cfg != nil || err == nil {
		t.Errorf("Detect = %+v, %v, want an error", cfg, err)
	}
}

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
