//go:build !windows

package ignored

import (
	"path/filepath"
	"syscall"
	"testing"
)

// A FIFO is undecided, and looking at it doesn't block.
func TestClassifyFIFO(t *testing.T) {
	base := t.TempDir()
	wt, main := filepath.Join(base, "wt"), filepath.Join(base, "main")
	tree(t, wt, map[string]string{"f": "1", "c/": ""})
	tree(t, main, map[string]string{"p": ""})
	for _, p := range []string{filepath.Join(wt, "p"), filepath.Join(main, "f"), filepath.Join(wt, "c", "CACHEDIR.TAG")} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"p", "f", "c/"} {
		if got := classifyOne(t, wt, main, name); got.Class != Undecided {
			t.Errorf("%s = %s (%s)", name, got.Class, got.Detail)
		}
	}
}
