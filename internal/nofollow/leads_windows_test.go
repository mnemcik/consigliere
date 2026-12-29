package nofollow

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// folder returns a new folder with its links and short names resolved.
func folder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// symlink makes a symbolic link to a folder without looking at its target, which
// os.Symlink does.
func symlink(t *testing.T, target, at string) {
	t.Helper()
	to, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(at)
	if err != nil {
		t.Fatal(err)
	}
	const folderLink, withoutExtraRights = 1, 2
	if err := syscall.CreateSymbolicLink(name, to, folderLink|withoutExtraRights); err != nil {
		t.Skipf("can't make a symbolic link here: %v", err)
	}
}

func junction(t *testing.T, target, at string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil { //nolint:gosec // a test fixture
		t.Fatalf("junction: %v %s", err, out)
	}
}

func onShare(p string) string { return `\\localhost\` + strings.Replace(p, ":", "$", 1) }

// R1, R2 (specs/gh-586-link-targets), A2, A3, A7, A8: where a path leads. No share
// here exists, so an answer other than nil isn't from a lookup.
func TestLeads(t *testing.T) {
	const share = `\\localhost\no-such-share\x`
	dir := folder(t)
	at := func(rel string) string { return filepath.Join(dir, rel) }
	for _, d := range []string{"real", `real\sub`} {
		if err := os.Mkdir(at(d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	symlink(t, share, at("share"))
	symlink(t, "share", at("chain"))
	symlink(t, `..\share`, at(`real\up`))
	symlink(t, `real\..\share`, at("dots"))
	symlink(t, `none\..\share`, at("dotsmissing"))
	symlink(t, `\no-such-folder`, at("rooted"))
	symlink(t, `real.`, at("dot"))
	symlink(t, at("real"), at("local"))
	symlink(t, `real\none`, at("missing"))
	symlink(t, "loop", at("loop"))
	symlink(t, `\\?\UNC\localhost\no-such-share\x`, at("long"))
	symlink(t, `\\.\pipe\x`, at("device"))
	symlink(t, `\Device\Mup\localhost\no-such-share`, at("object"))
	junction(t, at("real"), at("jlocal"))
	junction(t, at("real")+`\`, at("jslash"))
	junction(t, at("share"), at("jshare"))
	junction(t, `C:\no-such-folder`, at("jmissing"))

	for _, tc := range []struct {
		path string
		want error
	}{
		{"real", nil},
		{`real\none\x`, nil},
		{"local", nil},
		{`local\sub`, nil},
		{"missing", nil},
		{`jlocal\sub`, nil},
		{`jslash\sub`, nil},
		{"jmissing", nil},
		{"share", ErrElsewhere},
		{`share\a\b`, ErrElsewhere},
		{"chain", ErrElsewhere},
		{`real\up`, ErrElsewhere},
		{`local\up`, ErrElsewhere},
		{"dots", ErrLinks},
		{"dotsmissing", ErrLinks},
		{"rooted", ErrLinks},
		{"dot", ErrLinks},
		{`local\..\share`, ErrElsewhere},
		{"jshare", ErrElsewhere},
		{`jshare\a`, ErrElsewhere},
		{"long", ErrElsewhere},
		{"device", ErrElsewhere},
		{"object", ErrLinks},
		{"loop", ErrLinks},
	} {
		if err := Leads(at(tc.path), dir); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.path, err, tc.want)
		}
		// Seen from another folder, the path isn't below it.
		if err := Leads(at(tc.path), folder(t)); !errors.Is(err, tc.want) {
			t.Errorf("%s from another folder: %v, want %v", tc.path, err, tc.want)
		}
	}
	// The folder that looks isn't checked, and its share counts as it resolves.
	there := onShare(at("real"))
	if _, err := os.Stat(there); err != nil {
		t.Fatalf("no share for the drive here: %v", err)
	}
	symlink(t, there, at("there"))
	if err := Leads(at(`there\sub`), at("there")); err != nil {
		t.Errorf("the looking folder itself was checked: %v", err)
	}
	for _, tc := range []struct {
		path, base string
		want       error
	}{
		{there + `\sub`, at("there"), nil},
		{there + `\sub`, there, nil},
		{strings.ToUpper(there) + `\sub`, there, nil},
		{there + `\sub`, dir, ErrElsewhere},
		{share, there, ErrElsewhere},
		{at("real"), there, nil},
	} {
		if err := Leads(tc.path, tc.base); !errors.Is(err, tc.want) {
			t.Errorf("%s from %s: %v, want %v", tc.path, tc.base, err, tc.want)
		}
	}
	// A path from the current folder.
	t.Chdir(dir)
	if err := Leads("share", "."); !errors.Is(err, ErrElsewhere) {
		t.Errorf("a relative path: %v", err)
	}
	if err := Leads("real", "."); err != nil {
		t.Errorf("a relative path: %v", err)
	}
}

// R1, A8: ".." in a link's target counts from the target of a symbolic link before it.
// The decoy is where the path as it is written would lead. A plain read shows that
// Windows does the same.
func TestLeadsUpPastASymbolicLink(t *testing.T) {
	dir := folder(t)
	at := func(rel string) string { return filepath.Join(dir, rel) }
	for _, d := range []string{`near\s`, `far\ws`, `far\s`} {
		if err := os.MkdirAll(at(d), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	symlink(t, at(`far\ws`), at(`near\ws`))
	symlink(t, `..\s`, at(`far\ws\up`))
	if err := os.WriteFile(at(`far\s\f`), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(at(`near\ws\up\f`)); err != nil {
		t.Errorf("Windows goes the other way: %v", err)
	}
	check := func(want error) {
		t.Helper()
		for _, base := range []string{at(`near\ws`), at("near")} {
			if err := Leads(at(`near\ws\up`), base); !errors.Is(err, want) {
				t.Errorf("from %s: %v, want %v", base, err, want)
			}
		}
	}
	elsewhere := func(p string) {
		t.Helper()
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
		symlink(t, `\\localhost\no-such-share\x`, p)
	}
	check(nil)
	elsewhere(at(`near\s`))
	check(nil)
	elsewhere(at(`far\s`))
	check(ErrElsewhere)
}

// R1a, A8: ".." doesn't lead out of a junction, nor out of a drive.
func TestLeadsUpOutOfAJunction(t *testing.T) {
	dir := folder(t)
	at := func(rel string) string { return filepath.Join(dir, rel) }
	if err := os.MkdirAll(at(`real\sub`), 0o750); err != nil {
		t.Fatal(err)
	}
	junction(t, at("real"), at("j"))
	symlink(t, `..\x`, at(`real\up`))
	symlink(t, `..\sub`, at(`real\sub\in`))
	symlink(t, `..\..\x`, at(`real\sub\out`))
	symlink(t, strings.Repeat(`..\`, 40)+"x", at("top"))
	for _, tc := range []struct {
		path, base string
		want       error
	}{
		{`real\up`, "real", nil},
		{`j\up`, "j", ErrLinks},
		{`j\up`, "", ErrLinks},
		{`j\sub\in`, "j", nil},
		{`j\sub\out`, `j\sub`, ErrLinks},
		{"top", "", ErrLinks},
	} {
		if err := Leads(at(tc.path), at(tc.base)); !errors.Is(err, tc.want) {
			t.Errorf("%s from %s: %v, want %v", tc.path, tc.base, err, tc.want)
		}
	}
}

// R1a, A8: the one form that is followed, for a link's target and for a path.
func TestWrittenForm(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\`: true, `c:\a`: true, `C:\a b\c.d\`: true, `C:\.git\a~1`: true,
		`\\host\share`: true, `\\host\c$\a`: true, `\\host\share\`: true,
		`a`: true, `a\b\`: true, `..`: true, `..\`: true, `..\..\a`: true, `..a`: true,

		``: false, `C:`: false, `C:a`: false, `C:..\a`: false, `C:\\a`: false, `C:\a\\b`: false,
		`C:/a`: false, `a/b`: false, `../a`: false, `\`: false, `\a`: false, `\Device\a`: false,
		`.`: false, `.\a`: false, `a\.\b`: false, `a\..`: false, `a\..\b`: false, `..\a\..\b`: false, `..\\a`: false,
		`C:\..\a`: false, `a.`: false, `a.\b`: false, `a...\b`: false, `...`: false, `a `: false, `a \b`: false, `.. \a`: false, ` `: false,
		`a:b`: false, `C:\a:b`: false, `a*`: false, `a?`: false, `a|b`: false, `"a"`: false, `<a`: false, "a\x01": false, "a\x00": false,
		`\\host\share \a`: false, `\\host.\share\a`: false, `\\?\C:\a`: false, `\\.\C:\a`: false, `\??\C:\a`: false,
	} {
		if got := written(p); got != want {
			t.Errorf("%q: %v", p, got)
		}
	}
	dir := folder(t)
	for name, want := range map[string]error{
		`a`: nil, `a\b`: nil, `a `: ErrLinks, `a \b`: ErrLinks, `a.\b`: ErrLinks, `...\b`: ErrLinks, `a:b`: ErrLinks, `a*`: ErrLinks,
	} {
		for _, base := range []string{dir, filepath.Join(dir, "other")} {
			if err := Leads(dir+`\`+name, base); !errors.Is(err, want) {
				t.Errorf("%q from %s: %v, want %v", name, base, err, want)
			}
		}
		t.Chdir(dir)
		if err := Leads(name, "."); !errors.Is(err, want) {
			t.Errorf("%q from the current folder: %v, want %v", name, err, want)
		}
	}
}

// R2, A8: the looking folder isn't checked, but it is when it is written in another case.
func TestLeadsFromAnotherSpelling(t *testing.T) {
	dir := folder(t)
	symlink(t, `\\localhost\no-such-share\x`, filepath.Join(dir, "ws"))
	at, other := filepath.Join(dir, "ws"), filepath.Join(dir, "WS")
	for _, tc := range []struct {
		path string
		want error
	}{{at, nil}, {other, ErrElsewhere}, {other + `\a`, ErrElsewhere}} {
		if err := Leads(tc.path, at); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.path, err, tc.want)
		}
	}
	for b, want := range map[string]bool{`\\HOST\Share`: true, "\\\\ho\u017ft\\share": false} {
		if sameShare(`\\host\share`, b) != want {
			t.Errorf("%q: %v", b, !want)
		}
	}
}

// A8: more links than Leads goes through, and as many as it does.
func TestLeadsThroughManyLinks(t *testing.T) {
	dir := folder(t)
	name := func(i int) string { return filepath.Join(dir, fmt.Sprintf("l%d", i)) }
	if err := os.Mkdir(name(0), 0o750); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= maxLinks+1; i++ {
		symlink(t, filepath.Base(name(i-1)), name(i))
	}
	if err := Leads(name(maxLinks), dir); err != nil {
		t.Errorf("%d links: %v", maxLinks, err)
	}
	if err := Leads(name(maxLinks+1), dir); !errors.Is(err, ErrLinks) {
		t.Errorf("%d links: %v", maxLinks+1, err)
	}
}

// A8: a volume that is mounted in a folder is part of the path like any folder.
func TestLeadsThroughAMountedVolume(t *testing.T) {
	dir := folder(t)
	out, err := exec.CommandContext(t.Context(), "mountvol", filepath.VolumeName(dir)+`\`, "/L").Output() //nolint:gosec // a test fixture
	if err != nil {
		t.Skipf("no volume name: %v", err)
	}
	at := filepath.Join(dir, "vol")
	if err := os.Mkdir(at, 0o750); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "mountvol", at, strings.TrimSpace(string(out))).CombinedOutput(); err != nil { //nolint:gosec // as above
		t.Skipf("can't mount a volume here: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("mountvol", at, "/D").Run() }) //nolint:gosec,noctx // as above, after the test's context ended
	if err := Leads(filepath.Join(at, "Windows"), dir); err != nil {
		t.Errorf("a mounted volume: %v", err)
	}
	junction(t, strings.TrimSpace(string(out))+`Windows\`, filepath.Join(dir, "inside"))
	if err := Leads(filepath.Join(dir, "inside"), dir); !errors.Is(err, ErrElsewhere) {
		t.Errorf("a folder in a volume: %v", err)
	}
}

// A8: a reparse point that is neither a symbolic link nor a junction isn't a link.
// CI has no sync client to make one, so its kind is made up.
func TestLeadsOtherReparsePoint(t *testing.T) {
	info := fakeInfo{mode: os.ModeIrregular}
	p := filepath.Join(folder(t), "f")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if target, kind := linkTarget(p, info); target != "" || kind != notALink {
		t.Errorf("an irregular file: %q %v", target, kind)
	}
	// A symbolic link whose target can't be read still counts as one.
	if target, kind := linkTarget(p, fakeInfo{mode: os.ModeSymlink}); kind != symbolicLink || target != "" {
		t.Errorf("a link that can't be read: %q %v", target, kind)
	}
	// So does an entry that Windows can't say the kind of.
	if target, kind := linkTarget(p+"none", info); target != "" || kind != junctionLink {
		t.Errorf("an entry of an unknown kind: %q %v", target, kind)
	}
}

// fakeInfo is a file of a kind that a test can't make.
type fakeInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (i fakeInfo) Mode() os.FileMode { return i.mode }
