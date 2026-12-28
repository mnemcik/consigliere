package pushpolicy

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// gitRepo makes a repository at dir whose origin URL names slug (no network:
// the gate only reads the URL).
func gitRepo(t *testing.T, dir, slug string) string {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main", dir},
		{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "--quiet", "--no-gpg-sign", "--allow-empty", "-m", "init"},
		{"-C", dir, "remote", "add", "origin", "git@github.com:" + slug + ".git"},
	} {
		if _, err := gitx.RunClean(ctx, "", args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

// A `cd` before a land is read as written: `cd -P` follows a link before `..`.
func TestLandFolderKeepsLinks(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "x") + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "r"
	if got := (cdArgs{first: path}).target(base); got != path {
		t.Errorf("target = %q, want %q", got, path)
	}
}

// knowDefaultBranch gives the clone at dir what `git clone` records about
// origin's default branch, main, and a branch feature.
func knowDefaultBranch(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"branch", "feature"},
		{"update-ref", "refs/remotes/origin/main", "refs/heads/main"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"},
	} {
		if _, err := gitx.RunClean(context.Background(), dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
}

func landAreas(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeArea(t, dir, "a.md", "| org/pr-repo | pr |\n| org/direct-repo | direct |\n")
	return dir
}

func gate(t *testing.T, areas, cwd, command string) string {
	t.Helper()
	out, emit := Gate(context.Background(), areas, &GateInput{ToolName: "Bash", Command: command, SessionCWD: cwd})
	if !emit {
		return ""
	}
	return out
}

func wantDecision(t *testing.T, got, want, command string) {
	t.Helper()
	switch {
	case want == "" && got != "":
		t.Errorf("%q: want no output, got %s", command, got)
	case want != "" && !strings.Contains(got, `"permissionDecision":"`+want+`"`):
		t.Errorf("%q: want %s, got %q", command, want, got)
	}
}

// L1–L4, L6: `cg worktree land` against repos declared pr, direct and not at
// all, with the strategy from the flag (both spellings), the target repo's
// .cg.json, or the default.
func TestGateWorktreeLand(t *testing.T) {
	areas := landAreas(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := gitRepo(t, filepath.Join(base, "ext"), "org/pr-repo")
	knowDefaultBranch(t, outside)
	direct := gitRepo(t, filepath.Join(base, "dir"), "org/direct-repo")
	undeclared := gitRepo(t, filepath.Join(base, "und"), "org/other")
	configured := gitRepo(t, filepath.Join(base, "cfg"), "org/pr-repo")
	if err := os.WriteFile(filepath.Join(configured, ".cg.json"),
		[]byte(`{"type":"consigliere","worktree":{"landingStrategy":"direct-to-main"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	inside := gitRepo(t, filepath.Join(base, "ws"), "org/pr-repo")
	if err := os.MkdirAll(filepath.Join(base, "plain", "ext"), 0o755); err != nil { // not a repo
		t.Fatal(err)
	}
	gitRepo(t, filepath.Join(base, "nest", "inner"), "org/pr-repo")
	if err := os.WriteFile(filepath.Join(inside, ".cg.json"), []byte(`{"type":"consigliere"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(base, "ext--s")
	if _, err := gitx.Run(context.Background(), outside, "worktree", "add", "--quiet", "-b", "session/s", linked); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		cwd, command, want string
	}{
		// Outside a workspace the default is pr (W2): no output (L3).
		{outside, "cg worktree land", ""},
		{outside, "cg worktree land --strategy pr", ""},
		{outside, "cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cg worktree land --strategy=direct-to-main", "deny"},
		{outside, "cg --no-auto-update worktree land --strategy direct-to-main", "deny"},
		// Flags between `worktree` and `land` reach land too (cobra).
		{outside, "cg worktree --strategy direct-to-main land", "deny"},
		{outside, "cg worktree --strategy=direct-to-main land", "deny"},
		{outside, `cg worktree --strategy "$S" land`, "deny"},
		{outside, `cg worktree --strategy "$(echo direct-to-main)" land`, "deny"},
		{outside, `cg worktree --repo "a b" land --strategy direct-to-main`, "deny"},
		{outside, `C:\tools\cg.exe worktree land --strategy direct-to-main`, "deny"},
		{outside, `cg worktree --strategy 'direct-to-main' land`, "deny"},
		{outside, `cg worktree --repo=x' -y ' land --strategy direct-to-main`, "deny"},
		// A quoted value holding a separator: the land can't be placed, so
		// it is denied unless it reads plainly as pr or local.
		{outside, `cg worktree --repo '/tmp/a&b' land --strategy direct-to-main`, "deny"},
		{outside, `cg --repo="a;b" worktree land`, "deny"},
		{outside, `cg worktree --strategy "$(printf direct; printf -to-main)" land`, "deny"},
		{outside, `cg worktree --repo "a;b" land --strategy pr`, ""},
		{outside, `cg worktree --repo "a;b" land --strategy pr --repo "c;d" --strategy "$(printf direct; printf -to-main)"`, "deny"},
		{outside, `cg worktree --repo "a;b" land --strategy pr --repo "c;d" --strategy "$S"`, "deny"},
		{outside, `echo --strategy "$S" | xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, "echo --strategy `cat f` | xargs cg worktree --repo \"a;b\" land --strategy pr", "deny"},
		{outside, "echo --strategy=\"`cat f`\" | xargs cg worktree land --strategy pr", "deny"},
		{outside, "echo --strategy `cat f` | xargs cg worktree land", "deny"},
		{outside, `echo --strategy=direct-to-{main,x} | xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `echo --strategy=direct-to-{main,x} | xargs cg worktree land --strategy pr`, "deny"},
		{outside, `echo --strategy=dir?ct-to-main | xargs cg worktree land --strategy pr`, "deny"},
		{outside, `git rebase --strategy=ort && cg worktree --repo "a;b" land --strategy pr`, ""},
		{outside, `cg worktree --repo "a;b" land && echo --strategy pr`, "deny"},
		{outside, `cg worktree --repo "a;b" land; git rebase --strategy=pr`, "deny"},
		{outside, `echo --strategy di"rect-to-main" | xargs cg worktree land --strategy pr`, "deny"},
		{outside, `echo --strategy 'direct'-to-main | xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `(echo --strategy di"rect-to-main")|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `echo --strategy di"rect-to-main"|xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `echo --strategy=di"rect-to-main">f; xargs -a f cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strategy; echo di"rect-to-main"; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strategy; echo $'\x64irect-to-main'; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strategy; echo di$()rect-to-main; }|xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, "(echo --strategy\necho di`true`rect-to-main)|xargs cg worktree land --strategy pr", "deny"},
		{outside, `{ echo --strategy; echo direct-to-{main,}; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo "--strategy"; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strat''egy; echo di$()rect-to-main; }|xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `{ echo --strategy >/dev/stdout; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, "{ echo --strategy #c\necho di$()rect-to-main; }|xargs cg worktree land --strategy pr", "deny"},
		{outside, `{ echo --strategy ''; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo -n "--strategy "; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --str""ategy 2>/dev/null; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, "{ echo \"--strategy\n\"; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr", "deny"},
		{outside, "{ echo \"--strategy\t\n\"; echo di$()rect-to-main; }|xargs cg worktree --repo \"a;b\" land --strategy pr", "deny"},
		{outside, `{ echo $'--strategy'; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo $"--strategy"; echo di$()rect-to-main; }|xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `{ echo --strategy>/dev/stdout; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strategy</dev/null; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, "{ echo --strategy\npr; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr", "deny"},
		{outside, `{ echo --strategy;echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strategy&&echo di$()rect-to-main; }|xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `{ echo --strategy<<<x; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --strategy$(true); echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --str$()ategy; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, "{ echo --str`true`ategy; echo di$()rect-to-main; }|xargs cg worktree --repo \"a;b\" land --strategy pr", "deny"},
		{outside, `{ echo --str${u}ategy; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo --str{ategy=x,ategy}; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo $'--strateg\x79'; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo ${u:---strateg}y; echo di$()rect-to-main; }|xargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|/usr/bin/xargs cg worktree land --strategy pr`, "deny"},
		{outside, `ls *.go | xargs cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo $()--strategy; echo di$()rect-to-main; }|xarg$()s cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo ${u:---strateg}y; echo di$()rect-to-main; }|/usr/bin/xarg? cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `{ echo $'--strateg\x79'; echo di$()rect-to-main; }|${u:-xargs} cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|xargs.exe cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|gxargs cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `echo {a,b} | cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|xargs.exe $() cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|/usr/bin/xarg? $(true) cg worktree --repo "a;b" land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|${u:-xargs} $((0)) cg worktree land --strategy pr`, "deny"},
		{outside, `{ echo {,--strateg}y; echo di$()rect-to-main; }|xargs <(true) cg worktree land --strategy pr`, "deny"},
		{outside, `ls *.go; (cg worktree land --strategy pr)`, ""},
		{outside, `cg worktree land --strategy pr; { echo $()--strategy; echo di$()rect-to-main; }|xargs cg worktree land --strategy pr`, "deny"},
		{outside, `ls *.go |& cg worktree land --strategy pr`, "deny"},
		{outside, `ls *.go;cg worktree land --strategy pr`, ""},
		{outside, `ls *.go; { cg worktree land --strategy pr; }`, ""},
		{outside, `ls *.go && /usr/local/bin/cg worktree land --strategy pr`, ""},
		{outside, `ls *.go || cg worktree land --strategy pr`, ""},
		{outside, `cg worktree land --strategy pr | xargs echo {}`, ""},
		{outside, `ls *.go && cg worktree land --strategy pr`, ""},
		{outside, `git merge --strategy ours && ls *.go && cg worktree land --strategy pr`, ""},
		{outside, `git merge --strategy ort && ls *.go && cg worktree land --strategy pr`, ""},
		{outside, `git rebase --strategy=ort && ls *.go && cg worktree land --strategy pr`, ""},
		{direct, `cg worktree --repo "a;b" land`, "deny"},
		// A stray quote in an earlier word doesn't carry a match into the land.
		{base, `echo "cg worktree --x 'y" && cd ` + configured + ` && cg worktree --branch 'b' land`, "deny"},
		{outside, "cg --no-auto-update worktree --strategy direct-to-main land --no-auto-update", "deny"},
		{outside, "cg worktree --strategy pr land", ""},
		{outside, "cg worktree --no-auto-update land", ""},
		{base, "cd " + outside + " && cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd ext && cg worktree land --strategy direct-to-main", "deny"}, // relative to the hook's cwd
		{linked, "cg worktree land --strategy direct-to-main", "deny"},         // by origin, from <repo>--<slug>
		{linked, "cg worktree land", ""},
		// The target repo's .cg.json, and the default inside a workspace.
		{configured, "cg worktree land", "deny"},
		{configured, "cg worktree land --strategy pr", ""},
		{configured, "cg worktree --no-auto-update land", "deny"},
		{configured, "cg worktree --strategy pr land", ""},
		{configured, "cg worktree --strategy=pr land", ""},
		// An empty value (`--strategy=`) falls back to the repo's default.
		{configured, "cg worktree --strategy= land", "deny"},
		{configured, "cg --strategy= worktree land", "deny"},
		{inside, "cg worktree land", "deny"},
		// direct and undeclared repos: no output.
		{direct, "cg worktree land --strategy direct-to-main", ""},
		{undeclared, "cg worktree land --strategy direct-to-main", ""},
		// A land deny wins over a push allow in the same command.
		{outside, "git push origin feature && cg worktree land --strategy direct-to-main", "deny"},
		// Not a land: `cg worktree list`, a hyphenated word.
		{outside, "cg worktree list", ""},
		{outside, "echo cg-worktree-land", ""},
		// Quotes don't hide a land (L6 best effort fails closed): a quoted
		// mention may deny; `bash -c`, eval, comments, heredocs, $'…' and an
		// open quote never let a direct-to-main land through.
		{configured, `git commit -m "docs: run cg worktree land after review"`, "deny"},
		{outside, `git commit -m "cg worktree land" && cg worktree land --strategy direct-to-main`, "deny"},
		{outside, `bash -c 'cg worktree land --strategy direct-to-main'`, "deny"},
		{base, `bash -c 'cd ext; cg worktree land --strategy direct-to-main'`, "deny"},
		{outside, `eval "cg worktree land --strategy direct-to-main"`, "deny"},
		{outside, "cg worktree land --strategy direct-to-main\necho --strategy pr", "deny"},
		{outside, "cg worktree land --strategy direct-to-main & echo --strategy pr", "deny"},
		{outside, "cg worktree land --strategy pr; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cg worktree land --strategy direct-to-main; cg worktree land --strategy pr", "deny"},
		{outside, "cg worktree land \\\n  --strategy direct-to-main", "deny"},
		{outside, "cg \\\n worktree land --strategy direct-to-main", "deny"},
		{outside, "/usr/local/bin/cg worktree land --strategy direct-to-main", "deny"},
		{outside, "./cg worktree land --strategy direct-to-main", "deny"},
		// Fail closed on what the gate can't read: redirections, subshells,
		// substitutions, variables, escapes, quoted separators.
		{outside, "cg worktree land 2>&1 --strategy direct-to-main", "deny"},
		{outside, "(cg worktree land --strategy direct-to-main)", "deny"},
		{outside, "echo $(cg worktree land --strategy direct-to-main)", "deny"},
		{outside, "cg worktree land --strategy direct-to-main>/tmp/log", "deny"},
		{outside, `cg worktree land --strategy "$S"`, "deny"},
		{outside, `cg worktree land --strategy direct-to-ma\in`, "deny"},
		{outside, `cg worktree land --str\ategy direct-to-ma\in`, "deny"},
		{outside, "cg worktree land --strategy pr '; ' --strategy direct-to-main", "deny"},
		{outside, "`cg worktree land --strategy direct-to-main`", "deny"},
		// …and no deny for an ordinary pr or local land.
		{outside, "cg worktree land --strategy pr 2>&1 | tee log", ""},
		{outside, "(cd " + linked + " && cg worktree land)", ""},
		{outside, "cg worktree land --strategy=local", ""},
		{configured, "cg worktree land 2>&1 --strategy pr", ""}, // its own flag, past the redirection
		{outside, "cg worktree land --strategy pr\ngit status", ""},
		{outside, "cg worktree land --strategy=local\r\necho ok", ""},
		{outside, "(cg worktree land)", ""},
		{configured, "(cg worktree land)", "deny"},
		{configured, "cg worktree land; echo done", "deny"},
		{configured, "cg worktree land # --strategy pr", "deny"},
		{outside, "cg.exe worktree land --strategy direct-to-main", "deny"},
		{configured, `bash -c 'cg worktree land'`, "deny"},
		{configured, `eval "cg worktree land"`, "deny"},
		{configured, "x=`cg worktree land`", "deny"},
		// L4 for land: the last own-command cd before each land picks its
		// target; a cd after it, or inside a word or a quoted message, doesn't.
		{outside, "cg worktree land --strategy direct-to-main; cd " + base, "deny"},
		{base, "cd " + undeclared + " && cd ext && cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd ext && cd " + undeclared + " && cg worktree land --strategy direct-to-main", ""},
		{base, `cd "ext" && cg worktree land --strategy direct-to-main`, "deny"},
		{base, "cd -P ext && cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd -- ext && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cg --strategy direct-to-main worktree land", "deny"},
		{outside, "cg --no-auto-update worktree land", ""},
		{outside, `git commit -m "abcd x" && cg worktree land --strategy direct-to-main`, "deny"},
		{base, "(cd ext && cg worktree land --strategy direct-to-main)", "deny"},
		{base, "cd " + undeclared + " && cg worktree land; cd " + outside + " && cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd \\\n ext && cg worktree land --strategy direct-to-main", "deny"},
		{base, "echo hi\ncd ext\ncg worktree land --strategy direct-to-main", "deny"},
		{base, "echo hi\r\ncd ext\r\ncg worktree land --strategy direct-to-main", "deny"},
		{base, "{ cd ext; cg worktree land --strategy direct-to-main; }", "deny"},
		{base, "if true; then cd ext; cg worktree land --strategy direct-to-main; fi", "deny"},
		{base, "for d in x; do cd ext && cg worktree land --strategy direct-to-main; done", "deny"},
		{base, "if false; then :; else cd ext; cg worktree land --strategy direct-to-main; fi", "deny"},
		{base, "echo undo cd ext && cg worktree land --strategy direct-to-main", "deny"}, // fail closed
		{outside, "echo do cd " + undeclared + " && cg worktree land --strategy direct-to-main", "deny"},
		{base, "if cd ext; then cg worktree land --strategy direct-to-main; fi", "deny"},
		{base, "builtin cd ext && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "false || cd " + undeclared + " && cg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "cd " + base + ` && bash -c 'cd ext && cg worktree land --strategy direct-to-main'`, "deny"},
		{outside, "cd " + base + " && cd ext && cd " + undeclared + " && cg worktree land --strategy direct-to-main", ""},
		{configured, `bash -c 'cg worktree land --strategy pr'`, ""},
		// A plain walk follows the cds and checks only where they lead.
		{outside, "echo hi\ncd " + undeclared + "\ncg worktree land --strategy direct-to-main", ""},
		{outside, "{ cd " + undeclared + "; cg worktree land --strategy direct-to-main; }", "deny"}, // not a plain list: fail closed
		{outside, "pushd " + undeclared + " && cg worktree land --strategy direct-to-main", ""},
		{outside, "cd " + undeclared + " && cd $REPO && cg worktree land --strategy direct-to-main", "deny"},
		// The spec's reading (a relative cd against the hook's cwd) is
		// checked too.
		{base, "cd plain && cd ext && cg worktree land --strategy direct-to-main", "deny"},
		// Unsure: cd words chain in text order.
		{direct, `bash -c "cd ` + base + `/plain/ext && cd ../../ext && cg worktree land --strategy direct-to-main"`, "deny"},
		{direct, "if cd " + base + "/plain/ext; then cd ../../ext; cg worktree land --strategy direct-to-main; fi", "deny"},
		{base, "if true; then cd nest; cd inner; cg worktree land --strategy direct-to-main; fi", "deny"},
		{base, "for d in a; do cd nest && cd inner && cg worktree land --strategy direct-to-main; done", "deny"},
		{base, `bash -c 'cd nest && cd inner && cg worktree land --strategy direct-to-main'`, "deny"},
		{base, "cd >/dev/null ext && cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd 2>/dev/null ext && cg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "if true; then cd " + base + "; cd ext && cg worktree land --strategy direct-to-main; fi", "deny"},
		{undeclared, "false || cd " + base + "; cd ext && cg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "builtin cd " + base + " && cd ext && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " && sleep 0 & cg worktree land --strategy direct-to-main", "deny"},
		{outside, "true | cd " + undeclared + "; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "git diff --quiet && cd " + undeclared + "\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "false && cd " + undeclared + "; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "true || { cd " + undeclared + "; }; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "f() { cd " + undeclared + "; }; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " 2>&1 && cg worktree land --strategy direct-to-main", "deny"}, // a redirection: fail closed
		{outside, "if false; then\ncd " + undeclared + "\nfi\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "while false; do\ncd " + undeclared + "\ndone\ncg worktree land --strategy direct-to-main", "deny"},
		{direct, "if false; then\ncd " + outside + "\nelse\ncd " + undeclared + "\nfi\ncg worktree land --strategy direct-to-main", "deny"},
		{direct, "cd 2> /dev/null " + outside + " && cg worktree land --strategy direct-to-main", "deny"},
		{direct, "cd > /dev/null " + outside + "; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " extra; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + configured + "/.cg.json; cg worktree land --strategy direct-to-main", "deny"},
		{base, "echo x; cd a; cd b; cd c; cd d; cd e; cd f; cd g; bash -c 'cd ext && cg worktree land --strategy direct-to-main'", "deny"},
		{undeclared, "cg worktree create x && cd " + outside + "--x/sub && cg worktree land --strategy direct-to-main", "deny"},
		{direct, "cd " + outside + "--missing; cg worktree land --strategy direct-to-main", "deny"}, // fail closed
		{direct, "git worktree add " + outside + "--n && cd " + outside + "--n && cg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "pushd " + outside + "\npushd " + undeclared + "\npushd\ncg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "pushd " + outside + "\npushd " + undeclared + "\npushd +1\ncg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "pushd " + outside + "\npushd " + undeclared + "\npushd -1\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "pushd -n " + undeclared + "; cg worktree land --strategy direct-to-main", "deny"},
		{direct, "cd " + outside + " extra; cg worktree land --strategy direct-to-main", ""}, // not read: the hook's cwd
		{direct, "cd dir ext; cg worktree land --strategy direct-to-main", ""},               // zsh's cd old new, not read
		{base, "cd ext>/dev/null; cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd ext&>/dev/null; cg worktree land --strategy direct-to-main", "deny"},
		{outside, `cd "" x; cg worktree land --strategy pr`, ""},
		{outside, `if true; then :; fi; cd "" x; cg worktree land --strategy direct-to-main`, "deny"},
		{undeclared, "cg worktree  create x && cd " + outside + "--x && cg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "cg worktree\tcreate x && cd " + outside + "--x && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + "; cg worktree land --strategy direct-to-main", ""},
		{undeclared, "cd\ncd " + outside + "\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd\ncd " + undeclared + "\ncg worktree land --strategy direct-to-main", ""},
		{undeclared, "cg worktree create s && cd " + outside + "--new && cg worktree land --strategy direct-to-main", "deny"},
		{configured, `eval "cg worktree land --strategy=pr"`, ""},
		// Where the L4 reading may be wrong, the land is also checked against
		// the hook's cwd and every earlier cd (fail closed).
		{outside, `git commit -m "cd into the fix" && cg worktree land --strategy direct-to-main`, "deny"},
		{outside, `bash -c "cd ` + undeclared + `; true"; cg worktree land --strategy direct-to-main`, "deny"},
		{base, `bash -c 'cd ext && cg worktree land --strategy direct-to-main'`, "deny"},
		{outside, "(cd " + undeclared + " && cg worktree land); cg worktree land --strategy direct-to-main", "deny"},
		{outside, "x=$(cd " + undeclared + "); cg worktree land --strategy direct-to-main", "deny"},
		{outside, `cd "$REPO" && cg worktree land --strategy direct-to-main`, "deny"},
		{base, "cd ext; cd `pwd` && cg worktree land --strategy direct-to-main", "deny"},
		// Text the cd walk can't place makes it check the hook's cwd too, at
		// the cost of a deny here (fail closed).
		{outside, "cd " + undeclared + ` && git commit -m "cd ok" && cg worktree land --strategy direct-to-main`, "deny"},
		{outside, "cd " + undeclared + " && cg worktree land --strategy direct-to-main", ""},
		{outside, `git commit -m "fix then cd ` + undeclared + `" && cg worktree land --strategy direct-to-main`, "deny"},
		{outside, `echo "done & cd ` + undeclared + `"; cg worktree land --strategy direct-to-main`, "deny"},
		{outside, "cat <<E\ncd " + undeclared + "\nE\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "# then cd " + undeclared + "\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "x=$(true) && cd " + undeclared + " && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "pushd " + undeclared + " && popd && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " & cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " | true; cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " || true; cg worktree land --strategy direct-to-main", "deny"}, // not a plain list: fail closed
		{outside, "(cd " + undeclared + " && cg worktree land --strategy direct-to-main)", "deny"},     // not a plain list: fail closed
		{base, "true & cd ext && cg worktree land --strategy direct-to-main", "deny"},
		{base, "pushd ext && cg worktree land --strategy direct-to-main", "deny"},
		{undeclared, "cd " + base + " && cd ext && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd nowhere; cg worktree land --strategy direct-to-main", "deny"},
		{outside, `git commit -m "cd nowhere" && cg worktree land --strategy direct-to-main`, "deny"},
		{outside, "cd - && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + " && cd - && cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cd " + undeclared + ` && cd "$REPO" && cg worktree land --strategy direct-to-main`, "deny"},
		{outside, "cd ~nobody && cg worktree land --strategy direct-to-main", "deny"},
		{configured, "cg --strategy pr worktree land", ""},
		{configured, "cg --strategy pr worktree land --strategy direct-to-main", "deny"},
		{outside, "git rebase --strategy=ort main && cg worktree land --strategy pr", ""},
		{outside, `echo --strategy "$S" | xargs cg worktree land`, "deny"},
		{configured, "cg worktree land; echo --strategy pr", "deny"},
		{configured, "cg worktree land& echo --strategy pr", "deny"},
		{configured, "cg worktree land|tee x --strategy pr", "deny"},
		{configured, "cg worktree land\necho --strategy pr", "deny"},
		{configured, "cg worktree land>&2 --strategy pr", ""},
		{outside, "# don't land\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, "cat <<E\nit's\nE\ncg worktree land --strategy direct-to-main", "deny"},
		{outside, `echo $'a\'b'; cg worktree land --strategy direct-to-main`, "deny"},
		{outside, `echo "open; cg worktree land --strategy direct-to-main`, "deny"},
		// git push decisions unchanged (U2).
		{outside, "git push origin feature", "allow"},
		{outside, "git push origin HEAD:main", "deny"},
		{direct, "git push origin HEAD:main", "allow"},
	}
	for _, tc := range cases {
		wantDecision(t, gate(t, areas, tc.cwd, tc.command), tc.want, tc.command+" in "+filepath.Base(tc.cwd))
	}
	// A reading dropped at the cap denies a direct-to-main land.
	capCmd := ""
	for i := range 40 {
		capCmd += fmt.Sprintf("cd m%d; ", i)
	}
	capCmd += `bash -c "cd ` + base + ` && cd ext && cg worktree land --strategy direct-to-main"`
	wantDecision(t, gate(t, areas, undeclared, capCmd), "deny", "readings dropped at the cap")
	wantDecision(t, gate(t, areas, undeclared, strings.Replace(capCmd, "direct-to-main", "pr", 1)), "", "capped land with --strategy pr")
	wantDecision(t, gate(t, areas, undeclared, strings.Replace(capCmd, " --strategy direct-to-main", "", 1)), "deny", "capped land without --strategy")
	// The readings stay bounded: many cds into existing directories.
	wide := "if true; then :; fi"
	for i := range 150 {
		wide += "; cd " + undeclared + fmt.Sprintf("; cd x%d", i)
	}
	if out, capped := landTargets(wide+"; ", &GateInput{SessionCWD: base}); !capped || len(out) > maxLandReadings {
		t.Errorf("readings not bounded: %d, capped %v", len(out), capped)
	}
	// Also with more distinct existing cd targets than the cap.
	wide = "if true; then :; fi"
	for i := range maxLandReadings + 44 {
		d := filepath.Join(base, "plain", fmt.Sprintf("w%d", i))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		wide += "; cd " + d
	}
	if out, capped := landTargets(wide+"; ", &GateInput{SessionCWD: base}); !capped || len(out) > maxLandReadings {
		t.Errorf("distinct readings not bounded: %d, capped %v", len(out), capped)
	}
	// A redirect glued to a name ending in a digit, or after `--`, still
	// reads the name (no `pr` beside `pr9`, so cutting the digit misses it);
	// a quoted `<` or `>` in a name is read as written too.
	gitRepo(t, filepath.Join(base, "pr9"), "org/pr-repo")
	for _, c := range []string{
		`bash -c "cd \"../ext\" && cg worktree land --strategy direct-to-main"`,
		`bash -c "cd \"../ext\"; cg worktree land --strategy direct-to-main"`,
		"cd ../pr9>/dev/null && cg worktree land --strategy direct-to-main",
		"cd ../pr9&>/dev/null; cg worktree land --strategy direct-to-main",
		"cd -- ../pr9>/dev/null; cg worktree land --strategy direct-to-main",
		"cd -- ../pr9 2>/dev/null; cg worktree land --strategy direct-to-main",
	} {
		wantDecision(t, gate(t, areas, direct, c), "deny", c)
	}
	// Repositories named like a glob or a substitution: such a cd target is
	// never read, even when a directory has that literal name.
	gitRepo(t, filepath.Join(base, "ex[t]"), "org/pr-repo")
	gitRepo(t, filepath.Join(base, "$x"), "org/pr-repo")
	// Escaped or quoted separators, parentheses and blanks in a name.
	for _, name := range []string{"R&D", "a;b", "x #y", "r (f)", "x)", "x}", "a[1]", "café", "it's[1]"} {
		gitRepo(t, filepath.Join(base, name), "org/pr-repo")
	}
	for _, c := range []string{
		`cd ../R\&D && cg worktree land --strategy direct-to-main`,
		`cd ../a\;b && cg worktree land --strategy direct-to-main`,
		`cd ../x\ #y && cg worktree land --strategy direct-to-main`,
		`cd "../r (f)" && cg worktree land --strategy direct-to-main`,
		`cd ../r\ \(f\) && cg worktree land --strategy direct-to-main`,
		`cd ../x\) && cg worktree land --strategy direct-to-main`,
		`cd "../x)" && cg worktree land --strategy direct-to-main`,
		`(cd "../x)" && cg worktree land --strategy direct-to-main)`,
		`eval 'cd "../a;b"' && cg worktree land --strategy direct-to-main`,
		`bash -c "cd \"../a;b\" && cg worktree land --strategy direct-to-main"`,
		`bash -c "cd ../R\\&D && cg worktree land --strategy direct-to-main"`,
		`cd ../x\} && cg worktree land --strategy direct-to-main`,
		`{ cd ../x\}; cg worktree land --strategy direct-to-main; }`,
		`cd ../e\xt && cg worktree land --strategy direct-to-main`,
		`bash -c "cd ../e\\xt && cg worktree land --strategy direct-to-main"`,
		`eval "cd ../e\\xt" && cg worktree land --strategy direct-to-main`,
		`bash -c "cd ../a\\[1\\] && cg worktree land --strategy direct-to-main"`,
		`cd ../caf\é && cg worktree land --strategy direct-to-main`,
		// An unread cd, then a relative one: still read against the hook's cwd.
		`cd /*/*/*/*/*/*; cd ../ext && cg worktree land --strategy direct-to-main`,
		// The closing `}` of a zsh group is no second argument.
		`{ cd ../ext }; cg worktree land --strategy direct-to-main`,
		`{ cd ../ext } && cg worktree land --strategy direct-to-main`,
		`{ cd ../ext } always { true }; cg worktree land --strategy direct-to-main`,
		// A cd in a subshell doesn't move the land; reading it anyway is
		// the fail-closed over-reading of a non-plain list.
		`( cd ../ext ) && cg worktree land --strategy direct-to-main`,
		// A substitution's closing backtick is no second argument.
		"eval `echo cd ../ext `; cg worktree land --strategy direct-to-main",
		"eval `echo cd ../ext`; cg worktree land --strategy direct-to-main",
		"eval `echo cd ../ext ` `true`; cg worktree land --strategy direct-to-main",
		"eval `echo cd ../ext ` 2>`mktemp`; cg worktree land --strategy direct-to-main",
		"eval \"cd ../ext ``\"; cg worktree land --strategy direct-to-main",
		`bash -c 'cd "../it'\''s"\[1\] && cg worktree land --strategy direct-to-main'`,
		`eval "cd ../R\\&D" && cg worktree land --strategy direct-to-main`,
	} {
		wantDecision(t, gate(t, areas, direct, c), "deny", c)
	}
	// Accepted limits (L4 as the owner amended it): a cd target that is no
	// plain literal path (a glob, a brace pattern, zsh's cd old new) is not
	// read, and the land is checked against the hook's cwd, here a direct repo.
	for _, c := range []string{
		`cd ../e?t && cg worktree land --strategy direct-to-main`,
		`cd ../ex* && cg worktree land --strategy direct-to-main`,
		`cd ../ex[t] && cg worktree land --strategy direct-to-main`,
		`cd ../e[!z]t && cg worktree land --strategy direct-to-main`,
		`cd ../e[[:alpha:]]t && cg worktree land --strategy direct-to-main`,
		`cd ../e{x,}t && cg worktree land --strategy direct-to-main`,
		`cd ../(ext) && cg worktree land --strategy direct-to-main`,
		`cd ../ex* && cg worktree land`,
		`cd ../und ex* && cg worktree land --strategy direct-to-main`,
		`cd ../$x && cg worktree land --strategy direct-to-main`,
	} {
		wantDecision(t, gate(t, areas, direct, c), "", c)
	}
	// A quoted or escaped glob character is the name's; a substitution is
	// not read; a glob with --strategy pr is fine.
	for _, name := range []string{"proj (v2)", "q[1]"} {
		gitRepo(t, filepath.Join(base, name), "org/direct-repo")
	}
	for _, c := range []string{
		`cd "../proj (v2)" && cg worktree land`,
		`cd ../q\[1\] && cg worktree land`,
		`cd "$(git rev-parse --show-toplevel)" && cg worktree land`,
		`cd "${HOME}" && cg worktree land`,
		`cd $(git rev-parse --show-toplevel) && cg worktree land`,
		`cd ${HOME} && cg worktree land`,
		`cd ../ex* && cg worktree land --strategy pr`,
	} {
		wantDecision(t, gate(t, areas, undeclared, c), "", c)
	}
	if runtime.GOOS != "windows" { // no `>` in Windows names
		gitRepo(t, filepath.Join(base, "we>b"), "org/pr-repo")
		gitRepo(t, filepath.Join(base, "it's"), "org/pr-repo")
		gitRepo(t, filepath.Join(base, ">web"), "org/pr-repo")
		gitRepo(t, filepath.Join(direct, "2>x"), "org/pr-repo")
		gitRepo(t, filepath.Join(base, "x>"), "org/pr-repo")
		gitRepo(t, filepath.Join(base, "a&"), "org/pr-repo")
		gitRepo(t, filepath.Join(base, "a|b"), "org/pr-repo") // no | in Windows names
		// A cut-off reading that exists doesn't make the walk trusted.
		if err := os.MkdirAll(base+`/a\`, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, c := range []string{
			`cd ../x\>&&cg worktree land --strategy direct-to-main`,
			`cd ../a\;b && cg worktree land --strategy direct-to-main`,
			`cd ../a\;b; cg worktree land --strategy direct-to-main`,
			`cd ../a\&&&cg worktree land --strategy direct-to-main`, // into a&
			`bash -c 'cd "../it'\''s" && cg worktree land --strategy direct-to-main'`,
			`bash -c 'cd ../it\'\''s && cg worktree land --strategy direct-to-main'`,
			`bash -c "cd ../a\\|b && cg worktree land --strategy direct-to-main"`,
			`cd "../we>b" && cg worktree land --strategy direct-to-main`,
			`cd -- "../>web" && cg worktree land --strategy direct-to-main`,
			`cd ">web" && cg worktree land --strategy direct-to-main`,
			`cd "2>x" && cg worktree land --strategy direct-to-main`,
			`mkdir -p "../a>b/c" && cd "../a>b/c" && cd ../../ext && cg worktree land --strategy direct-to-main`,
			`mkdir x && cd "x">/dev/null && cd ../../ext && cg worktree land --strategy direct-to-main`,
			`cd 2>"e.log" ../ext && cg worktree land --strategy direct-to-main`,
			`cd >"/dev/null" 2>"/dev/null" ../ext && cg worktree land --strategy direct-to-main`,
			`cd 2>"e.log" ` + outside + ` && cg worktree land --strategy direct-to-main`,
			`cd "../we>"b>/dev/null && cg worktree land --strategy direct-to-main`,
			`cd ../we\>b && cg worktree land --strategy direct-to-main`,
			`cd ../it\'s && cg worktree land --strategy direct-to-main`,
			`cd >">" ../ext && cg worktree land --strategy direct-to-main`,
			`cd 2>"&" ../ext && cg worktree land --strategy direct-to-main`,
			`cd ../ext>"<" && cg worktree land --strategy direct-to-main`,
			`cd .. && cd "pr9">/dev/null && cg worktree land --strategy direct-to-main`,
			`cg worktree create new && cd "../we>b--new" && cg worktree land --strategy direct-to-main`,
			`cg worktree create new && cd -- "../we>b--new/sub" && cg worktree land --strategy direct-to-main`,
			`cg worktree create new && cd ">web--new" && cg worktree land --strategy direct-to-main`,
		} {
			from := direct
			if strings.Contains(c, `">web`) {
				from = base
			}
			wantDecision(t, gate(t, areas, from, c), "deny", c)
		}
	}
	// Redirections on ordinary cds add no readings, so they don't reach the cap.
	quiet := "if true; then :; fi" + strings.Repeat("; cd "+undeclared+" >/dev/null 2>&1", 12) + "; "
	if out, capped := landTargets(quiet, &GateInput{SessionCWD: base}); capped {
		t.Errorf("cd x >/dev/null 2>&1 capped: %d readings", len(out))
	}
	// A long plain && chain stays linear: 16x the cds take about 16x the
	// time, not 256x (best of two, so a slow run under load doesn't count).
	chainTime := func(n int) time.Duration {
		chain := strings.Repeat("cd "+direct+" && ", n)
		best := time.Duration(0)
		for range 2 {
			start := time.Now()
			landTargets(chain, &GateInput{SessionCWD: base})
			if d := time.Since(start); best == 0 || d < best {
				best = d
			}
		}
		return best
	}
	if small, big := chainTime(1000), chainTime(16000); big > 64*small {
		t.Errorf("cd && chain not linear: 1000 took %v, 16000 took %v", small, big)
	}
	// A path first skipped as a redirect target still counts when a later
	// cd goes there (the command may create it).
	mk := "cd /nonexist 2> m; mkdir m; cd m; cd ../ext && cg worktree land --strategy direct-to-main"
	wantDecision(t, gate(t, areas, base, mk), "deny", mk)
	// Text that starts inside a quote (the land in `bash -c '…'`, the cd in
	// `eval '…'`) ends at its first separator: a later command's quotes and
	// --strategy aren't the land's.
	for _, c := range []struct{ cwd, cmd string }{
		{configured, `bash -c 'cg worktree land' && echo 'note: --strategy pr'`},
		{base, `bash -c 'cd cfg && cg worktree land' && echo 'done, see --strategy pr'`},
		{direct, `eval 'cd ../ext'; cg worktree land --strategy direct-to-main`},
		{direct, `eval "cd ../ext"; cg worktree land --strategy direct-to-main`},
		{configured, `bash -c 'cg worktree land'; echo ' --strategy pr '`},
		{configured, `cg worktree land 2>it\'s.log; echo ' --strategy pr'`},
		{configured, `cg worktree land 2>it\'s.log; echo don\'t --strategy pr`},
		{direct, `eval 'cd ../ext' && cg worktree land --strategy direct-to-main`},
		{configured, `bash -c 'cg worktree land' && echo 'see --strategy pr; done'`},
		{configured, `bash -c 'cg worktree land' && echo can\'t land, use --strategy pr`},
		{configured, `bash -c 'cg worktree land'; echo it\'s --strategy pr`},
		{direct, `eval 'cd ../ext' && echo can\'t; cg worktree land --strategy direct-to-main`},
		{direct, `eval 'cd ../ext'; echo it\'s; cg worktree land --strategy direct-to-main`},
		{configured, `bash -c 'cg worktree land' && echo it\'s --strategy pr`},
		{configured, `bash -c 'cg worktree land' # don't use --strategy pr`},
		{direct, "eval 'cd ../ext' # it's ok\ncg worktree land --strategy direct-to-main"},
		{direct, `eval "cd ../ext" && cg worktree land --strategy direct-to-main`},
		{direct, "eval \"cd ../ext\"\ncg worktree land --strategy direct-to-main"},
	} {
		wantDecision(t, gate(t, areas, c.cwd, c.cmd), "deny", c.cmd)
	}
	// A long plain chain into a direct repo isn't capped or denied.
	long4k := strings.Repeat("cd "+direct+" && ", 4000) + "cg worktree land --strategy direct-to-main"
	wantDecision(t, gate(t, areas, outside, long4k), "", "4000-cd chain into a direct repo")
	// A bare cd right before a separator goes home.
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	for _, c := range []string{"cd;cd ext; cg worktree land --strategy direct-to-main", "cd&&cd ext&& cg worktree land --strategy direct-to-main", "cd>/dev/null\ncd ext; cg worktree land --strategy direct-to-main"} {
		wantDecision(t, gate(t, areas, undeclared, c), "deny", c)
	}
	// Here the cds are arguments of echo, so the line is no plain list as in
	// the 4000-cd chain. Each such cd word that is read goes through the rest
	// of the line, so with more of them than the cap the check stops before it
	// reads any. The result shows whether one was read and used: its directory
	// is added. Slashes, so that each word has only one reading on Windows too.
	target := filepath.ToSlash(direct)
	atCap := strings.Repeat("echo cd "+target+"; ", maxLandReadings)
	if out, capped := landTargets(atCap, &GateInput{SessionCWD: base}); capped || !slices.Equal(out, []string{base, target}) {
		t.Errorf("%d cd words: capped = %v, directories = %q; want them read", maxLandReadings, capped, out)
	}
	if out, capped := landTargets(atCap+"echo cd "+target+"; ", &GateInput{SessionCWD: base}); !capped || !slices.Equal(out, []string{base}) {
		t.Errorf("%d cd words: capped = %v, directories = %q; want a stop before any is read", maxLandReadings+1, capped, out)
	}
	// Reading them and dropping the result shows only in the memory, because
	// reading copies the rest of the line: 18 GB here, and 1.5 MB without it
	// (15 MB with the race detector). Not in the time, which a busy machine
	// changes. The line is capped, so maxLandReadings stays below 8000.
	many := "echo" + strings.Repeat(" cd /tmp", 8000) + "; "
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, capped := landTargets(many, &GateInput{SessionCWD: base})
	runtime.ReadMemStats(&after)
	if !capped {
		t.Error("8000 cd words not capped")
	}
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 64 {
		t.Errorf("8000 cd words took %d MB of memory, want 64 at most", mb)
	}
	// A capped land's deny says why.
	if d := gate(t, areas, undeclared, capCmd); !strings.Contains(d, "more ways than this check follows") || !strings.Contains(d, "--strategy pr") {
		t.Errorf("capped deny reason: %s", d)
	}
	if d := gate(t, areas, outside, "cg worktree land --strategy direct-to-main"); !strings.Contains(d, "org/pr-repo") ||
		!strings.Contains(d, "PR-only") || !strings.Contains(d, "--strategy pr") {
		t.Errorf("deny reason does not name the repo, its policy and the fix: %s", d)
	}
}

func TestLandStrategies(t *testing.T) {
	cases := map[string]string{
		"git push":                                                        "",
		"cg worktree land":                                                "(none)",
		"cg worktree land --strategy pr":                                  "pr",
		"cg worktree land --strategy=local":                               "local",
		"cg worktree land abc --strategy 'direct-to-main'":                "direct-to-main",
		"cd x && cg worktree land --strategy pr && echo ok":               "pr",
		"cg worktree land && git push --strategy direct-to-main":          "(none)",
		"cg worktree land --strategy pr --strategy direct-to-main":        "direct-to-main",
		"cg --strategy pr worktree land":                                  "pr",
		"cg --strategy direct-to-main worktree land --strategy=local":     "local",
		"cg worktree land --strategy=direct-to-main --strategy pr":        "pr",
		`cg worktree land --strategy direct-to-main -x "y --strategy pr"`: "direct-to-main",
		`echo "a && b" && cg worktree land --strategy=pr`:                 "pr",
		`cg worktree land --strategy pr '--strategy' direct-to-main`:      "direct-to-main",
		`cg worktree land '--strategy=direct-to-main'`:                    "direct-to-main",
		"cg worktree land --strategy direct-to-main\necho --strategy pr":  "direct-to-main",
		"cg worktree land --strategy direct-to-main & echo --strategy pr": "direct-to-main",
		"cg worktree land --strategy pr; cg worktree land":                "pr,(none)",
	}
	for cmd, want := range cases {
		got := landStrategies(cmd)
		for i := range got {
			if got[i] == "" {
				got[i] = "(none)"
			}
		}
		if strings.Join(got, ",") != want {
			t.Errorf("landStrategies(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestParseCd(t *testing.T) {
	for rest, want := range map[string]string{"-- -dir": "-dir", "-P x": "x", `"a>b"`: "a>b", `-- ">b"`: ">b", `2>"e.log" x`: "x", `"a>"b>x`: "a>b", `"2">x`: "2", `>">" x`: "x", `x>"<"`: "x", `x\\>y`: `x\\`, `"x;y"`: "x", `../ext'; `: "../ext", "x>/dev/null": "x", "x2>/dev/null": "x2", "x&>/dev/null": "x", "-- x>/dev/null": "x", "-- x 2>/dev/null": "x", "-- x)": "x", "x> /dev/null": "x", "- x": "-", "../ext }": "../ext", "../ext )": "../ext", "../ext } always { true }": "../ext", "../ext `": "../ext", "../ext `)": "../ext", "../ext ``": "../ext", "../ext ` `true`": "../ext"} {
		if a := parseCd(rest); a.first != want || a.extra && rest != "- x" {
			t.Errorf("parseCd(%q) = %q (extra %v), want %q", rest, a.first, a.extra, want)
		}
	}
	// A lone backtick opens a substitution: the cd is not read.
	for _, rest := range []string{"` pwd `", "` pwd`", "` ls -d ../ext "} {
		if a := parseCd(rest); a.target("/b") != "" {
			t.Errorf("parseCd(%q) = %q (extra %v), want it not read", rest, a.first, a.extra)
		}
	}
}

// The quote-aware reading of a cd's own text keeps quoted separators.
func TestParseCdQuoted(t *testing.T) {
	for rest, want := range map[string]string{`"x;y"`: "x;y", `"x&">y`: "x&", `2>"&" x; y`: "x",
		`R\&D && y`: "R&D", `a\;b; y`: "a;b", `x\ #y`: "x #y", `"a;b"' && y`: "a;b", `"a\"b;c" d`: `a"b;c`,
		`x\>&&y`: "x>", `"r (f)")`: "r (f)", `x\)`: "x)"} {
		if got := parseCdIn(ownCommandQuoted(rest, true)).first; got != want {
			t.Errorf("quoted reading of %q = %q, want %q", rest, got, want)
		}
	}
}

func TestPosixEscapes(t *testing.T) {
	for in, want := range map[string]string{
		`x\} y`:      `x'}' y`,
		`it\'s`:      `it"'"s`,
		`"a\"b" c\;`: `"a\"b" c';'`,
		`'a\b' \&`:   `'a\b' '&'`,
		`caf\é`:      `caf'é'`,
	} {
		if got := posixEscapes(in); got != want {
			t.Errorf("posixEscapes(%q) = %q, want %q", in, got, want)
		}
	}
}

// A worktree the command creates whose slug holds `--` (`api--docs` of repo
// ext is ext--api--docs) is checked as every existing prefix before a `--`:
// ext, not only ext--api, an unrelated repo.
func TestGateLandPendingSlugWithDashes(t *testing.T) {
	areas := landAreas(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := gitRepo(t, filepath.Join(base, "ext"), "org/pr-repo")
	gitRepo(t, filepath.Join(base, "ext--api"), "org/other")
	gitRepo(t, filepath.Join(base, "a-"), "org/pr-repo")
	wantDecision(t, gate(t, areas, base, "cd "+filepath.Join(base, "a---b")+" && cg worktree land --strategy direct-to-main"), "deny", "pending slug after an overlapping --")
	cmd := "cg worktree create api--docs && cd " + outside + "--api--docs && cg worktree land --strategy direct-to-main"
	wantDecision(t, gate(t, areas, base, cmd), "deny", "pending slug with --")
	cmd = "cd " + outside + "--api--docs && cg worktree land --strategy pr"
	wantDecision(t, gate(t, areas, base, cmd), "", "pending slug with --, pr")
}
