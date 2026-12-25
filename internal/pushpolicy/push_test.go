package pushpolicy

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	writeArea(t, f.areas, "a.md", "| org/pr-repo | pr |\n| org/pr-two | pr |\n| org/direct-repo | direct |\n")
	origin := filepath.Join(base, "org", "pr-repo.git")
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
	f.git(f.pr, "tag", "v1")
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

func (f *pushFixture) check(cwd string, cases map[string][]string) {
	f.t.Helper()
	for want, commands := range cases {
		for _, c := range commands {
			wantDecision(f.t, gate(f.t, f.areas, cwd, c), want, c)
		}
	}
}

const heredocCommit = "git add a && git commit -m \"$(cat <<'EOF'\nx\nEOF\n)\" && git push"

func TestPushFromFeatureBranch(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	for want, commands := range map[string][]string{
		"allow": {
			"git push", "git push origin", "git push origin feat", "git push -u origin feat", "git push --set-upstream origin feat",
			"git push -u origin HEAD", "git push origin @", "git push origin heads/feat", "git push origin refs/heads/feat",
			"git push origin HEAD:refs/heads/other", "git push origin feat other", "git push origin +feat", `git push origin "feat"`,
			"git push origin new", "git push origin HEAD:new",
			"git push --force origin feat", "git push -uf origin feat", "git push --force-with-lease", "git push --force-with-lease origin feat",
			"git push --force-with-lease=feat:abc origin feat", "git push origin --delete other", "git push -d origin other", "git push origin :other",
			"git push -o ci.skip origin feat", "git push --push-option=x origin feat", "git push --dry-run origin feat", "git push --no-verify",
			"git push 2>&1", "git push origin feat 2>&1 | tail -5", "git push | head -n 3", "git push 2>&1 | cat", "git push > /dev/null 2>&1", "git push &>/dev/null",
			"git push;", "git push; echo done", `git push origin feat; echo "exit: $?"`, "git push; echo $?", "git push || echo failed",
			"git push \\\n  origin feat", "git push origin feat\ngit push origin other\n",
			"git add a && git commit -m 'x' && git push", `git add a b && git commit -m "fix: x (y); z" -m "it's" && git push -u origin HEAD`,
			"git add -A\ngit commit -m \"two\nlines\"\ngit push",
			"cd " + slashed(f.pr) + " && git push", "cd .; git push", "cd ../pr && git push -u origin feat",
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
			"git push origin main 2>&1", "git push origin main > /dev/null", "git push origin main 2>&1 | tail -5", "git push origin main | grep x",
			"(git push origin main)", "{ git push origin main; }", "git push origin main &", "git push origin main>x.log", "git push origin main > x.log", "git push > x origin main",
			"git push origin feat && git push origin main", "git push origin feat\ngit push origin main", "git push origin feat || git push origin main",
			"make test && git push origin main", `X="$(date)" git push origin main`, "if true; then git push origin main; fi", "git push -o $X origin main",
			`bash -c "git push origin main"`, "bash -c 'git push origin main && echo x'", "echo `git push origin main`", "git push origin \\\nmain",
			"cd " + slashed(f.base, "pr2") + " && git push", "cd ../pr2 && git push origin main", "cd ../missing; git push origin main",
			"cd ../direct && git push && cd ../pr2 && git push origin main",
		},
		"": {
			// Another command, or a pipe that does more than pass lines on.
			"git push && gh pr create --fill", "make test && git push", "rm -rf x && git push origin feat", "git switch main && git push",
			"git switch -c x && git push -u origin x", "git push | grep x", "git push | tee x.log", "git push | tail -5 x.log", "git push | tail -f",
			"git push > x.log", "echo a | git push", "git push |& cat", "git push && npm publish",
			heredocCommit,
			// Text the shell changes.
			`git push origin "$B"`, "git push origin $B", "git push origin $(cat b)", "git push origin `cat b`", "git push origin fe*", "git push origin {feat,other}",
			"git push origin feat$?", "(git push origin feat)", "git push &", "if true; then git push; fi", "A=b git push", "git push # x", "=git push", "git push origin ~/feat",
			`bash -c "git push"`, "git push origin 'feat", "git push origin fe\x01at", "git push &&", "git push ;;", "git push origin feat\r\n",
			// Targets that aren't clearly another branch.
			"git push origin v1", "git push origin tag v1", "git push origin refs/tags/v1", "git push --tags", "git push --follow-tags", "git push origin HEAD:tags/x",
			"git push origin HEAD:alias", "git push origin MAIN", "git push origin HEAD:Main", "git push origin feat:HEAD", "git push origin refs/for/x", "git push origin HEAD:",
			"git push origin 'refs/heads/f*:refs/heads/f*'", "git push origin HEAD~1", "git push origin '@{u}'", "git push origin ''", "git push origin origin/feat^0",
			// Another remote, unknown options.
			"git push upstream feat", "git push https://example.invalid/x feat", "git push --repo=origin", "git push --repo origin", "git push --receive-pack=x origin feat",
			"git push --forc origin feat", "git push --recurse-submodules=on-demand origin feat", "git push -fo", "git push -o",
			// More than one folder, or one that isn't there.
			"cd . && cd . && git push", "git add a && cd . && git push", "cd missing; git push", "cd . || git push", "cd - && git push", "cd . | git push", "pushd . && git push",
			// Not a push, or not covered.
			`git commit -m "how to git push origin main"`, "git -C . push origin main", "git status",
		},
	} {
		// Side by side: each command starts several git processes.
		for part := range slices.Chunk(commands, 20) {
			t.Run("want "+want, func(t *testing.T) {
				t.Parallel()
				for _, c := range part {
					wantDecision(t, gate(t, f.areas, f.pr, c), want, c)
				}
			})
		}
	}
	if got := gate(t, f.areas, f.pr, "git push origin feat other"); !strings.Contains(got, "pushing feature branch feat, other is allowed") {
		t.Errorf("the reason doesn't name the branches: %s", got)
	}
}

func TestPushFromDefaultBranch(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.git(f.pr, "switch", "--quiet", "main")
	f.check(f.pr, map[string][]string{
		"deny": {
			"git push", "git push origin", "git push -u origin HEAD", "git push origin @", "git push 2>&1 | tail -5", "git push --force-with-lease", "git push;",
			"git add a && git commit -m x && git push", heredocCommit, "make test && git push", "(git push)", "git push --tags",
		},
		"allow": {"git push origin feat", "git push origin HEAD:feat"},
		// A mention in quotes names no target.
		"": {`gh issue create --body "run 'git push' then"`, "git switch feat && echo `git push`"},
	})
	f.git(f.pr, "symbolic-ref", "HEAD", "refs/heads/alias")
	f.check(f.pr, map[string][]string{"deny": {"git push", "git push origin HEAD"}})
	f.git(f.pr, "switch", "--quiet", "--detach", "feat")
	f.check(f.pr, map[string][]string{
		"":      {"git push", "git push origin HEAD"},
		"deny":  {"git push origin HEAD:main"},
		"allow": {"git push origin HEAD:feat", "git push origin feat"},
	})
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
			"allow": {"git push origin HEAD", "git push origin feat:feat", "git push origin other", "git push -d origin feat"},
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
		{"submodule.recurse", "true", map[string][]string{"allow": {"git push"}}}, // no submodules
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
	f.git(f.pr, "config", "submodule.recurse", "true")
	if err := os.WriteFile(filepath.Join(f.pr, ".gitmodules"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.check(f.pr, map[string][]string{"": {"git push"}, "deny": {"git push origin main"}})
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
	f.check(direct, map[string][]string{
		"allow": {
			"git push", "git push origin main", "git push origin main 2>&1 | tee x.log", "make test && git push", "git push origin $B", heredocCommit,
			"git commit -C HEAD && git push",
		},
		"deny": {
			"git push && cd ../pr && git push origin main", "git push; cd ../pr2 && git push",
		},
		"": {
			"git push && git -C ../pr push origin feat", "cd . && git push && cd ../pr && git push", "pushd ../pr && git push",
			"git --git-dir=../pr/.git fetch && git push", "GIT_DIR=../pr/.git git push",
		},
	})
	f.check(f.pr, map[string][]string{
		"allow": {"cd ../direct && git push origin main", "cd ../direct && make test && git push origin main", "make test; cd ../direct && git push"},
		"deny":  {"git push origin main; cd ../direct && git push"},
	})
}

// TestPushAgreesWithGit asks git where each push goes. The check never allows
// one that reaches the default branch, or anything that is no branch.
func TestPushAgreesWithGit(t *testing.T) {
	t.Parallel()
	args := []string{
		"", "origin", "origin HEAD", "origin @", "origin feat", "origin heads/feat", "origin refs/heads/feat", "origin main", "origin heads/main", "origin +main",
		"origin HEAD:main", "origin feat:heads/main", "origin feat other", "origin main feat", "origin other:feat", "origin alias", "origin v1", "origin tag v1", "origin :",
		"origin refs/heads/*", "origin refs/heads/*:refs/heads/*", "--al origin", "--mirr origin", "--branches origin", "--tags", "--force-with-lease origin main",
		"--delete origin main", "origin --all", "origin HEAD:HEAD", "-uf origin feat", "origin new", "origin main:other",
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
			if allowed < 5 || reached < 5 {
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
		"a &&", "&& a", "a ; ; b", "a | | b", "a 2>/dev/nullx", "a \x00", "a <<EOF\nEOF", "a " + long + "x", "a ~b", "a ~",
	} {
		if cmds, ok := readCommands(s); ok {
			t.Errorf("readCommands(%q) = %v, want it refused", s, cmds)
		}
	}
}
