//go:build windows

package nofollow

import (
	"io/fs"
	"testing"
)

// TestIsRegularWindows: a file that is a reparse point other than a link
// (ModeIrregular alone, as a cloud file on demand) counts as regular; a link,
// a folder (also one that is such a reparse point) and a device don't.
func TestIsRegularWindows(t *testing.T) {
	for _, tt := range []struct {
		mode fs.FileMode
		want bool
	}{
		{0o666, true},
		{fs.ModeIrregular | 0o666, true},
		{fs.ModeSymlink | 0o666, false},
		{fs.ModeDir | 0o777, false},
		{fs.ModeDir | fs.ModeIrregular | 0o777, false},
		{fs.ModeDevice | fs.ModeCharDevice | 0o666, false},
		{fs.ModeNamedPipe | 0o666, false},
	} {
		if got := isRegular(tt.mode); got != tt.want {
			t.Errorf("isRegular(%v) = %v, want %v", tt.mode, got, tt.want)
		}
	}
}
