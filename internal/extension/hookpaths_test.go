package extension

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mnemcik/consigliere/internal/workspace"
)

func stopHooksManifest(name string, wrappers ...string) *Manifest {
	m := &Manifest{Name: name}
	for _, w := range wrappers {
		m.Contributes.Hooks = append(m.Contributes.Hooks, HookContribution{Event: "Stop", Wrapper: "hooks/" + w})
	}
	return m
}

// #415 C1, C2: every pair sharing a path is reported once, in a stable order,
// also when three extensions share it or one wrapper serves several entries.
func TestCheckHooksReportsEachPairOnce(t *testing.T) {
	incoming := []*Manifest{
		stopHooksManifest("a", "b-c-x.sh", "b-c-x.sh", "b-a.sh"),
		stopHooksManifest("a-b", "c-x.sh", "a.sh"),
		stopHooksManifest("a-b-c", "x.sh"),
	}
	const shared = hooksDirRel + "/a-b-c-x.sh"
	want := []HookConflict{
		{Path: hooksDirRel + "/a-b-a.sh", First: "a", Second: "a-b"},
		{Path: shared, First: "a", Second: "a-b"},
		{Path: shared, First: "a", Second: "a-b-c"},
		{Path: shared, First: "a-b", Second: "a-b-c"},
	}
	for range 20 { // map order must not show
		if got := CheckHooks(nil, incoming); !reflect.DeepEqual(got, want) {
			t.Fatalf("conflicts = %+v\nwant %+v", got, want)
		}
	}
}

// #415 C1, C4: an incoming extension's own record doesn't count, a conflict
// between two installed ones isn't reported, and one with an installed
// extension names it as not applied.
func TestCheckHooksAgainstInstalled(t *testing.T) {
	path := hooksDirRel + "/a-b-x.sh"
	recorded := map[string]InstallPaths{
		"a":   {name: "a", paths: []string{path}},
		"a-b": {name: "a-b", paths: []string{path}},
	}
	if got := CheckHooks(recorded, []*Manifest{stopHooksManifest("c", "x.sh")}); len(got) != 0 {
		t.Errorf("unrelated install: conflicts = %+v", got)
	}
	if got := CheckHooks(recorded, []*Manifest{stopHooksManifest("a", "other.sh")}); len(got) != 0 {
		t.Errorf("a drops the file: conflicts = %+v", got)
	}
	want := []HookConflict{{Path: path, First: "a", Second: "a-b", NotApplied: "a"}}
	if got := CheckHooks(recorded, []*Manifest{stopHooksManifest("a-b", "x.sh")}); !reflect.DeepEqual(got, want) {
		t.Errorf("conflicts = %+v, want %+v", got, want)
	}
}

// #415 C1: a name listed twice brings two manifests; the paths of both count,
// whichever comes first.
func TestCheckHooksCountsBothManifestsOfOneName(t *testing.T) {
	path := hooksDirRel + "/a-b-x.sh"
	recorded := map[string]InstallPaths{"a-b": {name: "a-b", paths: []string{path}}}
	bad, good := stopHooksManifest("a", "b-x.sh"), stopHooksManifest("a", "own.sh")
	want := []HookConflict{{Path: path, First: "a", Second: "a-b", NotApplied: "a-b"}}
	for _, ms := range [][]*Manifest{{bad, good}, {good, bad}, {bad, bad}} {
		if got := CheckHooks(recorded, ms); !reflect.DeepEqual(got, want) {
			t.Errorf("conflicts = %+v, want %+v", got, want)
		}
	}
}

// #415 Records: no ledger records nothing, an unreadable one every path of the
// extension's install form, and a name that isn't valid is skipped.
func TestRecordedPaths(t *testing.T) {
	root := t.TempDir()
	writeRawLedger(t, root, `{"name":"p","hooks":[{"event":"Stop","wrapper":".claude/hooks/p-a.sh"}],"gitHooks":[".cg/git-hooks/pre-push.d/p-c.sh"]}`)
	if err := os.WriteFile(LedgerPath(root, "bad"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := RecordedPaths(root, []workspace.ExtensionRef{{Name: "p"}, {Name: "bad"}, {Name: "none"}, {Name: "../x"}})
	if len(got) != 3 {
		t.Fatalf("recorded = %+v", got)
	}
	for _, tc := range []struct {
		name, path string
		want       bool
	}{
		{"p", ".claude/hooks/p-a.sh", true},
		{"p", ".cg/git-hooks/pre-push.d/p-c.sh", true},
		{"p", ".claude/hooks/p-b.sh", false},
		{"none", ".claude/hooks/none-a.sh", false},
		{"bad", ".claude/hooks/bad-a.sh", true},
		{"bad", ".cg/git-hooks/pre-push.d/bad-a.sh", true},
		{"bad", ".claude/hooks/p-a.sh", false},
	} {
		h := got[tc.name]
		if h.has(tc.path) != tc.want {
			t.Errorf("%s has %s = %v, want %v", tc.name, tc.path, !tc.want, tc.want)
		}
	}
}

// #415: a ledger that a dangling symlink hides, its own or a folder's, is one
// that can't be read, not an extension with no ledger.
func TestRecordedPathsDanglingLedger(t *testing.T) {
	for _, link := range []string{".cg/ext/p.json", ".cg/ext", ".cg"} {
		root := t.TempDir()
		at := filepath.Join(root, filepath.FromSlash(link))
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("nowhere", at); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		if h := RecordedPaths(root, []workspace.ExtensionRef{{Name: "p"}})["p"]; !h.Unreadable {
			t.Errorf("%s dangling: recorded = %+v, want unreadable", link, h)
		}
	}
	for _, dir := range []string{".", ".cg", ".cg/ext"} {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
		if h := RecordedPaths(root, []workspace.ExtensionRef{{Name: "p"}})["p"]; h.Unreadable {
			t.Errorf("only %s exists: recorded = unreadable, want no ledger", dir)
		}
	}
}

// #415 K1: the kept paths leave the ledger that is reversed; the original
// isn't changed.
func TestKeepOthersFiles(t *testing.T) {
	shared, own := hooksDirRel+"/a-b-x.sh", hooksDirRel+"/a-own.sh"
	git := ".cg/git-hooks/pre-push.d/a-b-x.sh"
	l := &Ledger{Name: "a", Hooks: []LedgerHook{{"Stop", shared}, {"SessionStart", shared}, {"Stop", own}}, GitHooks: []string{git}}
	recorded := map[string]InstallPaths{
		"a":   {name: "a", paths: []string{shared, own, git}},
		"a-b": {name: "a-b", paths: []string{shared, git}},
	}
	got, kept := KeepOthersFiles(t.TempDir(), l, recorded)
	if !reflect.DeepEqual(got.Hooks, []LedgerHook{{"Stop", own}}) || len(got.GitHooks) != 0 {
		t.Errorf("left to reverse: %+v, %v", got.Hooks, got.GitHooks)
	}
	if want := []KeptFile{{Path: shared, Other: "a-b"}, {Path: git, Other: "a-b"}}; !reflect.DeepEqual(kept, want) {
		t.Errorf("kept = %+v, want %+v", kept, want)
	}
	if len(l.Hooks) != 3 || len(l.GitHooks) != 1 {
		t.Errorf("the ledger passed in changed: %+v", l)
	}
}

// #415 K1 with #406 A5: on Windows another spelling names the other
// extension's file, so the file stays while the registration under the removed
// extension's spelling goes.
func TestKeepOthersFilesOtherSpelling(t *testing.T) {
	defer func(v bool) { windowsNames = v }(windowsNames)
	windowsNames = true
	root := t.TempDir()
	rel := hooksDirRel + "/a-b-x.sh"
	file := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	if err := registerHooks(root, []hookReg{{Event: "Stop", CommandRel: rel + " "}, {Event: "Stop", CommandRel: rel}}); err != nil {
		t.Fatal(err)
	}
	l := &Ledger{Name: "a", Hooks: []LedgerHook{{"Stop", rel + " "}}}
	rest, kept := KeepOthersFiles(t.TempDir(), l, map[string]InstallPaths{"a-b": {name: "a-b", paths: []string{rel}}})
	if len(kept) != 1 || l.keepFiles != nil {
		t.Errorf("kept = %+v, original keepFiles = %v", kept, l.keepFiles)
	}
	if _, err := Reverse(root, rest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the other extension's file: %v", err)
	}
	settings, err := loadSettings(settingsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	stop, _ := settings["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 1 || !entryHasCommand(stop[0], rel) {
		t.Errorf("Stop registrations = %v, want only %s", stop, rel)
	}
}

// #415 T1: a legacy path never takes over another extension's current path,
// whichever is listed first and whether or not its blob is known, nor an
// earlier entry's legacy path.
func TestGitHookTrustKeysAcrossExtensions(t *testing.T) {
	const dir = ".cg/git-hooks/pre-commit.d/"
	src := func(name, script, oid string) gitHookSource {
		return gitHookSource{name, []GitHookContribution{{Hook: "pre-commit", Script: script}}, []string{oid}}
	}
	// a-b's older path for " y.sh" is a's install path for "b- y.sh".
	current, legacy := src("a", "d/b- y.sh", "a1"), src("a-b", " y.sh", "ab1")
	for _, srcs := range [][]gitHookSource{{current, legacy}, {legacy, current}} {
		want := map[string]string{dir + "a-b- y.sh": "a1", dir + "a-b-y.sh": "ab1"}
		if got := gitHookTrustKeys(srcs, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("keys = %v, want %v", got, want)
		}
	}
	unknown := src("a", "d/b- y.sh", "")
	for _, srcs := range [][]gitHookSource{{unknown, legacy}, {legacy, unknown}} {
		if got, want := gitHookTrustKeys(srcs, nil), map[string]string{dir + "a-b-y.sh": "ab1"}; !reflect.DeepEqual(got, want) {
			t.Errorf("unknown blob: keys = %v, want %v", got, want)
		}
	}
	// Two legacy paths: the earlier entry's counts.
	first, second := src("a", "b-z.sh ", "a1"), src("a-b", "z.sh ", "ab1")
	if got := gitHookTrustKeys([]gitHookSource{first, second}, nil)[dir+"a-b-z.sh "]; got != "a1" {
		t.Errorf("shared legacy path trusted for %q, want a1", got)
	}
	// The same when both ledgers record it, as an older cg wrote them, and when
	// one can't be read.
	shared := []string{dir + "a-b-z.sh "}
	for _, other := range []InstallPaths{{name: "a-b", paths: shared}, {name: "a-b", Unreadable: true}} {
		recorded := map[string]InstallPaths{"a": {name: "a", paths: shared}, "a-b": other}
		if got := gitHookTrustKeys([]gitHookSource{first, second}, recorded)[dir+"a-b-z.sh "]; got != "a1" {
			t.Errorf("shared legacy path, recorded by both (%+v), trusted for %q, want a1", other, got)
		}
	}
	// A recorded path counts even when the extension's source here doesn't have
	// it: the ledger may be of another version, or of another entry of its name.
	own := src("a", "own.sh", "a2")
	recorded := map[string]InstallPaths{"a": {name: "a", paths: []string{dir + "a-b- y.sh"}}}
	if got, want := gitHookTrustKeys([]gitHookSource{own, legacy}, recorded), map[string]string{dir + "a-own.sh": "a2", dir + "a-b-y.sh": "ab1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("recorded path: keys = %v, want %v", got, want)
	}
	// T2: two current paths, the later entry's counts.
	if got := gitHookTrustKeys([]gitHookSource{first, second}, nil)[dir+"a-b-z.sh"]; got != "ab1" {
		t.Errorf("shared current path trusted for %q, want ab1", got)
	}
}
