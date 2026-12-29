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

// R1, A8: ".." in a link's target leads where Windows goes: through a symbolic link
// it counts from the target, through a junction from the folder the junction is in.
// Each case has a decoy where the other reading leads. What a plain read finds shows
// which one Windows takes.
// The names have no comma: mklink would split the folder there.
func TestLeadsUpFromALink(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(t *testing.T, target, at string)
		// real says that Windows counts from the target.
		real bool
	}{{"symlink", symlink, true}, {"junction", junction, false}} {
		for _, below := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s above=%v", tc.name, below), func(t *testing.T) {
				dir := folder(t)
				at := func(rel string) string { return filepath.Join(dir, rel) }
				for _, d := range []string{`near`, `far\ws`} {
					if err := os.MkdirAll(at(d), 0o750); err != nil {
						t.Fatal(err)
					}
				}
				tc.make(t, at(`far\ws`), at(`near\ws`))
				symlink(t, `..\s`, at(`far\ws\up`))
				taken, other := at(`near\s`), at(`far\s`)
				if tc.real {
					taken, other = other, taken
				}
				base := at(`near\ws`)
				if below {
					base = at("near")
				}
				check := func(want error) {
					t.Helper()
					if err := Leads(at(`near\ws\up`), base); !errors.Is(err, want) {
						t.Errorf("%v, want %v", err, want)
					}
				}
				for _, d := range []string{taken, other} {
					if err := os.Mkdir(d, 0o750); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(taken, "f"), nil, 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(at(`near\ws\up\f`)); err != nil {
					t.Errorf("Windows goes the other way: %v", err)
				}
				check(nil)
				if err := os.Remove(other); err != nil {
					t.Fatal(err)
				}
				symlink(t, `\\localhost\no-such-share\x`, other)
				check(nil)
				if err := os.RemoveAll(taken); err != nil {
					t.Fatal(err)
				}
				symlink(t, `\\localhost\no-such-share\x`, taken)
				check(ErrElsewhere)
			})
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
	// A symbolic link whose target can't be read is still one.
	if target, kind := linkTarget(p, fakeInfo{mode: os.ModeSymlink}); kind != symbolicLink || plain(target) {
		t.Errorf("a link that can't be read: %q %v", target, kind)
	}
}

// fakeInfo is a file of a kind that a test can't make.
type fakeInfo struct {
	os.FileInfo
	mode os.FileMode
}

func (i fakeInfo) Mode() os.FileMode { return i.mode }
