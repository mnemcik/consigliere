//go:build windows

package nofollow

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// TestModeIsRegularWindows: a file that is a reparse point other than a link
// (ModeIrregular alone, as a cloud file on demand) counts as regular; a link,
// a folder, a junction (ModeIrregular alone with the directory attribute)
// and a device don't.
func TestModeIsRegularWindows(t *testing.T) {
	const dir = syscall.FILE_ATTRIBUTE_DIRECTORY
	const reparse = syscall.FILE_ATTRIBUTE_REPARSE_POINT
	for _, tt := range []struct {
		name  string
		mode  fs.FileMode
		attrs uint32
		want  bool
	}{
		{"file", 0o666, syscall.FILE_ATTRIBUTE_ARCHIVE, true},
		{"cloud file", fs.ModeIrregular | 0o666, reparse, true},
		{"junction", fs.ModeIrregular | 0o666, dir | reparse, false},
		{"symlink", fs.ModeSymlink | 0o666, reparse, false},
		{"folder", fs.ModeDir | 0o777, dir, false},
		{"cloud folder", fs.ModeDir | fs.ModeIrregular | 0o777, dir | reparse, false},
		{"device", fs.ModeDevice | fs.ModeCharDevice | 0o666, 0, false},
		{"pipe", fs.ModeNamedPipe | 0o666, 0, false},
	} {
		if got := modeIsRegular(tt.mode, tt.attrs); got != tt.want {
			t.Errorf("%s: modeIsRegular(%v, %#x) = %v, want %v", tt.name, tt.mode, tt.attrs, got, tt.want)
		}
	}
}

// TestIsRegularReadsAttributes: the attributes come from the FileInfo Lstat
// returns (a folder's carry the directory attribute, a file's don't), so a
// real file counts and a real folder doesn't.
func TestIsRegularReadsAttributes(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.md")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(file)
	if err != nil {
		t.Fatal(err)
	}
	if !isRegular(fi) {
		t.Error("a regular file doesn't count as regular")
	}
	di, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if isRegular(di) {
		t.Error("a folder counts as regular")
	}
	if attributes(di)&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		t.Errorf("a folder's attributes %#x lack the directory attribute", attributes(di))
	}
	if attributes(fi)&syscall.FILE_ATTRIBUTE_DIRECTORY != 0 {
		t.Errorf("a file's attributes %#x carry the directory attribute", attributes(fi))
	}
}
