package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// hiddenRepo is a repository whose files, all with the content "1", are committed.
func hiddenRepo(t *testing.T, names ...string) (ctx context.Context, dir string) {
	t.Helper()
	if !Available() {
		t.Skip("git not available on PATH")
	}
	ctx, dir = context.Background(), t.TempDir()
	hiddenGit(t, ctx, dir, "init", "--quiet")
	for _, n := range names {
		writeFile(t, dir, n, "1\n")
	}
	hiddenGit(t, ctx, dir, "add", ".")
	hiddenGit(t, ctx, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--no-gpg-sign", "-m", "init")
	return ctx, dir
}

func hiddenGit(t *testing.T, ctx context.Context, dir string, args ...string) string {
	t.Helper()
	out, err := RunClean(ctx, dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantHidden(t *testing.T, ctx context.Context, dir string, want ...string) {
	t.Helper()
	got, err := HiddenEdits(ctx, dir)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("hidden edits %q, %v; want %q", got, err, want)
	}
}

// gitFiles is the content of every file in the repository's .git folder.
func gitFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(filepath.Join(dir, ".git"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files[p], err = os.ReadFile(p) //nolint:gosec // the test's own repository
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// A1, A2, A5: edits in marked files are found by name, files without one aren't, and
// neither the repository, its marks, the files nor the temporary folder change.
func TestHiddenEdits(t *testing.T) {
	names := []string{"skip", "assume", "both", "clean", "touched", "plain", "sub/dir/two words", "sub/žltý"}
	if runtime.GOOS != "windows" {
		names = append(names, `sub/"quoted"`)
	}
	ctx, dir := hiddenRepo(t, names...)
	wantHidden(t, ctx, dir)
	hiddenGit(t, ctx, dir, append([]string{"update-index", "--skip-worktree", "skip", "both", "clean"}, names[6:]...)...)
	hiddenGit(t, ctx, dir, "update-index", "--assume-unchanged", "assume", "both", "touched")
	want := append([]string{"assume", "both", "skip"}, names[6:]...)
	for _, n := range append([]string{"plain"}, want...) {
		writeFile(t, dir, n, "2\n")
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "touched"), later, later); err != nil {
		t.Fatal(err)
	}
	if got := hiddenGit(t, ctx, dir, "status", "--porcelain"); got != "M plain" {
		t.Fatalf("git status reports %q", got)
	}

	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	before := gitFiles(t, dir)
	slices.Sort(want)
	wantHidden(t, ctx, dir, want...)
	if after := gitFiles(t, dir); len(after) != len(before) {
		t.Errorf("the .git folder had %d files, now %d", len(before), len(after))
	} else {
		for p, content := range before {
			if !bytes.Equal(after[p], content) {
				t.Errorf("%s changed", p)
			}
		}
	}
	if got, err := os.ReadFile(filepath.Join(dir, "skip")); err != nil || string(got) != "2\n" { //nolint:gosec // the test's own file
		t.Errorf("the edit is now %q, %v", got, err)
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) > 0 {
		t.Errorf("left in the temporary folder: %v, %v", left, err)
	}
}

// A3: a marked file that isn't on disk has nothing to lose, whatever took its place
// above it.
func TestHiddenEditsNotOnDisk(t *testing.T) {
	ctx, dir := hiddenRepo(t, "gone", "folder/file", "kept")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "gone")
	hiddenGit(t, ctx, dir, "update-index", "--assume-unchanged", "folder/file")
	if err := os.Remove(filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, "folder")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "folder", "a file now")
	wantHidden(t, ctx, dir)
}

// A3: a sparse checkout marks what it leaves out. When such a file is on disk after
// all, its edit is reported by git or, where git is told to expect it there, found.
func TestHiddenEditsSparse(t *testing.T) {
	ctx, dir := hiddenRepo(t, "in/a", "out/b", "out/c")
	hiddenGit(t, ctx, dir, "sparse-checkout", "set", "--cone", "in")
	if _, err := os.Stat(filepath.Join(dir, "out", "b")); !os.IsNotExist(err) {
		t.Fatalf("out/b is still there: %v", err)
	}
	wantHidden(t, ctx, dir)
	writeFile(t, dir, "out/b", "2\n")
	writeFile(t, dir, "out/c", "1\n")
	hiddenGit(t, ctx, dir, "config", "sparse.expectFilesOutsideOfPatterns", "true")
	if got := hiddenGit(t, ctx, dir, "status", "--porcelain"); got != "" {
		t.Skipf("this git reports it: %q", got)
	}
	wantHidden(t, ctx, dir, "out/b")
}

// A2: attributes count as git has them, also when their file isn't on disk, and with
// the pattern matching of the repository.
func TestHiddenEditsAttributes(t *testing.T) {
	ctx, dir := hiddenRepo(t, "s/a.txt", "s/b.txt")
	writeFile(t, dir, ".gitattributes", "*.TXT text eol=crlf\n")
	hiddenGit(t, ctx, dir, "config", "core.ignoreCase", "true")
	hiddenGit(t, ctx, dir, "add", ".gitattributes")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", ".gitattributes")
	hiddenGit(t, ctx, dir, "update-index", "--assume-unchanged", "s/a.txt", "s/b.txt")
	writeFile(t, dir, "s/a.txt", "1\r\n")
	writeFile(t, dir, "s/b.txt", "2\r\n")
	wantHidden(t, ctx, dir, "s/b.txt")
	if err := os.Remove(filepath.Join(dir, ".gitattributes")); err != nil {
		t.Fatal(err)
	}
	wantHidden(t, ctx, dir, "s/b.txt")
	writeFile(t, dir, ".gitattributes", "*.TXT text eol=crlf\n# mine\n")
	wantHidden(t, ctx, dir, ".gitattributes", "s/b.txt")
}

// A3: a marked file with a name this disk can't have isn't there.
func TestHiddenEditsImpossibleName(t *testing.T) {
	ctx, dir := hiddenRepo(t, "a")
	id := hiddenGit(t, ctx, dir, "rev-parse", "HEAD:a")
	for _, name := range []string{strings.Repeat("n", 300), "what?.md"} {
		hiddenGit(t, ctx, dir, "-c", "core.protectNTFS=false", "update-index", "--add", "--cacheinfo", "100644,"+id+","+name)
		hiddenGit(t, ctx, dir, "-c", "core.protectNTFS=false", "update-index", "--skip-worktree", name)
	}
	wantHidden(t, ctx, dir)
}

// A4: another kind of file, or another mode, is an edit.
func TestHiddenEditsKindAndMode(t *testing.T) {
	ctx, dir := hiddenRepo(t, "folder", "link", "mode")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "folder", "link", "mode")
	if err := os.Remove(filepath.Join(dir, "folder")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "folder/inside", "2\n")
	wantHidden(t, ctx, dir, "folder")
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege, and there is no executable bit, on Windows")
	}
	if err := os.Remove(filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "mode"), 0o700); err != nil { //nolint:gosec // the change under test
		t.Fatal(err)
	}
	wantHidden(t, ctx, dir, "folder", "link", "mode")
}

// Line endings that git converts are no edit.
func TestHiddenEditsLineEndings(t *testing.T) {
	ctx, dir := hiddenRepo(t, "crlf", "edited")
	hiddenGit(t, ctx, dir, "config", "core.autocrlf", "true")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "crlf", "edited")
	writeFile(t, dir, "crlf", "1\r\n")
	writeFile(t, dir, "edited", "2\r\n")
	wantHidden(t, ctx, dir, "edited")
}

// A2: a file git committed in another form than its attributes now ask for has no edit
// as long as it is what git has. One with an edit is found.
func TestHiddenEditsOldForm(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			if !Available() {
				t.Skip("git not available on PATH")
			}
			ctx, dir := context.Background(), t.TempDir()
			hiddenGit(t, ctx, dir, "init", "--quiet", "--object-format="+format)
			hiddenGit(t, ctx, dir, "config", "core.autocrlf", "false")
			names := []string{"crlf.txt", "edited.txt", "filtered.up", "filtered-edited.up"}
			for _, n := range names {
				writeFile(t, dir, n, "a\r\nb\r\n")
			}
			hiddenGit(t, ctx, dir, "add", ".")
			// Afterwards, git would store other content for each of them.
			writeFile(t, dir, ".gitattributes", "*.txt text\n*.up filter=up\n")
			hiddenGit(t, ctx, dir, "config", "filter.up.clean", "git hash-object --stdin")
			hiddenGit(t, ctx, dir, "add", ".gitattributes")
			hiddenGit(t, ctx, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--no-gpg-sign", "-m", "init")
			hiddenGit(t, ctx, dir, append([]string{"update-index", "--assume-unchanged"}, names...)...)
			wantHidden(t, ctx, dir)
			writeFile(t, dir, "edited.txt", "a\r\nc\r\n")
			writeFile(t, dir, "filtered-edited.up", "a\r\nc\r\n")
			wantHidden(t, ctx, dir, "edited.txt", "filtered-edited.up")
		})
	}
}

// Attributes with a merge conflict don't stop the comparison.
func TestHiddenEditsConflictedAttributes(t *testing.T) {
	ctx, dir := hiddenRepo(t, "a", ".gitattributes")
	hiddenGit(t, ctx, dir, "checkout", "--quiet", "-b", "other")
	writeFile(t, dir, ".gitattributes", "# other\n")
	commit := []string{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--no-gpg-sign", "-am", "x"}
	hiddenGit(t, ctx, dir, commit...)
	hiddenGit(t, ctx, dir, "checkout", "--quiet", "-")
	writeFile(t, dir, ".gitattributes", "# this\n")
	hiddenGit(t, ctx, dir, commit...)
	_, _ = Run(ctx, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "merge", "other") // conflicts
	if out, err := Run(ctx, dir, "ls-files", "--unmerged"); err != nil || out == "" {
		t.Fatalf("no conflict: %q, %v", out, err)
	}
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "a")
	wantHidden(t, ctx, dir)
	writeFile(t, dir, "a", "2\n")
	wantHidden(t, ctx, dir, "a")
}

// C1: in a partial clone, content git doesn't have yet isn't fetched to compare it.
// git would want it to compare line endings, and to read attributes that aren't on disk.
func TestHiddenEditsPartialClone(t *testing.T) {
	ctx, origin := hiddenRepo(t, "a", "b", "c", "sub/.gitattributes", "sub/d")
	if v := hiddenGit(t, ctx, origin, "version"); !gitAtLeast(v, 2, 45) {
		t.Skipf("%s can't be told not to fetch", v)
	}
	hiddenGit(t, ctx, origin, "config", "uploadpack.allowFilter", "true")
	dir := filepath.Join(t.TempDir(), "clone")
	hiddenGit(t, ctx, origin, "clone", "--quiet", "--no-checkout", "--filter=blob:none", "file://"+filepath.ToSlash(origin), dir)
	hiddenGit(t, ctx, dir, "config", "core.autocrlf", "true")
	hiddenGit(t, ctx, dir, "read-tree", "HEAD")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "a", "b", "c", "sub/d")
	writeFile(t, dir, "a", "1\n")
	writeFile(t, dir, "b", "2\n")
	writeFile(t, dir, "c", "2\r\n")
	writeFile(t, dir, "sub/d", "1\n")
	before := len(gitFiles(t, dir))
	wantHidden(t, ctx, dir, "b", "c")
	if after := len(gitFiles(t, dir)); after != before {
		t.Errorf("the .git folder had %d files, now %d", before, after)
	}
}

// Without a .gitattributes that git has nowhere, an edit in the line endings could look
// like none. It is found, and files elsewhere are compared as always.
func TestHiddenEditsMissingAttributes(t *testing.T) {
	ctx, origin := hiddenRepo(t, "a", "sub/b", "sub/c", "sub/deep/d")
	if v := hiddenGit(t, ctx, origin, "version"); !gitAtLeast(v, 2, 45) {
		t.Skipf("%s can't be told not to fetch", v)
	}
	writeFile(t, origin, "sub/.gitattributes", "* -text\n")
	hiddenGit(t, ctx, origin, "add", ".")
	hiddenGit(t, ctx, origin, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--no-gpg-sign", "-m", "attributes")
	hiddenGit(t, ctx, origin, "config", "uploadpack.allowFilter", "true")
	dir := filepath.Join(t.TempDir(), "clone")
	hiddenGit(t, ctx, origin, "clone", "--quiet", "--no-checkout", "--filter=blob:none", "file://"+filepath.ToSlash(origin), dir)
	hiddenGit(t, ctx, dir, "config", "core.autocrlf", "input")
	hiddenGit(t, ctx, dir, "read-tree", "HEAD")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "a", "sub/b", "sub/c", "sub/deep/d")
	writeFile(t, dir, "a", "1\r\n") // no edit: autocrlf applies here
	writeFile(t, dir, "sub/b", "1\r\n")
	writeFile(t, dir, "sub/c", "1\n")
	writeFile(t, dir, "sub/deep/d", "1\r\n")
	wantHidden(t, ctx, dir, "sub/b", "sub/deep/d")
}

// gitAtLeast reports whether version, as git version prints it, is major.minor or later.
func gitAtLeast(version string, major, minor int) bool {
	var a, b int
	if _, err := fmt.Sscanf(version, "git version %d.%d", &a, &b); err != nil {
		return false
	}
	return a > major || a == major && b >= minor
}

// The user's settings for an index neither hide an edit nor start a program.
func TestHiddenEditsSettings(t *testing.T) {
	ctx, dir := hiddenRepo(t, "a", "b")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "a", "b")
	writeFile(t, dir, "a", "2\n")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "b"), later, later); err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(t.TempDir(), "ran")
	if runtime.GOOS != "windows" { // needs a shell script
		script := []byte("#!/bin/sh\n: >'" + ran + "'\nexit 1\n")
		hooks := t.TempDir()
		for _, p := range []string{filepath.Join(hooks, "post-index-change"), filepath.Join(hooks, "monitor")} {
			if err := os.WriteFile(p, script, 0o700); err != nil { //nolint:gosec // a script
				t.Fatal(err)
			}
		}
		hiddenGit(t, ctx, dir, "config", "core.hooksPath", hooks)
		hiddenGit(t, ctx, dir, "config", "core.fsmonitor", filepath.Join(hooks, "monitor"))
		hiddenGit(t, ctx, dir, "config", "diff.external", filepath.Join(hooks, "monitor"))
	}
	for _, kv := range [][2]string{{"core.ignoreStat", "true"}, {"core.splitIndex", "true"}, {"diff.autoRefreshIndex", "false"}, {"diff.relative", "true"}, {"diff.orderFile", "not-there"}} {
		hiddenGit(t, ctx, dir, "config", kv[0], kv[1])
	}
	_ = os.Remove(ran)
	t.Chdir(t.TempDir())
	if err := os.Mkdir("tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", "tmp") // git runs in another folder
	before := len(gitFiles(t, dir))
	wantHidden(t, ctx, dir, "a")
	if after := len(gitFiles(t, dir)); after != before {
		t.Errorf("the .git folder had %d files, now %d", before, after)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("it started a hook or a program from the settings")
	}
}

// Variables that name another repository or index don't lead it away.
func TestHiddenEditsOtherRepository(t *testing.T) {
	_, other := hiddenRepo(t, "x")
	ctx, dir := hiddenRepo(t, "a")
	hiddenGit(t, ctx, dir, "update-index", "--assume-unchanged", "a")
	writeFile(t, dir, "a", "2\n")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	wantHidden(t, ctx, dir, "a")
}

func TestHiddenEditsFails(t *testing.T) {
	if !Available() {
		t.Skip("git not available on PATH")
	}
	if got, err := HiddenEdits(context.Background(), t.TempDir()); err == nil {
		t.Errorf("no repository: %q, want an error", got)
	}
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("permissions don't stop reading here")
	}
	ctx, dir := hiddenRepo(t, "shut/a")
	hiddenGit(t, ctx, dir, "update-index", "--skip-worktree", "shut/a")
	shut := filepath.Join(dir, "shut")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) }) //nolint:gosec // a folder needs x to be deleted
	if got, err := HiddenEdits(ctx, dir); err == nil {
		t.Errorf("a folder it can't look into: %q, want an error", got)
	}
}
