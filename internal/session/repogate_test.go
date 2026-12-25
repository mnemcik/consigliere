package session

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// G4, Q6: which directory each watched git invocation of a Bash command runs
// in, and which invocations aren't watched.
func TestGitWriteDirs(t *testing.T) {
	cwd := filepath.FromSlash("/w/cwd")
	if runtime.GOOS == "windows" {
		cwd = `C:\w\cwd`
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	j := func(p ...string) string { return filepath.Join(append([]string{cwd}, p...)...) }
	cases := []struct {
		cmd  string
		want []string
	}{
		{"git add x", []string{cwd}},
		{"git -C rel/path add x", []string{j("rel", "path")}},
		{"cd x && git commit -m y", []string{j("x")}},
		{"cd rel && git -C sub add .", []string{j("rel", "sub")}},
		{"cd ~/x && git add .", []string{filepath.Join(home, "x")}},
		{"cd a; cd b && git reset --hard", []string{j("a", "b")}},
		{`cd "with space" && git add .`, []string{cwd, j("with space"), j("with"), j("with space", "with")}}, // loose: over-reports
		{"(cd x && git add .)", []string{j("x")}},
		{"FOO=1 git commit -m x", []string{cwd}},
		{"git -c core.x=y --no-pager commit -m x", []string{cwd}},
		{"git -C a -C b add .", []string{j("a", "b")}},
		{"git add a && git commit -m b && git push", []string{cwd, cwd}},
		{"git status", nil},
		{"git log --oneline", nil},
		{"git push origin main", nil},
		{"git branch -D x", nil},
		{"git stash list", nil},
		{"git stash show -p", nil},
		{"git stash", []string{cwd}},
		{"git stash pop", []string{cwd}},
		{"git apply --check p.diff", nil},
		{"git apply --stat p.diff", nil},
		{"git apply p.diff", []string{cwd}},
		{"git apply --stat --apply p.diff", []string{cwd}},
		{"git apply --numstat p.diff", nil},
		{"git apply --summary p.diff", nil},
		{"git apply --check --index p.diff", nil},
		{"git apply --index p.diff", []string{cwd}},
		{"git apply --numstat --apply p.diff", []string{cwd}},
		{"git apply -- --stat", []string{cwd}},
		{"git apply --check --no-check --index p.diff", []string{cwd}},
		{"git apply --stat --no-stat p.diff", []string{cwd}},
		{"git apply --check --app p.diff", []string{cwd}},
		{"git apply --no-stat --check p.diff", []string{cwd}},
		{"git apply --check --no-chec p.diff", []string{cwd}},
		{"git apply --stat --build-fake-ancestor=/tmp/fa p.diff", []string{cwd}},
		{"git apply --check -p1 --index -v p.diff", nil},
		{`git -C "" add .`, []string{cwd}},
		{"git --git-dir=/x/.git add .", nil},
		{"git --work-tree /x add .", nil},
		{"cd $DIR && git add .", nil},
		{"echo git add", nil},
		{"git", nil},
		// Without quotes: a subshell's cd ends with it; a bare cd goes home;
		// cd - is not followed; a continuation joins the lines.
		{"(cd sub && git add .); git commit -m x", []string{j("sub"), cwd}},
		{"( (cd a) && git add . ) && git commit -m x", []string{cwd, cwd}},
		{"(cd $X && git add .); git commit -m x", []string{cwd}},
		{"(cd ext && git add .) 2>&1; git commit -m x", []string{j("ext"), cwd}},
		{"(cd sub && git commit)", []string{j("sub")}},
		{"git \\\n  -C ext \\\n  add .", []string{j("ext")}},
		{"cd && git add .", []string{home}},
		{"cd - && git add .", nil},
		// Quotes, $(…), heredocs and comments: read loosely, failing closed,
		// each write in every directory a cd could reach (deduplicated).
		{`echo "x; git add ." && git status`, []string{cwd}},
		{`bash -c 'cd sub && git add .'`, []string{cwd, j("sub")}},
		{`bash -c "git -C sub commit -m x"`, []string{j("sub")}},
		{"(cd ext && v=$(date) && git add .)", []string{cwd, j("ext")}},
		{`(cd ext && echo "step 1)" && git add .)`, []string{cwd, j("ext")}},
		{"(cd ext && x=$(git rev-parse HEAD; echo) && git add .)", []string{cwd, j("ext")}},
		{`git commit -m "wip; cd docs" && git add .`, []string{cwd, j("docs")}},
		{"git commit -F - <<'EOF'\nfix\ncd is now followed\nEOF\ngit add .", []string{cwd, j("is")}},
		{`echo "a; cd -"; git add .`, []string{cwd}},
		{`cd -P ext && git commit -m "x"`, []string{cwd, j("ext")}},
		{`git -C "my repo" add .`, []string{j("my repo")}},
		{`bash -c "cd 'my repo' && git commit -m x"`, []string{cwd, j("my"), j("my repo"), j("my", "my repo")}},
		{`cd "$REPO" && git commit -m x`, []string{cwd}},
		{`echo $(git -C "my repo" commit -m x)`, []string{j("my repo")}},
		{`git -c "user.name=A B" commit -m x`, []string{cwd}},
		{`cd my\ dir && git add .`, []string{j("my dir")}},
		{`cd -- ext && git commit -m "x"`, []string{cwd, j("ext")}},
		{`cd && git commit -m "x"`, []string{cwd, home}},
		{"cd # home\ngit commit -m \"x\"", []string{cwd, home}},
		{`echo "$(cd ext && git commit)"`, []string{cwd, j("ext")}},
		{`echo $(git -C ext commit -m "x")`, []string{j("ext")}},
		{`git commit -m "a && b" && git add .`, []string{cwd}},
		{"# don't\ngit commit -m x", []string{cwd}},
		{"git commit -m \"it's\" && git add .", []string{cwd}},
	}
	// An absolute cd target survives the cap on loose candidates too.
	if got := GitWriteDirs(`cd a; cd b; cd c; cd d; cd e; echo "cd /abs"; git commit -m "x"`, cwd); runtime.GOOS != "windows" && !slices.Contains(got, "/abs") {
		t.Errorf("absolute target dropped: %q", got)
	}
	// An escaped } is the name's, not a group's.
	for _, c := range []string{`cd x\} && git commit -m m`, `git -C x\} commit -m m`, `{ cd x\}; git commit -m m; }`} {
		if got := GitWriteDirs(c, cwd); !slices.Contains(got, j("x}")) {
			t.Errorf("GitWriteDirs(%q) = %q, want it to hold %q", c, got, j("x}"))
		}
	}
	// The in-order directory survives the cap on loose candidates.
	if got := GitWriteDirs(`cd a; cd b; cd c; cd d; cd e; cd f; git commit -m "x"`, cwd); !slices.Contains(got, j("a", "b", "c", "d", "e", "f")) {
		t.Errorf("in-order directory dropped: %q", got)
	}
	for _, tc := range cases {
		got := GitWriteDirs(tc.cmd, cwd)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("GitWriteDirs(%q) = %q, want %q", tc.cmd, got, tc.want)
		}
	}
	for _, sub := range []string{"add", "rm", "mv", "restore", "reset", "commit", "switch", "checkout", "rebase", "merge", "cherry-pick", "revert", "pull", "am", "clean"} {
		if got := GitWriteDirs("git "+sub, cwd); len(got) != 1 || got[0] != cwd {
			t.Errorf("git %s: got %q, want %q", sub, got, cwd)
		}
	}
}

// G4: Windows drive paths are absolute in -C and cd.
func TestGitWriteDirsDrivePaths(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("drive paths are a Windows form")
	}
	for cmd, want := range map[string]string{
		`git -C C:\repo add .`:      `C:\repo`,
		`cd C:/repo && git add .`:   `C:\repo`,
		`cd D:\x && git -C y add .`: `D:\x\y`,
	} {
		if got := GitWriteDirs(cmd, `C:\cwd`); len(got) != 1 || got[0] != want {
			t.Errorf("GitWriteDirs(%q) = %q, want %q", cmd, got, want)
		}
	}
}

// repoGateFixture is a workspace repo (with a linked worktree) and the repos
// a session may write in.
type repoGateFixture struct {
	ws, wsLinked, ext, extLinked, ext2, other, bare, plain string
}

func newRepoGateFixture(t *testing.T) repoGateFixture {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := repoGateFixture{
		ws: filepath.Join(base, "ws"), wsLinked: filepath.Join(base, "ws--a"),
		ext: filepath.Join(base, "ext"), extLinked: filepath.Join(base, "ext--b"),
		ext2: filepath.Join(base, "ext2"), other: filepath.Join(base, "otherws"),
		bare: filepath.Join(base, "bare.git"), plain: filepath.Join(base, "plain"),
	}
	for _, r := range []string{f.ws, f.ext, f.ext2, f.other} {
		gitRun(t, ctx, "", "init", "--quiet", "--initial-branch=main", r)
		gitRun(t, ctx, r, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "--quiet", "--allow-empty", "-m", "init")
	}
	for _, w := range []string{f.ws, f.other} {
		if err := os.WriteFile(filepath.Join(w, ".cg.json"), []byte(`{"type":"consigliere"}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(t, ctx, f.ws, "worktree", "add", "--quiet", "-b", "session/a", f.wsLinked)
	gitRun(t, ctx, f.ext, "worktree", "add", "--quiet", "-b", "session/b", f.extLinked)
	gitRun(t, ctx, "", "init", "--quiet", "--bare", f.bare)
	if err := os.MkdirAll(f.plain, 0o755); err != nil {
		t.Fatal(err)
	}
	return f
}

func write(id, cwd, path string) *RepoGateInput {
	return &RepoGateInput{SessionID: id, CWD: cwd, ToolName: "Write", FilePath: path}
}

// G2, G3, G4, G8: deny once per external repo per session, in its primary
// clone only.
func TestRepoGate(t *testing.T) {
	f := newRepoGateFixture(t)
	ctx := context.Background()
	gate := func(in *RepoGateInput) bool {
		_, deny := RepoGate(ctx, f.ws, in)
		return deny
	}

	// G3: the workspace repo (main worktree and linked), a linked worktree of
	// an external repo, no repository, a bare repository: no output.
	for _, p := range []string{
		filepath.Join(f.ws, "a.md"), filepath.Join(f.wsLinked, "a.md"), filepath.Join(f.extLinked, "a.go"),
		filepath.Join(f.plain, "x"), filepath.Join(f.bare, "config"),
	} {
		if gate(write("s1", f.ws, p)) {
			t.Errorf("denied a write to %s", p)
		}
	}

	// G2: the first write to ext's primary clone is denied, with a reason
	// naming the repo and the worktree command; the retry passes.
	out, deny := RepoGate(ctx, f.ws, write("s1", f.ws, filepath.Join(f.ext, "new", "dir", "file.go")))
	if !deny {
		t.Fatal("first write to the primary clone not denied (missing directories)")
	}
	for _, want := range []string{`"permissionDecision":"deny"`, f.ext, "cg worktree create --repo " + ShellWord(f.ext), "retry"} {
		if !strings.Contains(out, strings.ReplaceAll(want, `\`, `\\`)) {
			t.Errorf("deny %s lacks %q", out, want)
		}
	}
	if gate(write("s1", f.ws, filepath.Join(f.ext, "file.go"))) {
		t.Error("retry denied")
	}
	if gate(&RepoGateInput{SessionID: "s1", CWD: f.ext, ToolName: "Bash", Command: "git add -A && git commit -m x"}) {
		t.Error("Bash in a told repo denied")
	}
	// Another repo is denied on its own; another session is told separately.
	if !gate(&RepoGateInput{SessionID: "s1", CWD: f.ws, ToolName: "Bash", Command: "cd " + ShellWord(f.ext2) + " && git add ."}) {
		t.Error("second repo not denied")
	}
	if !gate(&RepoGateInput{SessionID: "s2", CWD: f.ws, ToolName: "Edit", FilePath: filepath.Join(f.ext, "file.go")}) {
		t.Error("another session not denied")
	}
	// G8: another workspace counts as external.
	if !gate(&RepoGateInput{SessionID: "s1", CWD: f.ws, ToolName: "NotebookEdit", NotebookPath: filepath.Join(f.other, "n.ipynb")}) {
		t.Error("another workspace's primary clone not denied")
	}
	// Not watched: read-only git, push, other tools.
	for _, in := range []*RepoGateInput{
		{SessionID: "s3", CWD: f.ext, ToolName: "Bash", Command: "git status && git stash list"},
		{SessionID: "s3", CWD: f.ext, ToolName: "Bash", Command: "git push origin main"},
		{SessionID: "s3", CWD: f.ext, ToolName: "Read", FilePath: filepath.Join(f.ext, "x")},
	} {
		if gate(in) {
			t.Errorf("denied %+v", in)
		}
	}

	// G5: one line per told repo, / separators, under the badge root.
	data, err := os.ReadFile(RepoGateFile(f.ws, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.ToSlash(f.ext) + "\n" + filepath.ToSlash(f.ext2) + "\n" + filepath.ToSlash(f.other) + "\n"; string(data) != want {
		t.Errorf("state %q, want %q", data, want)
	}
}

// A write through a symlink in the workspace lands in what it points to: a
// link into an external primary clone counts as that clone.
func TestRepoGateSymlinkedFile(t *testing.T) {
	f := newRepoGateFixture(t)
	target := filepath.Join(f.ext, "linked.go")
	if err := os.WriteFile(target, []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.ws, "link.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, deny := RepoGate(context.Background(), f.ws, write("s1", f.ws, link)); !deny {
		t.Error("write through a link into the primary clone not denied")
	}
	// A dangling link: the write creates its target.
	dangling := filepath.Join(f.ws, "dangling.go")
	if err := os.Symlink(filepath.Join(f.ext2, "new", "file.go"), dangling); err != nil {
		t.Fatal(err)
	}
	if _, deny := RepoGate(context.Background(), f.ws, write("s1", f.ws, dangling)); !deny {
		t.Error("write through a dangling link into a primary clone not denied")
	}
	// A chain of links ending at a missing file in a primary clone.
	hop := filepath.Join(f.plain, "hop.go")
	if err := os.Symlink(filepath.Join(f.bare, "..", "ext2", "chain", "file.go"), hop); err != nil {
		t.Fatal(err)
	}
	chain := filepath.Join(f.ws, "chain.go")
	if err := os.Symlink(hop, chain); err != nil {
		t.Fatal(err)
	}
	if _, deny := RepoGate(context.Background(), f.ws, write("s2", f.ws, chain)); !deny {
		t.Error("write through a dangling chain into a primary clone not denied")
	}
	// A link inside a primary clone that points out of it: a tool may
	// replace the link, so the clone counts too.
	out := filepath.Join(f.plain, "shared.json")
	if err := os.WriteFile(out, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	inClone := filepath.Join(f.other, "shared.json")
	if err := os.Symlink(out, inClone); err != nil {
		t.Fatal(err)
	}
	if _, deny := RepoGate(context.Background(), f.ws, write("s1", f.ws, inClone)); !deny {
		t.Error("write to a link in a primary clone pointing out of it not denied")
	}
}

// A submodule is not a primary clone of its own.
func TestRepoGateSubmodule(t *testing.T) {
	f := newRepoGateFixture(t)
	ctx := context.Background()
	gitRun(t, ctx, f.ws, "-c", "protocol.file.allow=always", "submodule", "add", "--quiet", f.ext2, "sm")
	if _, deny := RepoGate(ctx, f.ws, write("s1", f.ws, filepath.Join(f.ws, "sm", "a.go"))); deny {
		t.Error("write in a submodule of the workspace denied")
	}
}

// An external repo whose git dir sits in the workspace's root (`<ws>/x.git`)
// is still external.
func TestRepoGateGitDirInWorkspace(t *testing.T) {
	f := newRepoGateFixture(t)
	ctx := context.Background()
	repo := filepath.Join(f.plain, "planted")
	gitRun(t, ctx, "", "init", "--quiet", "--separate-git-dir="+filepath.Join(f.ws, "x.git"), repo)
	if _, deny := RepoGate(ctx, f.ws, write("s1", f.ws, filepath.Join(repo, "a.go"))); !deny {
		t.Error("write to an external repo whose git dir is in the workspace not denied")
	}
}

// A primary clone whose git dir lives elsewhere (`git init
// --separate-git-dir`) is still the primary clone.
func TestRepoGateSeparateGitDir(t *testing.T) {
	f := newRepoGateFixture(t)
	ctx := context.Background()
	repo := filepath.Join(f.plain, "sep")
	if err := os.MkdirAll(filepath.Join(f.plain, "meta"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, ctx, "", "init", "--quiet", "--separate-git-dir="+filepath.Join(f.plain, "meta", "sep.git"), repo)
	if _, deny := RepoGate(ctx, f.ws, write("s1", f.ws, filepath.Join(repo, "a.go"))); !deny {
		t.Error("write to a primary clone with a separate git dir not denied")
	}
}

// G5: parallel calls for one repo deny once.
func TestRepoGateConcurrent(t *testing.T) {
	f := newRepoGateFixture(t)
	var mu sync.Mutex
	denies := 0
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, d := RepoGate(context.Background(), f.ws, write("s1", f.ws, filepath.Join(f.ext, "x"))); d {
				mu.Lock()
				denies++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if denies != 1 {
		t.Errorf("%d denies, want 1", denies)
	}
}

// G7: fail open.
func TestRepoGateFailsOpen(t *testing.T) {
	f := newRepoGateFixture(t)
	ctx := context.Background()
	target := filepath.Join(f.ext, "x")
	for name, in := range map[string]*RepoGateInput{
		"no session ID":      write("", f.ws, target),
		"invalid session ID": write("../x", f.ws, target),
		"no path":            write("s1", f.ws, ""),
		"relative, no cwd":   write("s1", "", "x"),
		"bash, no cwd":       {SessionID: "s1", ToolName: "Bash", Command: "git add ."},
	} {
		if _, d := RepoGate(ctx, f.ws, in); d {
			t.Errorf("%s: denied", name)
		}
	}
	if _, d := RepoGate(ctx, "", write("s1", f.ws, target)); d {
		t.Error("no badge root: denied")
	}
	// A state directory that can't be created: a file where it should be.
	if err := os.MkdirAll(filepath.Dir(ContextDir(f.ws)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ContextDir(f.ws), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, d := RepoGate(ctx, f.ws, write("s1", f.ws, target)); d {
		t.Error("unwritable state: denied")
	}
}

// G6: a .repogate file goes when it is old and its badge is gone.
func TestPruneRepoGate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * 24 * time.Hour)
	mk := func(p string, old bool) {
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if old {
			if err := os.Chtimes(p, past, past); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk(RepoGateFile(root, "gone"), true)
	mk(RepoGateFile(root, "kept"), true)
	mk(ContextFile(root, "kept"), false)
	mk(RepoGateFile(root, "fresh"), false)
	pruneStaleContexts(root, 7)
	for id, want := range map[string]bool{"gone": false, "kept": true, "fresh": true} {
		if _, err := os.Stat(RepoGateFile(root, id)); (err == nil) != want {
			t.Errorf("%s: exists=%v, want %v", id, err == nil, want)
		}
	}
}

// S1, S2: the gate names an external repo whose main worktree is the cwd;
// the workspace's own main worktree gets today's text.
func TestGateExternalWorktreeWarning(t *testing.T) {
	f := newRepoGateFixture(t)
	ctx := context.Background()
	text, _ := Gate(ctx, f.ws, &GateInput{Prompt: "work", SessionID: "s", CWD: f.ext}, "", 0)
	if !strings.Contains(text, "MAIN worktree of "+f.ext) || !strings.Contains(text, "cg worktree create --repo "+ShellWord(f.ext)+" <slug>") {
		t.Errorf("no external variant:\n%s", text)
	}
	if !strings.Contains(text, ContextFile(f.ws, "s")) {
		t.Errorf("badge file not the workspace's:\n%s", text)
	}
	text, _ = Gate(ctx, f.ws, &GateInput{Prompt: "work", SessionID: "s", CWD: f.ws}, "", 0)
	if !strings.Contains(text, defaultWorktreeWarning) || strings.Contains(text, "outside this") {
		t.Errorf("workspace main worktree text changed:\n%s", text)
	}
	if text, _ = Gate(ctx, f.ws, &GateInput{Prompt: "work", SessionID: "s", CWD: f.extLinked}, "", 0); strings.Contains(text, "MAIN worktree") {
		t.Errorf("warning in a linked worktree:\n%s", text)
	}
	// A template without the token shows neither.
	if err := os.WriteFile(filepath.Join(f.ws, "gate.md"), []byte("Gate {{session_id}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if text, _ = Gate(ctx, f.ws, &GateInput{Prompt: "work", SessionID: "s", CWD: f.ext}, "gate.md", 0); strings.Contains(text, "MAIN worktree") {
		t.Errorf("warning without the token:\n%s", text)
	}
}

// G7: a repository whose path begins or ends with a space is told once, not
// on every call (the state keeps the path as it is).
func TestRepoGateWhitespacePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't allow a trailing space in a directory name")
	}
	f := newRepoGateFixture(t)
	ctx := context.Background()
	for _, name := range []string{"trail ", " lead", "in side"} {
		repo := filepath.Join(filepath.Dir(f.ext), name)
		gitRun(t, ctx, "", "init", "--quiet", repo)
		denies := 0
		for range 3 {
			if _, d := RepoGate(ctx, f.ws, write("s1", f.ws, filepath.Join(repo, "x"))); d {
				denies++
			}
		}
		if denies != 1 {
			t.Errorf("%q: %d denies, want 1", name, denies)
		}
	}
}

// The repository path in a suggested command is quoted when the shell would
// read it differently.
func TestShellWord(t *testing.T) {
	for in, want := range map[string]string{
		"/home/me/src/repo": "/home/me/src/repo",
		"C:/src/repo":       "C:/src/repo",
		`C:\src\repo`:       `'C:\src\repo'`,
		"/home/me/my repo":  "'/home/me/my repo'",
		"/x/it's":           `'/x/it'\''s'`,
		"/x/$(y)":           "'/x/$(y)'",
		"=ls":               "'=ls'",
		"a=b":               "a=b",
	} {
		if got := ShellWord(in); got != want {
			t.Errorf("ShellWord(%q) = %q, want %q", in, got, want)
		}
	}
	if d := repoGateDeny("/x/my repo"); !strings.Contains(d, "--repo '/x/my repo' ") {
		t.Errorf("deny reason doesn't quote the path: %s", d)
	}
}

// The external-repository warning and the repository gate's deny
// reason neutralise the repository path, and give no command for a path that
// neutralising changed; a printable path keeps its quoted command.
func TestRepoPathNeutralisedInGateText(t *testing.T) {
	for _, repo := range []string{"/x/evil\nrepo", "/x/a\x1b[2Jb", "/x/a\u202eb"} {
		shown := Neutralise(repo)
		for name, text := range map[string]string{
			"warning": externalWorktreeWarning(repo),
			"deny":    denyReason(t, repoGateDeny(repo)),
		} {
			if strings.Contains(text, repo) {
				t.Errorf("%s for %q carries the raw path:\n%s", name, repo, text)
			}
			if !strings.Contains(text, shown) {
				t.Errorf("%s for %q doesn't name the neutralised path %q:\n%s", name, repo, shown, text)
			}
			if strings.Contains(text, "<slug>") || strings.Contains(text, ShellWord(shown)+" ") {
				t.Errorf("%s for %q still gives a command:\n%s", name, repo, text)
			}
			if !strings.Contains(text, "no command is given") {
				t.Errorf("%s for %q doesn't say why no command is given:\n%s", name, repo, text)
			}
		}
		if got, want := strings.Count(externalWorktreeWarning(repo), "\n"), strings.Count(externalWorktreeWarning("/x/\x01"), "\n"); got != want {
			t.Errorf("warning for %q has %d line breaks, want %d", repo, got, want)
		}
	}
	for _, repo := range []string{"/x/my repo", "/x/plain"} {
		want := "cg worktree create --repo " + ShellWord(repo) + " <slug>"
		if w := externalWorktreeWarning(repo); !strings.Contains(w, want) {
			t.Errorf("warning for %q lacks %q:\n%s", repo, want, w)
		}
		if d := denyReason(t, repoGateDeny(repo)); !strings.Contains(d, want) {
			t.Errorf("deny for %q lacks %q:\n%s", repo, want, d)
		}
	}
}

// denyReason returns the permissionDecisionReason of a PreToolUse deny.
func denyReason(t *testing.T, deny string) string {
	t.Helper()
	var out struct {
		HookSpecificOutput struct {
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(deny), &out); err != nil {
		t.Fatalf("deny isn't JSON: %v\n%s", err, deny)
	}
	return out.HookSpecificOutput.PermissionDecisionReason
}
