package nofollow

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf16"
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
	symlink(t, `.\real\sub`, at("here"))
	symlink(t, `.\..\real`, at(`real\sub\here`))
	symlink(t, `.\share`, at("hereshare"))
	symlink(t, `.\..\share`, at(`real\upshare`))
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
		{"here", nil},
		{`real\sub\here`, nil},
		{"hereshare", ErrElsewhere},
		{`real\upshare`, ErrElsewhere},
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
	// Windows reads "." the same way.
	if a, err := os.Stat(at("here")); err != nil {
		t.Error(err)
	} else if b, err := os.Stat(at(`real\sub`)); err != nil || !os.SameFile(a, b) {
		t.Errorf("another folder: %v", err)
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

// R1a, A8: a relative target isn't followed when the path began on a share and a link
// has led to another volume.
func TestLeadsOnAnotherVolume(t *testing.T) {
	dir := folder(t)
	at := func(rel string) string { return filepath.Join(dir, rel) }
	if err := os.MkdirAll(at(`real\sub`), 0o750); err != nil {
		t.Fatal(err)
	}
	there := onShare(dir)
	other := strings.Replace(there, "localhost", "127.0.0.1", 1)
	for _, p := range []string{there, other} {
		if _, err := os.Stat(p); err != nil {
			t.Skipf("no share for the drive here: %v", err)
		}
	}
	symlink(t, "sub", at(`real\rel`))
	symlink(t, at("real"), at("drive"))
	symlink(t, there+`\real`, at("share"))
	for _, tc := range []struct {
		what, path, base string
		want             error
	}{
		{"on a share", there + `\real\rel`, there, nil},
		{"to a drive, no relative target", there + `\drive\sub`, there, nil},
		{"to a drive", there + `\drive\rel`, there, ErrLinks},
		{"to a drive, in the looking folder's path", there + `\drive\rel`, there + `\drive`, ErrLinks},
		{"to the share as it resolves", other + `\share\sub`, other + `\share`, nil},
		{"to another name of the share, in the looking folder's path", other + `\share\rel`, other + `\share`, ErrLinks},
		{"from a drive", at(`drive\rel`), dir, nil},
		{"from a drive to a share", at(`share\rel`), at("share"), nil},
	} {
		if err := Leads(tc.path, tc.base); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.what, err, tc.want)
		}
	}
	// From the share as it is written to the share as it resolves, below the looking folder.
	symlink(t, there+`\real`, at(`real\again`))
	if err := Leads(other+`\share\again\rel`, other+`\share`); !errors.Is(err, ErrLinks) {
		t.Errorf("to the share as it resolves, then relative: %v", err)
	}
	if err := Leads(other+`\share\again\sub`, other+`\share`); err != nil {
		t.Errorf("to the share as it resolves: %v", err)
	}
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
		`a`: true, `a\b\`: true, `..`: true, `..\`: true, `..\..\a`: true, `..a`: true, `.\a`: true, `.\..\a`: true,

		``: false, `C:`: false, `C:a`: false, `C:..\a`: false, `C:\\a`: false, `C:\a\\b`: false,
		`C:/a`: false, `a/b`: false, `../a`: false, `\`: false, `\a`: false, `\Device\a`: false,
		`.`: false, `.\`: false, `.\.\a`: false, `..\.\a`: false, `a\.\b`: false, `a\..`: false, `a\..\b`: false, `..\a\..\b`: false, `..\\a`: false,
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

// volume returns the name of the volume that p is on, with a backslash at its end.
func volume(t *testing.T, p string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "mountvol", filepath.VolumeName(p)+`\`, "/L").Output() //nolint:gosec // a test fixture
	if err != nil {
		t.Skipf("no volume name: %v", err)
	}
	return strings.TrimSpace(string(out))
}

// R2, A8: the looking folder isn't checked, but it is when it is written in another case.
// Here it is a junction that would be refused.
func TestLeadsFromAnotherSpelling(t *testing.T) {
	dir := folder(t)
	at, other := filepath.Join(dir, "ws"), filepath.Join(dir, "WS")
	junction(t, volume(t, dir)+`Windows\`, at)
	for _, tc := range []struct {
		path string
		want error
	}{{at, nil}, {at + `\none`, nil}, {other, ErrElsewhere}, {other + `\none`, ErrElsewhere}} {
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
	vol := volume(t, dir)
	at := filepath.Join(dir, "vol")
	if err := os.Mkdir(at, 0o750); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "mountvol", at, vol).CombinedOutput(); err != nil { //nolint:gosec // a test fixture
		t.Skipf("can't mount a volume here: %v %s", err, out)
	}
	t.Cleanup(func() { _ = exec.Command("mountvol", at, "/D").Run() }) //nolint:gosec,noctx // as above, after the test's context ended
	if err := Leads(filepath.Join(at, "Windows"), dir); err != nil {
		t.Errorf("a mounted volume: %v", err)
	}
	info, err := os.Lstat(at)
	if err != nil {
		t.Fatal(err)
	}
	if target, kind := linkTarget(at, info); target != "" || kind != mountedVolume {
		t.Errorf("a mounted volume: %q %v", target, kind)
	}
	// The volume is the one that dir is on, so dir is in it too. ".." leads up to its
	// root, but not out of it.
	inside := strings.TrimPrefix(dir, filepath.VolumeName(dir)+`\`)
	up := strings.Repeat(`..\`, strings.Count(inside, `\`)+1)
	symlink(t, up+"none", filepath.Join(dir, "root"))
	symlink(t, up+`..\none`, filepath.Join(dir, "out"))
	for name, want := range map[string]error{"root": nil, "out": ErrLinks} {
		for _, base := range []string{dir, at, filepath.Join(at, inside)} {
			if err := Leads(filepath.Join(at, inside, name), base); !errors.Is(err, want) {
				t.Errorf("%s from %s: %v, want %v", name, base, err, want)
			}
		}
	}
	if read, err := os.Readlink(at); err != nil || !strings.HasPrefix(read, volumePrefix) {
		t.Errorf("not a mounted volume: %q %v", read, err)
	}
	junction(t, vol+`Windows\`, filepath.Join(dir, "inside"))
	if err := Leads(filepath.Join(dir, "inside"), dir); !errors.Is(err, ErrElsewhere) {
		t.Errorf("a folder in a volume: %v", err)
	}
}

// reparse is the data of a reparse point with target at offset from in the names, and
// length bytes long.
func reparse(tag uint32, target string, relative bool, from, length int) []byte {
	le := binary.LittleEndian
	var names []byte
	for _, c := range utf16.Encode([]rune(target)) {
		names = le.AppendUint16(names, c)
	}
	body := le.AppendUint16(le.AppendUint16(nil, uint16(from)), uint16(length)) //nolint:gosec // small
	body = le.AppendUint32(body, 0)
	if tag == tagSymlink {
		flags := uint32(0)
		if relative {
			flags = relativeFlag
		}
		body = le.AppendUint32(body, flags)
	}
	body = append(body, names...)
	data := le.AppendUint16(le.AppendUint32(nil, tag), uint16(len(body))) //nolint:gosec // small
	return append(le.AppendUint16(data, 0), body...)
}

// R1, R1a, A8: a link's data as anyone could have written it.
func TestParseReparse(t *testing.T) {
	whole := func(tag uint32, target string, relative bool) []byte {
		return reparse(tag, target, relative, 0, 2*len(target))
	}
	const a = `\??\C:\a`
	for name, tc := range map[string]struct {
		data   []byte
		target string
		kind   int
	}{
		"a drive":                  {whole(tagSymlink, a, false), `C:\a`, symbolicLink},
		"a share":                  {whole(tagSymlink, `\??\UNC\h\s`, false), `\\h\s`, symbolicLink},
		"relative":                 {whole(tagSymlink, `..\a`, true), `..\a`, symbolicLink},
		"a junction":               {whole(tagMountPoint, a+`\`, false), `C:\a\`, junctionLink},
		"a mounted volume":         {whole(tagMountPoint, `\??\Volume{1}\`, false), "", mountedVolume},
		"a folder in a volume":     {whole(tagMountPoint, `\??\Volume{1}\a\`, false), `\\?\Volume{1}\a\`, junctionLink},
		"a link to a volume":       {whole(tagSymlink, `\??\Volume{1}\`, false), `\\?\Volume{1}\`, symbolicLink},
		"part of the names":        {reparse(tagSymlink, "xx"+a+"yy", false, 4, 2*len(a)), `C:\a`, symbolicLink},
		"a file in the cloud":      {whole(0x9000001A, "x", false), "", notALink},
		"another tag, no data":     {reparse(0x9000001A, "", false, 0, 0)[:8], "", notALink},
		"a zero":                   {whole(tagSymlink, "a\x00\\..\\..\\b", true), "", symbolicLink},
		"a zero at the end":        {whole(tagMountPoint, a+"\x00", false), "", junctionLink},
		"no target":                {whole(tagSymlink, "", true), "", symbolicLink},
		"not from the object tree": {whole(tagSymlink, `C:\a`, false), "", symbolicLink},
		"not marked relative":      {whole(tagSymlink, `a`, false), "", symbolicLink},
		"longer than the names":    {reparse(tagSymlink, a, false, 0, 2*len(a)+2), "", symbolicLink},
		"from behind the names":    {reparse(tagMountPoint, a, false, 0xFFFE, 0xFFFE), "", junctionLink},
		"an odd length":            {reparse(tagSymlink, a, false, 0, 2*len(a)-1), "", symbolicLink},
		"an odd offset":            {reparse(tagSymlink, a, false, 1, 2), "", symbolicLink},
		"nothing":                  {nil, "", symbolicLink},
	} {
		if target, kind := parseReparse(tc.data); target != tc.target || kind != tc.kind {
			t.Errorf("%s: %q %v, want %q %v", name, target, kind, tc.target, tc.kind)
		}
	}
	// Cut short anywhere, a link has no target.
	for _, tag := range []uint32{tagSymlink, tagMountPoint} {
		data := whole(tag, a, false)
		for n := range data {
			if target, kind := parseReparse(data[:n]); target != "" || kind == notALink {
				t.Errorf("%x, %d bytes: %q %v", tag, n, target, kind)
			}
		}
	}
	// So has one whose own length is shorter than its names.
	data := whole(tagSymlink, a, false)
	data[4] -= 2
	if target, _ := parseReparse(data); target != "" {
		t.Errorf("a short length: %q", target)
	}
}

// R1, A8: an ordinary link's target is the one that Go reads.
func TestLinkTargetIsWhatGoReads(t *testing.T) {
	dir := folder(t)
	at := func(rel string) string { return filepath.Join(dir, rel) }
	if err := os.Mkdir(at("real"), 0o750); err != nil {
		t.Fatal(err)
	}
	symlink(t, at("real"), at("absolute"))
	symlink(t, `.\real`, at("relative"))
	symlink(t, `\\localhost\no-such-share\x`, at("share"))
	junction(t, at("real"), at("junction"))
	for name, want := range map[string]int{"absolute": symbolicLink, "relative": symbolicLink, "share": symbolicLink, "junction": junctionLink, "real": notALink} {
		info, err := os.Lstat(at(name))
		if err != nil {
			t.Fatal(err)
		}
		target, kind := linkTarget(at(name), info)
		read, err := os.Readlink(at(name))
		if kind != want || target != read || (err == nil) != (want != notALink) {
			t.Errorf("%s: %q %v, Go reads %q %v", name, target, kind, read, err)
		}
	}
	// An entry that can't be read counts as a link, with no target.
	for _, mode := range []os.FileMode{os.ModeSymlink, os.ModeIrregular} {
		for _, name := range []string{"real", "none"} {
			if target, kind := linkTarget(at(name), fakeInfo{mode: mode}); target != "" || kind == notALink {
				t.Errorf("%s as %v: %q %v", name, mode, target, kind)
			}
		}
	}
}

// fakeInfo is a file of a kind that a test can't make.
type fakeInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (i fakeInfo) Mode() os.FileMode { return i.mode }
