package pushpolicy

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// pushFolder makes a folder in the pr repository.
func (f *pushFixture) pushFolder(elem ...string) string {
	f.t.Helper()
	dir := filepath.Join(append([]string{f.pr}, elem...)...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	return dir
}

// `git <options> push` is judged as a plain push in the folder that `-C` names.
func TestPushWithOptions(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.pushFolder("sub", "deep")
	f.check(f.pr, map[string][]string{
		"deny": {
			"git -C . push origin main", "git --no-pager push origin main", "git -P push origin main", "git --no-optional-locks --no-advice push origin main",
			"git -c credential.helper=x push origin main", "git -c HTTP.x=y push origin main", "git -c 'credential.helper=!x y' -C . push origin HEAD:main",
			"git -c core.sshCommand=x push origin main", "git -c core.hooksPath push origin main", "git -c http.x=y push origin HEAD:main; echo $?",
			"sudo git -C . push origin main", "sudo -u git git -C . push origin main", "make test && git -C . push origin main", "git -C . push origin main 2>&1 | tail -5",
			"git -C @/pr2 push", "git -C sub -C deep push origin main", "git -C @/direct -C @/pr2 push", "git 2>/dev/null push origin main", "git>/dev/null push origin main", "git \\\n -C . push origin main",
			"git -C @/direct push && git -C @/pr2 push", "make test; cd sub; git -C deep push origin main", "cd @/direct && git -C @/pr push origin main",
			// Not only the push of the current folder.
			"git -C . push origin feat; git push origin main", "git push origin feat; git -C . push origin main",
		},
		"allow": {
			"git -C . push origin feat", "git -C . push", "git --no-pager push", "git -P --no-advice push -u origin feat", "git -C @/pr -C sub push", "git -C @/pr/sub push",
			"git -C @/pr add a && git -C @/pr commit -m m && git -C @/pr push", "git add a && git -C . commit -m m && git -C @/pr push", "git --no-pager commit -m m && git push",
			"cd @/pr && git -C sub push", "git -C @/direct push origin main", "cd @/direct && git -C . push", "git -C . push origin feat 2>&1 | tail -5", "git 2>/dev/null push origin feat", "git>/dev/null push origin feat",
		},
		"": {
			// A setting never gets an allow.
			"git -c http.x=y push origin feat", "git -c http.x=y push origin feat && git push origin feat", "git -C @/direct -c http.x=y push origin main",
			// Neither does an option cg can't read, or a setting, beside a push.
			"git --git-dir=.git push origin feat && git push origin feat", "git -c core.hooksPath=x commit -m m && git push origin feat", "git --work-tree=x add a && git push origin feat",
			"git -c user.name=x commit -m m && git push origin feat",
			// More than one folder.
			"git -C sub push && git push", "git -C sub commit -m m && git push", "git add a && git -C @/direct push", "git -C @/direct push && git -C . push",
			// Not a push, or none of this folder.
			"git -C missing add git push origin main", "git -C . add git push origin main", `git "push" origin main`, "git -C . stash push", "git -C . subtree push origin main",
			`git -C . commit -m "git push origin main"`, `echo git -C . push origin main`, `git commit -m "a push"`, `bash -c "git -C . push origin main"`, "git -C", "git -C . push origin $B",
		},
	})
	f.check(filepath.Join(f.base, "direct"), map[string][]string{
		"deny":  {"git -C @/pr2 push", "git -C @/pr push origin main", "git push && git -C @/pr push origin main"},
		"allow": {"git -C . push origin main", "git -C @/pr push origin feat"},
		"":      {"git -C ../pr push origin main"},
	})
	// Another program may have options and a user git of its own.
	var names strings.Builder
	for i := range maxPushNames {
		names.WriteString(" n" + strconv.Itoa(i))
	}
	f.check(f.pr, map[string][]string{
		"deny": {"sudo -u git git push origin main", "sudo -u git -H git push origin main", "strace -c git push origin main",
			"strace -u git -C git push origin main", "strace -u git -c git push origin main", "x -u git -P add git push origin main",
			"x -u git -P push git push origin main", "sudo git -C . commit git push origin main", "sudo git -C git push origin main",
			"git submodule foreach x -u git -C git push origin main", "git bisect run x -u git -P add git push origin main", "git submodule foreach git -C . push origin main",
			"x -u git -c git push origin alias git push x" + names.String(),
			"git -C '' push origin git push origin main", "git -C ../pr push origin git push origin main", "git -C $? push origin git push origin main",
			"git -C git push origin main", "mkdir git; git -C git push origin main",
			"git -C . push origin" + names.String() + " git push origin alias",
			"x -u git -c git add git push origin" + names.String() + "; git push origin alias"},
		"": {"sudo git add git push origin main", "sudo git push origin feat git push origin"},
	})
	// The same folder, written in two ways.
	f.check(f.pr+string(filepath.Separator), map[string][]string{"allow": {"git add a && git -C . push", "git -C @/pr add a && git push"}})
	f.git(f.pr, "switch", "--quiet", "main")
	f.check(f.pr, map[string][]string{
		"deny": {"git -C . push", "git -c http.x=y push origin HEAD", "git --no-pager push origin HEAD", "x -u git -c git push x git push"},
		"":     {"make test && git -C . push origin HEAD"},
	})
}

// A push with an option that cg can't judge gets no answer of its own, and
// takes none from another push.
func TestPushUnreadableOptions(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.pushFolder("sub")
	if runtime.GOOS != "windows" { // which has no such names
		f.pushFolder("$?")
	}
	for _, options := range []string{
		"--git-dir=.git", "--git-dir .git", "--work-tree=.", "--work-tree .", "--namespace=x", "--bare", "--config-env=http.x=HOME", "--exec-path=x", "-p", "--paginate", "--no-page", "--",
		"-c push.default=current", "-c remote.origin.url=x", "-c remote.origin.pushurl=x", "-c url.x.insteadOf=y", "-c core.worktree=x", "-c include.path=x", "-c alias.push=x", "-c http", "-c http.", "-c http.=x",
		"-c core.sshCommandx=y", "-c ''", "-c x.http.y=z", "-chttp.x=y", "-C ..", "-C ../pr", "-C sub/..", "-C sub -C ..", "-C @/pr2/../pr", "-C ''", "-C $?", "-C missing", "-C @/missing", "-C ~/missing", "-C.", "-C@/pr",
		"-C . --git-dir=.git", "--git-dir=.git -C .", "-c push.default=current -C .",
	} {
		push := "git " + options + " push origin "
		f.check(f.pr, map[string][]string{
			"":     {push + "main", push + "feat", push + "feat && git push origin feat"},
			"deny": {push + "main; git push origin main", push + "feat; git push origin main"},
		})
	}
}

// git takes a folder for `-C` as it is: `CDPATH` and `cd -` are the shell's.
func TestPushOptionFolders(t *testing.T) {
	f := newPushFixture(t)
	f.pushFolder("sub")
	f.pushFolder("-")
	f.pushFolder("+1")
	there := filepath.Join(f.base, "there")
	gitRepo(t, filepath.Join(there, "sub"), "org/direct-repo")
	t.Setenv("HOME", f.base)
	t.Setenv("CDPATH", there)
	f.check(f.pr, map[string][]string{
		"deny":  {"git -C sub push origin main", "git -C - push origin main", "git -C +1 push origin main", "git -C ~/pr2 push", "git -C ~/direct -C ~/pr2 push"},
		"allow": {"git -C sub push", "git -C ~/pr push", "git -C ~/pr -C sub push"},
		"":      {"cd sub && git -C . push origin main", "git -C ~/pr/../pr2 push", "git -C '~/pr2' push"},
	})
	t.Setenv("CDPATH", "")
	f.check(f.pr+string(filepath.Separator)+"sub"+string(filepath.Separator)+"..", map[string][]string{
		"": {"git -C sub push origin main", "git -C . push"}, "deny": {"git -C @/pr push origin main", "git --no-pager push origin main"}, "allow": {"git -C @/pr push"},
	})
}

// Pushes with options don't use up what cg asks git about before the others.
func TestPushOptionLimits(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	f.git(f.pr, "update-ref", "refs/remotes/origin/trunk", "main")
	f.git(f.pr, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	f.git(f.pr, "branch", "trunk", "main")
	f.git(f.pr, "symbolic-ref", "refs/heads/alias", "refs/heads/trunk")
	var folders, names strings.Builder
	for i := range maxPushRepos {
		folders.WriteString("git -C " + slashed(f.pushFolder("sub"+strconv.Itoa(i))) + " push origin feat; ")
	}
	for i := range maxPushNames {
		names.WriteString(" b" + strconv.Itoa(i))
	}
	var missing strings.Builder
	for i := range maxGitFolders {
		missing.WriteString("git -C n" + strconv.Itoa(i) + " push; ")
	}
	ninth := "git -C " + slashed(f.pushFolder("ninth")) + " push origin "
	f.check(f.pr, map[string][]string{
		"deny": {
			folders.String() + "git push origin trunk", folders.String() + ninth + "feat; git push origin trunk",
			"git -C . push origin HEAD" + strings.TrimSuffix(names.String(), " b"+strconv.Itoa(maxPushNames-1)) + " alias", "git --no-pager push origin HEAD" + strings.TrimSuffix(names.String(), " b"+strconv.Itoa(maxPushNames-1)) + " alias",
			"git -C . push origin" + names.String() + "; git push origin alias", "make test; git -C . push origin" + names.String() + "; git push origin alias",
			missing.String() + "git push origin trunk", strings.Replace(missing.String(), "git -C n0 push; ", "", 1) + "git -C . push origin trunk",
			ninth + "trunk; " + folders.String(), folders.String() + ninth + "git push origin trunk",
		},
		"": {missing.String() + "git -C . push origin trunk", folders.String() + ninth + "feat", folders.String() + ninth + "trunk", folders.String() + ninth + "main"},
	})
}

// A push with options that has one reading is judged once: it starts as many
// git processes as the plain push.
func TestPushOptionsAskOnce(t *testing.T) {
	f := newPushFixture(t)
	processes := func(command string) int {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("GIT_TRACE2_EVENT", dir) // git writes a file there for each process
		wantDecision(t, gate(t, f.areas, f.pr, command), "", command)
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(files)
	}
	const push = " push origin b1 b2 b3 b4"
	plain := processes("git" + push)
	if plain == 0 {
		t.Skip("this git writes no trace")
	}
	for _, options := range []string{" -C .", " --no-pager", " -c http.x=y"} {
		if got := processes("git" + options + push); got != plain {
			t.Errorf("git%s%s: %d git processes, the plain push has %d", options, push, got, plain)
		}
	}
	// Two readings: the second one is looked at too.
	f.check(f.pr, map[string][]string{"deny": {"git -C . push origin b1 git push origin main"}})
}

// A push gets an allow only where git finds the repository through a `.git`
// folder or file (R9). What is denied stays denied.
func TestPushFoundByDotGit(t *testing.T) {
	t.Parallel()
	for slug, toMain := range map[string]string{"org/pr-repo": "deny", "org/direct-repo": ""} {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			f := newPushFixture(t)
			known := func(dir string) {
				f.git(dir, "config", "remote.origin.url", "git@github.com:"+slug+".git")
				f.git(dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
				f.git(dir, "branch", "--force", "main", "HEAD")
			}
			ask := func(dir, feat, toMain string) {
				in := slashed(dir)
				for branch, want := range map[string]string{"feat": feat, "main": toMain} {
					push := " push origin " + branch
					f.check(f.pr, map[string][]string{want: {"cd " + in + " && git" + push, "git -C " + in + push}})
					f.check(dir, map[string][]string{want: {"git" + push, "git -C ." + push}})
				}
			}
			for name, settings := range map[string][]string{
				"bare": {"core.bare", "true"}, "not-bare": {"core.bare", "false"}, "own-setting": {"safe.bareRepository", "all"},
				"worktree-set": {"core.bare", "false", "core.worktree", f.pr},
			} {
				dir := filepath.Join(f.pr, name)
				f.git(f.base, "clone", "--quiet", "--bare", f.pr, dir)
				known(dir)
				for s := range slices.Chunk(settings, 2) {
					f.git(dir, "config", s[0], s[1])
				}
				ask(dir, "", toMain)
				ask(filepath.Join(dir, "refs"), "", toMain)
			}

			// The other ways a clone can lie on disk.
			own := toMain
			if slug == "org/direct-repo" {
				own = "allow"
			}
			clone := filepath.Join(f.base, "clone")
			f.git(f.base, "clone", "--quiet", "--separate-git-dir", filepath.Join(f.base, "store"), f.pr, clone)
			known(clone)
			linked := filepath.Join(f.base, "linked")
			f.git(clone, "worktree", "add", "--quiet", "--detach", linked)
			bare := filepath.Join(f.base, "own.git")
			f.git(f.base, "clone", "--quiet", "--bare", f.pr, bare)
			known(bare)
			ofBare := filepath.Join(f.base, "of-bare")
			f.git(bare, "worktree", "add", "--quiet", "--detach", ofBare)
			f.git(clone, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", filepath.ToSlash(f.pr), "module")
			module := filepath.Join(clone, "module")
			known(module)
			for _, dir := range []string{clone, linked, ofBare, module} {
				ask(dir, "allow", own)
			}
			ask(bare, "", toMain)

			// A bare repository that the `.git` file above it names.
			project := filepath.Join(f.base, "project")
			inside := filepath.Join(project, ".bare")
			f.git(f.base, "clone", "--quiet", "--bare", f.pr, inside)
			known(inside)
			if err := os.WriteFile(filepath.Join(project, ".git"), []byte("gitdir: ./.bare\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			ask(project, "allow", own)
			ask(inside, "", toMain)
			ask(filepath.Join(inside, "refs"), "", toMain)
		})
	}
}
