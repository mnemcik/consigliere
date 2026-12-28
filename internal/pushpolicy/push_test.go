package pushpolicy

import (
	"context"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// TestMain keeps the developer's own git settings out: they decide where a push
// goes.
func TestMain(m *testing.M) {
	for name, value := range map[string]string{"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1"} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	if err := os.Unsetenv("CDPATH"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// pushFixture is a clone of a PR-only repository on the branch feat, with a
// bare origin of its own, so git can say where a push would go.
type pushFixture struct {
	t     *testing.T
	base  string // holds pr, direct and pr2
	pr    string
	areas string
}

func newPushFixture(t *testing.T) *pushFixture {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &pushFixture{t: t, base: base, pr: filepath.Join(base, "pr"), areas: t.TempDir()}
	origin := filepath.Join(base, "org", "pr-repo.git")
	writeArea(t, f.areas, "a.md", "| org/pr-repo | pr |\n| "+filepath.ToSlash(origin)+" | pr |\n| org/pr-two | pr |\n| org/direct-repo | direct |\n")
	f.git(base, "init", "--quiet", "--bare", "--initial-branch=main", origin)
	f.git(base, "init", "--quiet", "--initial-branch=main", f.pr)
	f.commit(f.pr)
	f.git(f.pr, "remote", "add", "origin", filepath.ToSlash(origin))
	f.git(f.pr, "push", "--quiet", "origin", "main")
	f.git(f.pr, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	f.commit(f.pr) // main is ahead of origin, so a push of it shows
	f.git(f.pr, "switch", "--quiet", "-c", "feat")
	f.commit(f.pr)
	f.git(f.pr, "branch", "other")
	f.git(f.pr, "update-ref", "refs/remotes/origin/other", "other")
	f.git(f.pr, "tag", "v1")
	f.git(f.pr, "update-ref", "refs/tags/heads/odd", "other")
	f.git(f.pr, "update-ref", "refs/tags/refs/heads/odd", "other")
	f.git(f.pr, "symbolic-ref", "refs/heads/alias", "refs/heads/main")
	gitRepo(t, filepath.Join(base, "direct"), "org/direct-repo")
	two := gitRepo(t, filepath.Join(base, "pr2"), "org/pr-two")
	knowDefaultBranch(t, two)
	return f
}

func (f *pushFixture) git(dir string, args ...string) string {
	f.t.Helper()
	out, err := gitx.Run(context.Background(), dir, args...)
	if err != nil {
		f.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func (f *pushFixture) commit(dir string) {
	f.t.Helper()
	f.git(dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "commit", "--quiet", "--allow-empty", "-m", "c")
}

// slashed writes a path so that every shell reads it as it is.
func slashed(elem ...string) string { return "'" + filepath.ToSlash(filepath.Join(elem...)) + "'" }

// siblingRe matches `@/x`, which check writes out as the folder x beside pr.
var siblingRe = regexp.MustCompile(`@/([\w/]+)`)

// check compares the decisions on the commands of each answer. They run side by
// side, as each starts several git processes, and are done when it returns.
func (f *pushFixture) check(cwd string, cases map[string][]string) {
	f.t.Helper()
	f.t.Run("check", func(t *testing.T) {
		for want, commands := range cases {
			for part := range slices.Chunk(commands, 10) {
				t.Run("want "+want, func(t *testing.T) {
					t.Parallel()
					for _, c := range part {
						c = siblingRe.ReplaceAllString(c, "'"+strings.ReplaceAll(filepath.ToSlash(f.base), "$", "$$$$")+"/$1'")
						wantDecision(t, gate(t, f.areas, cwd, c), want, c)
					}
				})
			}
		}
	})
}

const heredocCommit = "git add a && git commit -m \"$(cat <<'EOF'\nx\nEOF\n)\" && git push"

func TestPushFromFeatureBranch(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	commit := f.git(f.pr, "rev-parse", "other")
	f.git(f.pr, "update-ref", "refs/remotes/origin/seen", "other")
	f.git(f.pr, "symbolic-ref", "refs/remotes/origin/tagged", "refs/tags/v1")
	f.git(f.pr, "symbolic-ref", "refs/heads/tagged", "refs/tags/v1")
	f.git(f.pr, "tag", commit[:9])
	f.check(f.pr, map[string][]string{
		"allow": {"git push origin " + commit + ":other", "git push origin " + commit[:12] + ":other", "git push origin origin/seen:other", "git push origin 'HEAD~1:other'"},
		"": {
			"git push origin " + commit + ":new", "git push origin " + commit[:9] + ":other", "git push origin nosuch:other",
			"git push origin origin/tagged:other", "git push origin tagged:other", "git push origin heads/tagged:other", "git push origin refs/heads/tagged:other",
		},
		"deny": {"git push origin " + commit + ":main", "command -v cd && git push origin main"},
	})
	f.git(f.pr, "update-ref", "refs/tags/HEAD", "other")
	f.check(f.pr, map[string][]string{
		"": {"git push origin HEAD", "git push origin @", "git push origin HEAD:new", "git push origin @:other"}, "allow": {"git push", "git push origin feat"},
	})
	f.git(f.pr, "update-ref", "-d", "refs/tags/HEAD")
	f.check(f.pr, map[string][]string{
		"allow": {
			"git push", "git push origin", "git push origin feat", "git push -u origin feat", "git push --set-upstream origin feat",
			"git push -u origin HEAD", "git push origin @", "git push origin heads/feat", "git push origin refs/heads/feat",
			"git push origin HEAD:refs/heads/other", "git push origin feat other", "git push origin +feat", `git push origin "feat"`,
			"git push origin HEAD:new", "git push origin :refs/heads/gone",
			"git push --force origin feat", "git push -uf origin feat", "git push --force-with-lease", "git push --force-with-lease origin feat",
			"git push --force-with-lease=feat:abc origin feat", "git push origin --delete other", "git push -d origin other", "git push origin :other",
			"git push -f origin HEAD:other", "git push origin +HEAD:other", "git push -f origin HEAD:refs/heads/gone",
			"git push -o ci.skip origin feat", "git push --push-option=x origin feat", "git push --dry-run origin feat", "git push --no-verify",
			"git push 2>&1", "git push origin feat 2>&1 | tail -5", "git push | head -n 3", "git push 2>&1 | cat", "git push > /dev/null 2>&1",
			"git push origin feat>/dev/null", "git push origin feat>/dev/null 2>&1", "git push origin v1:refs/heads/new", "git push origin other:new",
			"git push;", "git push; echo done", `git push origin feat; echo "exit: $?"`, "git push; echo $?", "git push || echo failed",
			"git push \\\n  origin feat", "git push origin feat\ngit push origin other\n",
			"git add a && git commit -m 'x' && git push", `git add a b && git commit -m "fix: x (y); z" -m "it's" && git push -u origin HEAD`,
			"git add -A\ngit commit -m \"two\nlines\"\ngit push",
			"cd " + slashed(f.pr) + " && git push", "cd .; git push", "cd @/pr && git push -u origin feat",
			`git push origin feat && echo "next: git push origin main"`,
		},
		"deny": {
			"git push origin main", "git push origin HEAD:main", "git push origin feat:refs/heads/main", "git push origin heads/main",
			"git push origin HEAD:heads/main", "git push origin +main", "git push origin +HEAD:main", `git push origin "main"`, "git push origin 'ma'in",
			"git push origin main feat", "git push origin feat main", "git push origin main:main feat", "git push -u origin main",
			"git push --force-with-lease origin main", "git push --signed origin main", "git push origin :main", "git push origin --delete main",
			"git push origin alias", "git push --all", "git push origin --all", "git push --al", "git push --branches", "git push --mirror", "git push --mirr origin",
			"git push origin :", "git push origin +:", "git push origin 'refs/heads/*:refs/heads/*'", "git push origin 'refs/heads/*'",
			"git push upstream main", "git push -- origin main",
			"git -C . push origin main", "git push origin main 2>&1", "git push origin main > /dev/null", "git push origin main 2>&1 | tail -5",
			"git push origin feat && git push origin main", "git push origin feat\ngit push origin main", "git push origin feat || git push origin main",
			"make test && git push origin main", "git push origin \\\nmain", "sudo git push origin main", "timeout 60 git push -u origin main", "git submodule foreach git push origin main",
			"make test 2>&1 | tail -5; git push origin main; make clean", "cd " + slashed(f.pr) + " && make test && git push origin main", "make test; cd @/pr2 && git push origin main",
			"cd " + slashed(f.base, "pr2") + " && git push", "cd @/pr2 && git push origin main", "cd @/missing; git push origin main", "cd @/direct && cd @/pr2 && git push origin main",
			"cd @/direct && git push && cd @/pr2 && git push origin main",
		},
		"": {
			// Another command, or a pipe that does more than pass lines on.
			"git push && gh pr create --fill", "make test && git push", "rm -rf x && git push origin feat", "git switch main && git push",
			"git switch -c x && git push -u origin x", "git push | grep x", "git push | tee x.log", "git push | tail -5 x.log", "git push | tail -f",
			// A plain sh reads the `&` of these as "in the background".
			"git push &>/dev/null", "git push origin feat&>/dev/null", "git push &>>/dev/null",
			"git push origin feat && git add a &>/dev/null touch x",
			"git push > x.log", "echo a | git push", "git push |& cat", "git push && npm publish",
			heredocCommit,
			// Text the shell changes.
			`git push origin "$B"`, "git push origin $B", "git push origin $(cat b)", "git push origin `cat b`", "git push origin fe*", "git push origin {feat,other}",
			"git push origin feat$?", "(git push origin feat)", "git push &", "if true; then git push; fi", "A=b git push", "git push # x", "=git push", "git push origin ~/feat",
			`bash -c "git push"`, "git push origin 'feat", "git push origin fe\x01at", "git push &&", "git push ;;", "git push origin feat\r\n",
			// Targets that aren't clearly another branch.
			"git push origin v1", "git push origin tag v1", "git push origin v1:other", "git push origin tags/v1:other", "git push origin refs/tags/v1:other", "git push origin heads/odd:other", "git push origin refs/heads/odd:other", "git push -f origin v1:other", "git push origin refs/tags/v1", "git push --tags", "git push --follow-tags", "git push origin HEAD:tags/x",
			"git push origin v1:new", "git push origin tags/v1:new", "git push origin refs/tags/v1:new", "git push origin HEAD~1:new", "git push origin 2>/dev/nullx",
			"git push origin 12>/dev/null", "git push origin HEAD:alias", "git push origin MAIN", "git push origin HEAD:Main", "git push origin feat:HEAD", "git push origin refs/for/x", "git push origin HEAD:",
			// A name this clone doesn't know: git may take it for a tag to delete.
			"git push origin new", "git push origin --delete gone", "git push -d origin gone", "git push origin :gone", "git push --delete origin tag gone",
			"git push -d origin feat", "git push -f origin HEAD:gone", "git push origin +HEAD:gone", "git push --force-with-lease origin HEAD:gone", "git push --force-with-leas origin feat",
			"git push origin 0123456789012345678901234567890123456789",
			"git push origin 'refs/heads/f*:refs/heads/f*'", "git push origin HEAD~1", "git push origin '@{u}'", "git push origin ''", "git push origin origin/feat^0",
			// Another remote, unknown options.
			"git push upstream feat", "git push https://example.invalid/x feat", "git push --repo=origin", "git push --repo origin", "git push --receive-pack=x origin feat",
			"git push --forc origin feat", "git push --recurse-submodules=on-demand origin feat", "git push -fo", "git push -o",
			// More than one folder, or one that isn't there.
			"cd . && cd . && git push", "git add a && cd . && git push", "cd missing; git push", "cd . || git push", "cd - && git push", "cd . | git push", "pushd . && git push",
			// Not a push, or not covered.
			`git commit -m "how to git push origin main"`, "git status",
		},
	})
	if got := gate(t, f.areas, f.pr, "git push origin feat other"); !strings.Contains(got, "pushing feature branch feat, other is allowed") {
		t.Errorf("the reason doesn't name the branches: %s", got)
	}
}

func TestPushFromDefaultBranch(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.git(f.pr, "switch", "--quiet", "main")
	if err := os.MkdirAll(filepath.Join(f.base, "direct", "sub", "only"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(f.pr, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.git(f.pr, "config", "remote.pushonly.pushurl", f.git(f.pr, "config", "remote.origin.url"))
	f.check(f.pr, map[string][]string{
		"deny": {
			"git push", "git push origin", "git push -u origin HEAD", "git push origin @", "git push 2>&1 | tail -5", "git push --force-with-lease", "git push;",
			"git add a && git commit -m x && git push", "make test && git push", "git push --tags",
			"git switch -c x && git push", "git switch -c x && git push origin HEAD main", "git worktree add ../wt -b wt && cd @/wt && git push origin main",
			"cd missing && git push", "git worktree add ../wt -b wt && cd @/wt && git push", "make test && git push origin HEAD:main",
			"git add a && git commit -m x && git push origin HEAD", "cd missing; git push",
			"cd missing; git push", "cd @/missing; git push", "cd v1..2; git push", "cd ...; git push",
			"make test && git push ../elsewhere",
			// One word is no branch, whatever it names.
			"git remote add up ../o.git; git push up", "./setup; timeout 9 git push up",
			"git push --recurse-submodules check", "git push -fo ci.skip", "git push --push-opt ci.skip", "make test && git push -o ci.skip x",
			"git push pushonly", "make test && git push pushonly", "git push nosuch",
			// The session's folder, unless the shell certainly left it.
			`cd ""; git push`, `cd "" && make test && git push`,
			`echo "cd @/direct"; make test; git push`,
			"make test && cd @/direct; git push", "make test && cd @/direct\ngit push", "make test && cd @/direct;git push", "make test && cd @/direct && x ||git push",
			`"x"; echo cd @/direct; make test; git push`,
			`cd @/direct | cat; "echo" x; git push`, "make test || cd @/direct; cd sub/only; git push",
			`make test; cd "./direct;x"; git push`, `make test; cd "./direct #x"; git push`,
			"make test || cd @/direct; git push", "cd @/direct | cat; git push", "echo cd @/direct; make test; git push",
			"make test && git push origin ma\\\nin", "make test && git push origin \\\nmain",
		},
		"allow": {"git push origin feat", "git push origin HEAD:feat"},
		"": {
			// Certainly in another folder.
			"make test; cd @/direct && git push", "make test && cd @/direct && x 2>&1 && git push", "make test 2>&1 | tail -5 && cd @/direct && make 2>&1 && git push", "cd @/direct\nmake > x.log; git push",
			// A quoted value that holds the name.
			`make test && git push -o "x main" origin feat`, `make test && git push origin feat --push-option "main x"`, `make test && git push -o title="x main y" origin feat`,
			// A mention in a text.
			`git commit -m "fix: when git push fails"`, "echo git push origin main", "git commit -m x git push", "git add git push",
			"git commit -F - <<EOF\nImprove it.\n\ngit push hangs.\nEOF", `gh issue create --body "run 'git push' then"`, "grep -rn 'a git push x' .", `grep "git push" x`,
			// Another command may go to another branch first.
			"make test && git push origin HEAD", "if git switch -c x; then git push -u origin HEAD; fi", `bash -c "git switch -c x && git push -u origin HEAD"`,
			"git worktree add ../wt -b wt && cd @/wt && make test 2>&1 | tail -5 && git push -u origin HEAD", "git checkout -- go.sum && git push origin @",
			"git switch -c x && git push -u origin HEAD", "git checkout -b x && git add a && git commit -m x && git push -u origin HEAD",
			"git switch feat && git push origin @", "git worktree add ../wt -b wt && cd @/wt && git push -u origin HEAD",
		},
	})
	f.git(f.pr, "symbolic-ref", "HEAD", "refs/heads/alias")
	f.check(f.pr, map[string][]string{"deny": {"git push", "git push origin HEAD"}})
	f.git(f.pr, "switch", "--quiet", "--detach", "feat")
	f.check(f.pr, map[string][]string{
		"":      {"git push", "git push origin HEAD"},
		"deny":  {"git push origin HEAD:main"},
		"allow": {"git push origin HEAD:refs/heads/feat", "git push origin feat"},
	})
	// By a short name, git pushes a detached HEAD only to a branch origin has.
	f.check(f.pr, map[string][]string{"": {"git push origin HEAD:feat"}})
	f.git(f.pr, "update-ref", "refs/remotes/origin/feat", "feat")
	f.check(f.pr, map[string][]string{"allow": {"git push origin HEAD:feat"}})
}

func TestPushSettings(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.git(f.pr, "config", "branch.feat.remote", "origin")
	f.git(f.pr, "config", "branch.feat.merge", "refs/heads/main")
	for _, tc := range []struct {
		key, value string
		cases      map[string][]string
	}{
		{"push.default", "simple", map[string][]string{"allow": {"git push", "git push origin feat"}}},
		{"push.default", "current", map[string][]string{"allow": {"git push", "git push origin feat"}}},
		{"push.default", "upstream", map[string][]string{
			"deny":  {"git push", "git push origin", "git push origin feat", "git push origin heads/feat"},
			"allow": {"git push origin HEAD", "git push origin feat:feat", "git push origin other", "git push -d origin other"},
		}},
		{"push.default", "matching", map[string][]string{"deny": {"git push"}, "allow": {"git push origin feat"}}},
		{"push.default", "nothing", map[string][]string{"": {"git push"}, "allow": {"git push origin feat"}}},
		{"remote.pushDefault", "fork", map[string][]string{"": {"git push"}, "allow": {"git push origin feat"}}},
		{"branch.feat.pushRemote", "fork", map[string][]string{"": {"git push"}}},
		{"branch.feat.remote", ".", map[string][]string{"": {"git push"}}},
		{"remote.origin.push", "feat:main", map[string][]string{"": {"git push", "git push origin feat"}, "deny": {"git push origin main"}}},
		{"remote.origin.mirror", "true", map[string][]string{"deny": {"git push"}}},
		{"remote.origin.pushurl", "https://example.invalid/org/x", map[string][]string{"": {"git push", "git push origin feat"}, "deny": {"git push origin main"}}},
		{"push.followTags", "true", map[string][]string{"": {"git push"}}},
		{"push.followTags", "false", map[string][]string{"allow": {"git push"}}},
		// Whether there are submodules isn't checked.
		{"submodule.recurse", "true", map[string][]string{"": {"git push"}, "deny": {"git push origin main"}}},
		{"submodule.recurse", "false", map[string][]string{"allow": {"git push"}}},
		{"push.recurseSubmodules", "on-demand", map[string][]string{"": {"git push", "git push origin feat"}}},
		{"push.recurseSubmodules", "only", map[string][]string{"": {"git push"}}},
		{"push.recurseSubmodules", "check", map[string][]string{"allow": {"git push"}}},
	} {
		old, _ := gitx.Run(context.Background(), f.pr, "config", tc.key)
		f.git(f.pr, "config", tc.key, tc.value)
		t.Log(tc.key, tc.value)
		f.check(f.pr, tc.cases)
		if old == "" {
			f.git(f.pr, "config", "--unset", tc.key)
		} else {
			f.git(f.pr, "config", tc.key, old)
		}
	}
}

// A clone that doesn't know the default branch of origin.
func TestPushUnknownDefaultBranch(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.git(f.pr, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	f.check(f.pr, map[string][]string{
		"":     {"git push", "git push origin feat", "git push origin master"},
		"deny": {"git push origin main"},
	})
}

func TestPushDirectRepository(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	direct := filepath.Join(f.base, "direct")
	f.git(direct, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "--quiet", "--allow-empty", "-m", "x")
	f.git(direct, "branch", "feat")
	f.git(direct, "tag", "v1")
	f.git(direct, "remote", "add", "upstream", "https://example.invalid/org/pr-repo.git")
	f.check(direct, map[string][]string{
		"allow": {
			"git push", "git push origin", "git push origin main", "git push -u origin HEAD", "git push origin HEAD:main", "git push origin feat main", "git push --force origin main",
			"git push origin main 2>&1 | tail -5", "git push; echo $?", "git add a && git commit -m x && git push", "git commit -C HEAD && git push",
			"cd . && git push", `cd @/direct; git push origin main`, `git commit -m "no cd here: git -C x push" && git push`,
		},
		"deny": {
			"git push && cd @/pr && git push origin main", "git push; cd @/pr2 && git push", "cd @/pr && git push origin main",
			"c\\\nd @/pr && make test; git push origin main",
		},
		"": {
			// Another command, or text cg can't read.
			"make test && git push", heredocCommit, "git push | tee x.log", "git push > x.log", "git push origin $B", "cd . && make test && git push origin main",
			"git remote set-url origin ../org/pr-repo.git; git push origin main", "git config remote.origin.url ../pr; git push",
			// Another folder.
			"git push && git -C ../pr push origin main", "cd . && git push && cd @/pr && git push", "pushd ../pr && git push", "git --git-dir=../pr/.git fetch && git push",
			"GIT_DIR=../pr/.git git push origin main", "env -C ../pr git push origin main", "sudo -D ../pr git push origin main", `git push && bash -c "git -C ../pr push origin main"`,
			`find ../pr/a -execdir git push origin main \;`, "git submodule foreach git push origin main", `env "-S-C ../pr git push origin main"`,
			"GIT_\\\nDIR=../pr/.git git push origin main", "cd missing && git push",
			`cd "$ROOT/../pr" && git push origin main`, "cd . & git push", "cd . || git push", "cd - && git push", "cd; git push",
			// Not a branch of origin.
			"git push upstream main", "git push ../pr main", "git push https://example.invalid/org/pr-repo.git main", "git push --repo=../pr", "git push --receive-pack=x origin main",
			"git push origin v1", "git push --tags", "git push --mirror", "git push --all", "git push --all ../pr", "git push origin :", "git push origin HEAD:", "git push --unknown origin main",
		},
	})
	f.check(f.pr, map[string][]string{
		"allow": {"cd @/direct && git push origin main", "cd " + slashed(direct) + " && git push"},
		"deny":  {"git push origin main; cd @/direct && git push"},
		"":      {"cd @/direct && make test && git push", "make test; cd @/direct && git push", "cd ../direct && git push"},
	})
	for _, tc := range [][2]string{
		{"remote.origin.pushurl", "https://example.invalid/org/pr-repo.git"}, {"remote.pushDefault", "upstream"},
		{"submodule.recurse", "true"}, {"push.recurseSubmodules", "on-demand"},
		{"url.https://example.invalid/org/pr-repo.git.pushInsteadOf", f.git(direct, "config", "remote.origin.url")},
	} {
		f.git(direct, "config", tc[0], tc[1])
		f.check(direct, map[string][]string{"": {"git push"}})
		f.git(direct, "config", "--unset", tc[0])
	}
	f.check(direct, map[string][]string{"allow": {"git push"}})
}

// A relative folder starts from a path that can itself hold `..`.
func TestPushStartsBehindParent(t *testing.T) {
	f := newPushFixture(t)
	if err := os.Mkdir(filepath.Join(f.pr, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	relative := []string{"cd sub && git push", "cd ./sub; git push", "cd . && git push"}
	refused := []string{"cd sub && git push origin main", "make test; cd ./sub; git push origin main"}
	odd := map[string][]string{
		"":      append(slices.Clone(relative), refused...),
		"allow": {"git push", "cd @/pr && git push"},
		"deny":  {"git push origin main", "cd @/pr2 && git push"},
	}
	behind := f.pr + string(filepath.Separator) + "sub" + string(filepath.Separator) + ".."
	f.check(behind, odd)
	t.Setenv("PWD", behind)
	f.check(f.pr, odd)
	t.Setenv("PWD", f.pr)
	f.check(f.pr, map[string][]string{"allow": relative, "deny": refused})
}

// With CDPATH, the shell may enter another folder than the one here, so cg
// reads no relative folder but `./…`.
func TestPushSearchedFolder(t *testing.T) {
	f := newPushFixture(t)
	for _, dir := range []string{filepath.Join(f.base, "there"), filepath.Join(f.pr, "sub")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitRepo(t, filepath.Join(f.base, "there", "sub"), "org/pr-two") // on main
	relative := []string{"cd sub && git push", "cd sub && git push origin HEAD", "cd 'sub'; git push"}
	f.check(f.pr, map[string][]string{"allow": relative, "deny": {"cd sub && git push origin main"}})
	for _, list := range []string{filepath.Join(f.base, "there"), "..", ":" + f.base} {
		t.Setenv("CDPATH", list)
		f.check(f.pr, map[string][]string{
			"allow": {"cd ./sub && git push", "cd @/pr/sub && git push", "git push"},
			"":      append([]string{"cd sub && git push origin main", "cd sub && make test && git push origin main", "make test; cd sub; git push origin main", `cd "" && git push origin main`}, relative...),
			"deny":  {"cd ./sub && git push origin main", "cd @/pr2 && git push", "make test && git push origin main"},
		})
	}
	t.Setenv("CDPATH", "") // as if it weren't set
	f.check(f.pr, map[string][]string{"allow": relative})
}

// A command that cg can't read in full gets no answer, also when it pushes to
// the default branch.
func TestPushUnreadable(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	commands := []string{
		heredocCommit, "git push origin main | grep x", "x | git push origin main", "make test | tee x.log; git push origin main", "git push origin main &", "make test & git push origin main",
		"(git push origin main)", "{ git push origin main; }", "echo `git push origin main`", `X="$(date)" git push origin main`, "A=b git push origin main", "git push -o $X origin main",
		"git push origin main > x.log", "git push origin main &>/dev/null", "cat <<EOF\nx\nEOF\ngit push origin main", "make test # x\ngit push origin main", "! git push origin main",
		"if true; then git push origin main; fi", "for i in a b; do git push origin main; done", "while x\ndo\ngit push origin main\ndone", "time git push origin main",
		`bash -c "git push origin main"`, `eval "git push origin main"`,
		// Only `cd` and `cd <folder>` are read.
		"cd -P . && git push origin main", "cd -L .; git push origin main", "cd -- .; git push origin main", "cd -; git push origin main", "cd -1; git push origin main", "cd +1; git push origin main",
		"cd . .; git push origin main", "cd $?; git push origin main", "make test && cd -P .; git push origin main", "git push origin main; cd -", "pushd .; git push origin main", "pushd; git push origin main",
		// Shells can differ in where `..` leads.
		"cd ..; git push origin main", "cd ../pr && git push origin main", "cd ../pr && git push", "cd '../pr' && make test && git push origin main", "cd ./../pr && git push origin main",
		"cd sub/..; git push origin main", "cd " + filepath.ToSlash(f.base) + "/pr2/../pr && git push origin main", "make test; cd ..; git push origin main", "git push origin main && cd ..",
		"pushd ../direct; popd; git push origin main", "command cd .; git push origin main", "command -p cd .; git push origin main", "builtin cd .; git push origin main", "builtin pushd .; git push origin main",
	}
	for _, branch := range []string{"feat", "main"} {
		f.git(f.pr, "switch", "--quiet", branch)
		for _, c := range commands {
			for _, dir := range []string{f.pr, filepath.Join(f.base, "direct")} {
				if got := gate(t, f.areas, dir, c); got != "" {
					t.Errorf("on %s: %q gets %s", branch, c, got)
				}
			}
		}
	}
}

// A folder that zsh takes for one it was in before, and one the shell can't
// enter.
func TestPushOddFolders(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.git(f.pr, "switch", "--quiet", "main")
	gitRepo(t, filepath.Join(f.pr, "+1"), "org/direct-repo")
	f.check(f.pr, map[string][]string{"allow": {"cd ./+1; git push"}, "": {"cd +1; git push", "cd +1; git push origin feat"}})
	locked := filepath.Join(f.pr, "locked")
	if err := os.Mkdir(locked, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(locked, "x", "y")); os.IsPermission(err) { // not on Windows, or as root
		f.check(f.pr, map[string][]string{"deny": {"cd locked; git push", "cd locked; git push origin main"}})
	}
}

// A default branch whose own name starts with `heads/`, or that differs from a
// target only in how an accent is written.
func TestPushOddDefaultBranch(t *testing.T) {
	t.Parallel()
	for def, cases := range map[string]map[string][]string{
		"heads/dev": {
			"deny":  {"git push origin HEAD:heads/dev", "git push origin heads/dev", "git push origin HEAD:refs/heads/heads/dev", "git push origin :heads/dev", "make test && git push origin feat:heads/dev"},
			"":      {"git push origin HEAD:heads/Dev"},
			"allow": {"git push origin feat", "git push origin HEAD:refs/heads/dev"},
		},
		"refs/heads/dev": {
			"deny": {"git push origin HEAD:refs/heads/dev", "git push origin HEAD:heads/refs/heads/dev", "git push origin refs/heads/dev", "git push origin HEAD:dev", "git push origin HEAD:heads/dev", "make test && git push origin feat:dev"},
			"":     {"git push origin HEAD:refs/heads/Dev", "git push origin HEAD:Dev", "git push origin feat", "git push"},
		},
		"caf\u00e9": {"deny": {"git push origin HEAD:caf\u00e9"}, "": {"git push origin HEAD:cafe\u0301", "git push origin HEAD:CAF\u00c9"}, "allow": {"git push origin HEAD:cafe"}},
	} {
		f := newPushFixture(t)
		f.git(f.pr, "update-ref", "refs/remotes/origin/"+def, "main")
		f.git(f.pr, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/"+def)
		f.check(f.pr, cases)
	}
}

// Each push is followed from every folder the shell may be in. Where cg can't
// tell, it takes a folder too many: after a `cd` that fails or is in a pipe.
// The order counts too: with many folders or names, cg asks about the first ones
// only, so another order can lose a refusal.
func TestPushPlaces(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	for _, d := range []string{"a/b", "b"} {
		if err := os.MkdirAll(filepath.Join(base, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for command, want := range map[string][]string{
		"cd a; git push":                                             {"a"},
		"cd a && git push":                                           {"a"},
		"cd a || git push":                                           nil,
		"cd x; git push":                                             {"."},
		"cd x || git push":                                           {"."},
		"make && cd a; git push":                                     {"a", "."},
		"make && cd a && git push":                                   {"a"},
		"make && cd a || git push":                                   {"."},
		"make || cd a; git push":                                     {".", "a"},
		"make || cd a && git push":                                   {".", "a"},
		"make || cd a || git push":                                   nil,
		"make && cd a; git -C b push":                                {"a/b", "b"},
		"make && cd a; make && cd b && git push":                     {"a/b", "b"},
		"make && cd a; cd " + slashed(base) + " && git push":         {"."},
		"make && cd a; make || cd " + slashed(base) + "; git push":   {"a", "."},
		"make && cd a; make || cd " + slashed(base) + " && git push": {"a", "."},
		"make && cd a; make && cd " + slashed(base) + " || git push": {"a", "."},
		// A folder reached in two ways, and one the shell skips a command in.
		"make && cd . && git push":                                     {"."},
		"make && cd a; make && cd " + slashed(base) + "/a || git push": {"a", "."},
		"make && cd a && echo || git push":                             {"a", "."},
		"make && cd a || echo && git push":                             {"a", "."},
		"cd a | cat; git push":                                         {"a", "."},
		"make && cd a && echo && git push":                             {"a"},
		"make || cd a || echo || git push":                             nil,
		"make && cd a; make && cd b; make; git push":                   {"a/b", "a", "b", "."},
		"cd x && git push":                                             {"."},
	} {
		pushes, ok := placePushes(&GateInput{Command: command, SessionCWD: base})
		var got []string
		for _, p := range pushes {
			rel, err := filepath.Rel(base, p.dir)
			if err != nil {
				t.Fatal(err)
			}
			if rel = filepath.ToSlash(rel); !slices.Contains(got, rel) {
				got = append(got, rel)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s (read: %v): pushes from %q, want %q", command, ok, got, want)
		}
	}
}

// The hook has a time limit, so a long command must not cost much more.
func TestPushLongCommand(t *testing.T) {
	f := newPushFixture(t)
	// `~/` keeps the text short: it is searched as a whole, and with the
	// folder's full path that alone took most of the limit on Windows.
	t.Setenv("HOME", f.pr)
	var folders strings.Builder // named with `-C`: some are there, some aren't
	for i := range 10000 {
		name := "f" + strconv.Itoa(i)
		if i%100 == 0 {
			f.pushFolder(name)
		}
		folders.WriteString("git -C " + name + " push origin feat; ")
	}
	nested := "x " + strings.Repeat("git -C ", 50000) + "git push origin main"
	followed := "make x; " + strings.Repeat("cd sub; cd ~/; ", 20000) + "git push origin main"
	// Many folders the shell may be in, as each `cd` may be skipped, and many
	// missing ones from each.
	f.pushFolder(strings.Repeat("d/", maxPushFolders-4))
	missing := strings.Repeat("make x && cd d; ", maxPushFolders-4)
	starts := map[string]bool{}
	pushes, _ := placePushes(&GateInput{Command: missing + "git push", SessionCWD: f.pr})
	for _, p := range pushes {
		starts[p.dir] = true
	}
	if len(starts) != maxPushFolders-3 {
		t.Fatalf("the command with missing folders starts from %d folders, want %d", len(starts), maxPushFolders-3)
	}
	for i := range 10000 {
		missing += "git -C n" + strconv.Itoa(i) + " push; "
	}
	missing += "git push origin main"
	for _, text := range []string{
		missing,
		strings.Repeat("cd . x"+strings.Repeat("y", 1500)+" git push z ", 64), followed,
		"git push origin " + strings.Repeat("1", 200000), "make x; " + strings.Repeat("git push origin feat; ", 10000), strings.Repeat("make x || cd "+slashed(f.base, "direct")+"; make x && cd "+slashed(f.pr)+"; git push origin feat; ", 2000),
		folders.String() + "git push origin main", nested,
	} {
		start := time.Now()
		got := gate(t, f.areas, f.pr, text)
		d := time.Since(start)
		t.Logf("%.20s…: %v", text, d)
		limit := 10 * time.Second // leaves room for a slow CI machine
		if text == missing {
			limit = 7 * time.Second // so that cg can't look for every folder
		}
		if d > limit {
			t.Errorf("%.20s…: %v", text, d)
		}
		if text == followed || text == nested || text == missing || text == folders.String()+"git push origin main" {
			wantDecision(t, got, "deny", text[:20]) // so cg read it to the end
		}
	}
}

func TestPushHomeFolder(t *testing.T) {
	f := newPushFixture(t)
	t.Setenv("HOME", f.base)
	t.Setenv("USERPROFILE", t.TempDir()) // Git Bash goes by HOME
	f.check(t.TempDir(), map[string][]string{
		"deny":  {"cd ~/pr2; cd '~/direct'; git push", "cd ~/pr2; cd \\~/direct; git push", "cd ~/pr && make test && git push origin main", "cd ~/pr2 && make test && git push", "cd ~//pr2 && git push"},
		"allow": {"cd ~/pr && git push"},
		"":      {"cd ~/pr/../pr2 && git push", "cd ~/pr2/.. && git push origin main", "cd ~/../x; git push origin main"},
	})
	f.check(f.pr, map[string][]string{"": {"cd; git push origin main"}, "deny": {"cd ~/missing; git push origin main"}})
	// Shells differ in where such a home folder is.
	t.Setenv("HOME", filepath.ToSlash(f.base)+"/pr/..")
	f.check(f.pr, map[string][]string{
		"":     {"cd ~/pr && git push", "cd ~/pr2 && git push", "cd; git push origin main", "cd ~/ ; git push origin main"},
		"deny": {"cd @/pr2 && git push"},
	})
}

// TestPushAgreesWithGit asks git where each push goes. The check never allows
// one that reaches the default branch, or anything that is no branch.
func TestPushAgreesWithGit(t *testing.T) {
	t.Parallel()
	args := []string{
		"", "origin", "origin HEAD", "origin @", "origin feat", "origin heads/feat", "origin refs/heads/feat", "origin main", "origin heads/main", "origin +main",
		"origin HEAD:main", "origin feat:heads/main", "origin feat other", "origin +feat", "origin +heads/feat", "origin +HEAD", "origin main feat", "origin other:feat", "origin alias", "origin v1", "origin tag v1", "origin :",
		"origin refs/heads/*", "origin refs/heads/*:refs/heads/*", "--al origin", "--mirr origin", "--branches origin", "--tags", "--force-with-lease origin main",
		"--delete origin main", "origin --all", "origin HEAD:HEAD", "-uf origin feat", "origin v1:new", "origin tags/v1:new", "origin v1:refs/heads/new", "origin new", "origin main:other",
	}
	for _, setting := range []string{"simple", "upstream", "matching", "current"} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()
			f := newPushFixture(t)
			f.git(f.pr, "config", "push.default", setting)
			if setting != "simple" { // where git refuses a plain push to another name
				f.git(f.pr, "config", "branch.feat.remote", "origin")
				f.git(f.pr, "config", "branch.feat.merge", "refs/heads/main")
			}
			allowed, reached := 0, 0
			for _, a := range args {
				words := strings.Fields(a)
				toDefault, toOther, out := f.gitTargets(words)
				command := "git push"
				for _, w := range words {
					command += " '" + w + "'"
				}
				got := gate(t, f.areas, f.pr, command)
				// The same push from another folder.
				if there := gate(t, f.areas, f.base, strings.Replace(command, "git push", "git -C "+slashed(f.pr)+" push", 1)); there != got {
					t.Errorf("%s gets %q, and with -C %q", command, got, there)
				}
				if strings.Contains(got, `"allow"`) {
					allowed++
					if toDefault || toOther {
						t.Errorf("%s is allowed, git says:\n%s", command, out)
					}
				}
				if toDefault {
					reached++
					wantDecision(t, got, "deny", command)
				}
			}
			if allowed < 3 || reached < 5 {
				t.Errorf("only %d pushes allowed and %d to the default branch: the comparison shows little", allowed, reached)
			}
		})
	}
}

// gitTargets asks git where a push goes: to the default branch, or to
// something that is no branch.
func (f *pushFixture) gitTargets(args []string) (toDefault, toOther bool, out string) {
	// git exits 1 when it can't push; what it lists counts anyway.
	raw, _ := gitx.RunRaw(context.Background(), f.pr, slices.Concat([]string{"push", "--dry-run", "--porcelain"}, args)...)
	for _, line := range strings.Split(string(raw), "\n") {
		if fields := strings.Split(strings.TrimRight(line, "\r"), "\t"); len(fields) == 3 {
			to := fields[1][strings.LastIndex(fields[1], ":")+1:]
			toDefault = toDefault || to == "refs/heads/main"
			toOther = toOther || !strings.HasPrefix(to, "refs/heads/")
		}
	}
	return toDefault, toOther, string(raw)
}

// A folder reached through a link is the one it leads to.
func TestPushFolderBehindLink(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	for name, to := range map[string]string{"feat": f.pr, "main": filepath.Join(f.base, "pr2")} {
		if err := os.Symlink(to, filepath.Join(f.base, name)); err != nil {
			t.Skipf("no links here: %v", err)
		}
	}
	f.check(f.base, map[string][]string{
		"allow": {"cd feat && git push", "cd @/feat && git push"},
		"deny":  {"cd main && git push", "cd @/main && git push", "make test; cd main; git push"},
	})
}

// The hook has a time limit: a push of many branches still names the default
// branch in time, and asks git about a few names only.
func TestPushManyBranches(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	var many strings.Builder
	for i := range 3000 {
		many.WriteString(" HEAD:x" + strconv.Itoa(i))
	}
	f.check(f.pr, map[string][]string{
		"":     {"git push origin" + many.String()},
		"deny": {"git push origin" + many.String() + " main", "make test && git push origin" + many.String() + " main"},
	})
	// More folders than git is asked about in full.
	var folders strings.Builder
	for i := range maxPushRepos + 1 {
		dir := "sub" + strconv.Itoa(i)
		if err := os.Mkdir(filepath.Join(f.pr, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		folders.WriteString("cd " + slashed(f.pr, dir) + "; git push origin feat; ")
	}
	f.check(f.pr, map[string][]string{
		"":     {folders.String() + "git push origin feat"},
		"deny": {folders.String() + "git push origin main"},
	})
	repo := newPushRepos(f.areas, &GateInput{}).at(context.Background(), f.pr)
	repo.judge(context.Background(), strings.Fields("origin"+many.String()))
	if len(repo.aliases) > maxPushNames {
		t.Errorf("git was asked about %d names, want at most %d", len(repo.aliases), maxPushNames)
	}
	// The cap counts over all folders, for sources and branches of origin too.
	all := newPushRepos(f.areas, &GateInput{})
	names, sources, atOrigin := 0, 0, 0
	for i := range 3 {
		repo := all.at(context.Background(), filepath.Join(f.pr, "sub"+strconv.Itoa(i)))
		for j := range maxPushNames - 1 {
			name := "s" + strconv.Itoa(i) + "x" + strconv.Itoa(j)
			repo.leadsTo(context.Background(), name)
			repo.mayBeTag(context.Background(), name)
			repo.atOrigin(context.Background(), name)
		}
		names, sources, atOrigin = names+len(repo.aliases), sources+len(repo.tags), atOrigin+len(repo.origin)
	}
	if names != maxPushNames || sources != maxPushNames || atOrigin != maxPushNames {
		t.Errorf("git was asked about %d names, %d sources and %d branches of origin, want %d each", names, sources, atOrigin, maxPushNames)
	}
	// A command that goes through more folders than cg follows.
	chain := func(n int) string { return "make x; " + strings.Repeat("cd deep; ", n) + "git push origin main" }
	if err := os.MkdirAll(filepath.Join(f.pr, strings.Repeat("deep/", maxPushFolders+1)), 0o755); err != nil {
		t.Fatal(err)
	}
	f.check(f.pr, map[string][]string{"deny": {chain(5)}, "": {chain(maxPushFolders + 1)}})
}

// An origin that only a file of older gits describes.
func TestPushOlderSettings(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	url := f.git(f.pr, "config", "remote.origin.url")
	f.git(f.pr, "config", "--remove-section", "remote.origin")
	if err := os.MkdirAll(filepath.Join(f.pr, ".git", "remotes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.pr, ".git", "remotes", "origin"), []byte("URL: "+url+"\nPush: feat:main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.check(f.pr, map[string][]string{"": {"git push", "git push origin feat"}})
}

// The hook has a time limit: a long word takes no longer than its length.
func TestReadCommandsLongWord(t *testing.T) {
	const size = 1 << 20
	command := "git commit -m '" + strings.Repeat("a", size) + "' && git push"
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	cmds, ok := readCommands(command)
	runtime.ReadMemStats(&after)
	if !ok || len(cmds) != 2 || len(cmds[0].words[3].text) != size {
		t.Fatalf("not read: %v, %d commands", ok, len(cmds))
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 64*size {
		t.Errorf("read with %d MB of memory", used>>20)
	}
}

func TestDrivePath(t *testing.T) {
	for p, want := range map[string]string{
		"/c": "c:/", "/c/": "c:/", "/C/x y": "C:/x y", "/tmp": "/tmp", "/": "/", "": "", "c/x": "c/x", "/1/x": "/1/x", "//c/x": "//c/x", "C:/x": "C:/x",
	} {
		if got := drivePath(p); got != want {
			t.Errorf("drivePath(%q) = %q, want %q", p, got, want)
		}
	}
}

// On Windows the shell writes `/c/x` for `C:/x`.
func TestPushShellPath(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("only Git Bash on Windows writes drives this way")
	}
	f := newPushFixture(t)
	posix := func(p string) string { return "/" + strings.ToLower(p[:1]) + filepath.ToSlash(p[2:]) }
	f.check(filepath.Join(f.base, "direct"), map[string][]string{
		"allow": {"cd '" + posix(f.pr) + "' && git push"},
		"deny":  {"cd '" + posix(f.pr) + "' && make test && git push origin main"},
	})
	f.check(filepath.Join(f.base, "pr2"), map[string][]string{"deny": {"cd ~/'" + slashed(f.base, "direct") + "'; git push", "cd ~/" + strings.ToUpper(f.base[:1]) + ":/; git push"}})
	f.check(filepath.Join(f.base, "pr2"), map[string][]string{"": {"cd /tmp && git push", "cd /tmp && make test && git push"}, "deny": {"cd /tmp; git push"}})
}

func allNamed(cmds []shellCommand, name string) bool {
	return !slices.ContainsFunc(cmds, func(c shellCommand) bool { return c.words[0].text != name || c.after == "|" })
}

// What the reader accepts, every shell must read the same way, and run nothing
// in it.
func TestReadCommandsAsShells(t *testing.T) {
	t.Parallel()
	pieces := []string{
		"$?", "$?", `"$?"`, `"$?`, `"`, "'", " ", " ", "[", "]", "[path[", "]]", ":", ":h", ":F:", `\$(echo RAN >&2; echo 1)`, "\\`echo RAN >&2\\`", `\`, "\\\n", "\n",
		"a", "1", "=", "~", "~/", "!", "#", "^", "*", "?", "{a,b}", "(", ")", "%", "@", "+", "-", ",", ".", "/", "é", "$", `\"`, `\$`, "$$", "${?}", "<", ">", "\t",
	}
	pieces = append(pieces, `""`, "''", `""=`, "''=", `""~/`, ">/dev/null", "2>/dev/null", " 2>&1", ">&2", "; p ", " && p ", "\np ", "\r", "\u00a0", "\u2028")
	for c := ' '; c <= '~'; c++ { // no character is left out
		pieces = append(pieces, string(c))
	}
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the same words in every run
	texts := []string{
		`"$?[path[\$(echo RAN >&2; echo 1)]]"`, `"$?:F:path[\$(echo RAN >&2; echo 1)]:h"`, `$?"[path[\$(echo RAN >&2; echo 1)]]"`, `"$?""[path[\$(echo RAN >&2; echo 1)]]"`,
		"\"$?\\\n[path[\\$(echo RAN >&2; echo 1)]]\"", "\"$?\"\\\n\"[path[\\$(echo RAN >&2; echo 1)]]\"", "$?'[path[$(echo RAN >&2; echo 1)]]'",
		`""=git`, "''=git", `""''=git`, "\"\"\\\n=git",
	}
	for _, s := range texts {
		if cmds, ok := readCommands("p " + s); ok {
			t.Errorf("readCommands(%q) = %v, want it refused", s, cmds)
		}
	}
	texts = []string{`""a=b`, `"exit $?"`, "$?", `"$? [path[\$(echo RAN >&2; echo 1)]]"`, `"$?" "[a"`, `a"$?"`}
	for _, s := range texts {
		if _, ok := readCommands("p " + s); !ok {
			t.Errorf("readCommands(%q) is refused, want it read", s)
		}
	}
	for tries := 0; len(texts) < 300 && tries < 200000; tries++ {
		var s strings.Builder
		for range 1 + random.IntN(7) {
			s.WriteString(pieces[random.IntN(len(pieces))])
		}
		if cmds, ok := readCommands("p " + s.String()); ok && allNamed(cmds, "p") && strings.ContainsAny(s.String(), "$[:\\~\"") {
			texts = append(texts, s.String())
		}
	}
	for _, shell := range []string{"bash", "dash", "zsh"} {
		path, err := exec.LookPath(shell)
		if err != nil || runtime.GOOS == "windows" {
			t.Logf("no %s here", shell)
			continue
		}
		for _, s := range texts {
			cmds, _ := readCommands("p " + s)
			want := ""
			for _, c := range cmds {
				for _, w := range c.words[1:] {
					if w.home {
						w.text = "/h" + strings.TrimPrefix(w.text, "~")
					}
					if w.status {
						w.text = strings.ReplaceAll(w.text, "$?", "0")
					}
					want += "<" + w.text + ">"
				}
				want += "."
			}
			if strings.Contains(s, `\$?`) || strings.Contains(s, "'") && strings.Contains(s, "$?") {
				continue // the word keeps a `$?` that is text
			}
			cmd := exec.CommandContext(t.Context(), path, "-c", "exec 3>&1; p() { [ $# = 0 ] || printf '<%s>' \"$@\" >&3; printf . >&3; }\np "+s) //nolint:gosec // the test's own words
			cmd.Env = []string{"HOME=/h", "PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8", "ZDOTDIR=/nonexistent"}
			var out, errs strings.Builder
			cmd.Stdout, cmd.Stderr = &out, &errs
			if err := cmd.Run(); err != nil || out.String() != want || errs.Len() > 0 {
				t.Errorf("%s reads %q as %q, want %q (%v, %s)", shell, s, out.String(), want, err, errs.String())
			}
		}
	}
}

func TestReadCommands(t *testing.T) {
	cmds, ok := readCommands("a 'b c' \"d \\\" \\n\"e\\ f 2>&1 && g ''\n\nh | i;")
	got := make([]string, 0, len(cmds))
	for _, c := range cmds {
		got = append(got, c.after+"["+strings.Join(wordTexts(c.words), "|")+"]")
	}
	if want := []string{`[a|b c|d " \ne f]`, "&&[g|]", "\n[h]", "|[i]"}; !ok || !slices.Equal(got, want) {
		t.Errorf("readCommands = %q, %v, want %q", got, ok, want)
	}
	long := ">" + strings.Repeat(" ", maxRedirect-10) + "/dev/null"
	for _, s := range []string{
		"a $b", "a `b`", "a \"$b\"", "a > b", "a < b", "a & b", "a |& b", "a (b)", "a {b}", "a [b]", "a !b", "a #b", "a ^b", "a 'b", `a "b`, `a \`,
		"a &&", "&& a", "a ; ; b", "a | | b", "a 2>/dev/nullx", "a \x00", "a <<EOF\nEOF", "a &>/dev/null", "a &>>/dev/null", "a&>/dev/null", "a " + long + "x", "a ~b", "a ~",
	} {
		if cmds, ok := readCommands(s); ok {
			t.Errorf("readCommands(%q) = %v, want it refused", s, cmds)
		}
	}
}
