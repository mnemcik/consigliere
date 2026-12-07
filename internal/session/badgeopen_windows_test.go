//go:build windows

package session

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestLongPath(t *testing.T) {
	long := strings.Repeat("d", longPathMin)
	for _, c := range []struct{ in, want string }{
		{`C:\short\x.json`, `C:\short\x.json`},
		{`C:\` + long + `\x.json`, `\\?\C:\` + long + `\x.json`},
		{`C:/` + long + `/./x.json`, `\\?\C:\` + long + `\x.json`},
		{`\\srv\share\` + long + `\x.json`, `\\?\UNC\srv\share\` + long + `\x.json`},
		{`\\?\C:\` + long, `\\?\C:\` + long},
		{`rel\` + long, `rel\` + long},
		{`C:\` + long + `\x.json. `, `\\?\C:\` + long + `\x.json`},
		{`C:\` + long + `\trail.\x.json`, `\\?\C:\` + long + `\trail\x.json`},
		{`//?/C:/` + long, `//?/C:/` + long},
		{`\??\C:\` + long, `\??\C:\` + long},
		{`\\.\pipe\` + long, `\\.\pipe\` + long},
	} {
		if got := longPath(c.in); got != c.want {
			t.Errorf("longPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// A badge in a folder whose path is longer than MAX_PATH is read.
func TestReadContextLongPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), strings.Repeat("d", 120), strings.Repeat("e", 120))
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	writeCtx(t, root, "long", `{"area":"a","project":"p"}`)
	if c, err := ReadContext(root, "long"); err != nil || c == nil || c.Project != "p" {
		t.Fatalf("ReadContext = (%+v, %v), want project p", c, err)
	}
}

// irregularInfo is an os.FileInfo that Go would report for a file with a
// reparse point it doesn't know.
type irregularInfo struct{ os.FileInfo }

func (irregularInfo) Mode() os.FileMode { return os.ModeIrregular }

// A failed reparse-tag query is an error, not "no badge", so a writer doesn't
// start a badge over from nothing.
func TestBadgeIsFileQueryError(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "badge")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("query failed")
	orig := queryAttributeTag
	queryAttributeTag = func(windows.Handle, *fileAttributeTagInfo) error { return failed }
	t.Cleanup(func() { queryAttributeTag = orig })

	ok, err := badgeIsFile(f, irregularInfo{fi})
	if ok || !errors.Is(err, failed) || errors.Is(err, os.ErrNotExist) {
		t.Errorf("badgeIsFile = (%t, %v), want (false, the query error, not ErrNotExist)", ok, err)
	}
}
