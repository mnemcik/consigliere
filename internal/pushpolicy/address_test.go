package pushpolicy

import (
	"context"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// originFixture is a clone on main, with a branch feat, whose origin a test
// changes. Nothing contacts it.
type originFixture struct {
	*pushFixture
	dir string
}

func newOriginFixture(t *testing.T) *originFixture {
	t.Helper()
	f := &originFixture{pushFixture: newPushFixture(t)}
	f.dir = gitRepo(t, filepath.Join(f.base, "clone"), "x/x")
	f.git(f.dir, "branch", "feat")
	knowDefaultBranch(t, f.dir)
	return f
}

// answers asks about a push that may get an allow under each policy, with rows
// that name the repository in cell, and compares it with want. It also checks
// that a push to main and a direct landing are refused where the wide
// comparison finds the repository declared `pr`.
func (f *originFixture) answers(t *testing.T, cell, origin string, sshHosts []string, want string) {
	t.Helper()
	f.git(f.dir, "remote", "set-url", "origin", origin)
	origin = f.git(f.dir, "remote", "get-url", "origin")
	for policy, branch := range map[string]string{Direct: "main", PR: "feat"} {
		areas := t.TempDir()
		writeArea(t, areas, "a.md", "| Repo | Path | Policy |\n|---|---|---|\n| "+cell+" | `~/x` | "+policy+" |\n")
		ask := func(command string) string {
			out, _ := Gate(context.Background(), areas, &GateInput{ToolName: "Bash", Command: command, SessionCWD: f.dir, GitHubSSHHosts: sshHosts})
			return out
		}
		label := policy + " " + cell + " for " + origin + ": "
		wantDecision(t, ask("git push origin "+branch), want, label+"push "+branch)
		if policy == PR && Lookup(areas, slugFromRemote(origin)) == PR {
			wantDecision(t, ask("git push origin main"), "deny", label+"push main")
			wantDecision(t, ask("cg worktree land --strategy direct-to-main"), "deny", label+"land")
		}
	}
}

func TestAllowNeedsTheDeclaredRepository(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	abs := filepath.ToSlash(filepath.Join(f.base, "owner", "repo.git"))
	const bare = "owner/repo"
	for _, c := range []struct {
		cell, want string
		origins    []string
	}{
		{bare, "allow", []string{
			"git@github.com:owner/repo.git", "github.com:owner/repo", "ssh://git@github.com/owner/repo", "ssh://git@github.com:22/owner/repo.git",
			"https://github.com/owner/repo.git", "https://github.com:443/owner/repo", "https://user:token@GitHub.com/owner/repo/",
		}},
		{bare, "", []string{
			"git@other.example.invalid:owner/repo.git", "https://other.example.invalid/owner/repo", "https://other.example.invalid/x/owner/repo", "git@github.com:x/owner/repo.git",
			"git@github.com:owner/rep.git", "git@github.com:wner/repo.git", "git@github.com:owner/repo2.git",
			"http://github.com/owner/repo", "git://github.com/owner/repo", "ssh://git@github.com:2222/owner/repo", "https://github.com:22/owner/repo", "ssh://git@github.com:443/owner/repo",
			"git@work:owner/repo.git", "https://github.com@other.example.invalid/owner/repo", "https://github.com:x@other.example.invalid/owner/repo", "github.com@other.example.invalid:owner/repo",
			"https://github.com.example.invalid/owner/repo", "https://x-github.com/owner/repo", "https://other.example.invalid/github.com/owner/repo", "https://other.example.invalid:github.com/owner/repo",
			`https://other.example.invalid\@github.com/owner/repo`, "https://a@b@github.com/owner/repo", "https://github.com?x/owner/repo", "https://github.com#x/owner/repo", "https://github.com%2f/owner/repo",
			"https://github.com/owner/repo?x", "https://github.com/owner/repo#x", "https://github.com/x/../owner/repo", "https://github.com/owner/repo/.git", "github.com::owner/repo", "HTTPS://github.com/owner/repo",
			"ssh://git%40other.example.invalid%2Fx@github.com/owner/repo", "ssh://other.example.invalid%2Fx@github.com/owner/repo", "ssh://git@github.com%2Fx/owner/repo", "ssh://git@github.com/owner%2Frepo",
			"https://github.com/owner/repo ", " https://github.com/owner/repo", "git@github.com:owner/repo ", "git@github.com:owner/repo.git\t", "https://github.com/owner/repo\r",
			"../owner/repo", "./owner/repo", abs, "file://github.com/owner/repo", "[github.com]:owner/repo", "[github.com:22]:owner/repo",
		}},
		{"git@work:owner/repo", "", []string{
			"git@work:owner/repo.git", "git@work:owner/repo/", "git@Work:owner/repo", "work:owner/repo", "other@work:owner/repo", "git@work:/owner/repo", "ssh://git@work/owner/repo", "https://work/owner/repo", "https://git@work/owner/repo",
			"git@github.com:owner/repo.git", "git@work2:owner/repo.git", "ssh://work:2222/owner/repo", "git@work:x/owner/repo", "git@work:owner/repo2",
		}},
		{"ssh://git@git.example.invalid/owner/repo", "", []string{
			"ssh://git@git.example.invalid:22/owner/repo", "ssh://git@git.example.invalid:2222/owner/repo", "ssh://git.example.invalid/owner/repo", "ssh://git@Git.example.invalid/owner/repo", "ssh://git@git.example.invalid//owner/repo",
			"git@git.example.invalid:/owner/repo", "git@git.example.invalid:owner/repo", "https://git.example.invalid/owner/repo", "ssh://git@github.com/owner/repo",
		}},
		{"https://git.example.invalid/group/owner/repo", "", []string{
			"https://git.example.invalid/group/owner/repo.git", "https://git.example.invalid/group/owner/repo/", "https://git.example.invalid:443/group/owner/repo", "https://Git.example.invalid/group/owner/repo", "https://user:token@git.example.invalid/group/owner/repo",
			"https://git.example.invalid/owner/repo", "https://git.example.invalid/group2/owner/repo", "git@git.example.invalid:group/owner/repo", "ssh://git.example.invalid/group/owner/repo",
		}},
		{"http://git.example.invalid/owner/repo", "allow", []string{"http://git.example.invalid/owner/repo"}},
		{"http://git.example.invalid/owner/repo", "", []string{"https://git.example.invalid/owner/repo", "http://git.example.invalid/owner/repo.git"}},
		{abs, "allow", []string{abs}},
		{"http://github.com/owner/repo", "", []string{"https://github.com/owner/repo", "git@github.com:owner/repo", "http://github.com/owner/repo.git", "http://GitHub.com/owner/repo"}},
		{abs, "", []string{abs + "/", "file://" + abs, "git@github.com:owner/repo.git"}},
		{"../owner/repo", "", []string{"../owner/repo", "git@github.com:owner/repo.git"}},
	} {
		for _, origin := range c.origins {
			f.answers(t, c.cell, origin, nil, c.want)
		}
	}
	for _, same := range []string{
		"git@work:owner/repo", "git@work:owner/repo.git", "work:owner/repo", "git@work:/owner/repo", "ssh://git@Work:22/owner/repo.git", "ssh://git@git.example.invalid:2222/owner/repo.git",
		"https://git.example.invalid/group/owner/repo.git", "https://Git.example.invalid:443/owner/repo/", "http://github.com/owner/repo",
	} {
		f.answers(t, same, same, nil, "allow")
	}
}

// Which cell of a row names the repository, and how it may be written.
func TestAllowCells(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	const origin = "git@github.com:owner/repo.git"
	for cell, want := range map[string]string{
		"owner/repo": "allow", "`owner/repo`": "allow", "` owner/repo `": "allow", "1 | `owner/repo`": "allow", "~/x/owner/repo | owner/repo": "allow",
		"[owner/repo](https://github.com/owner/repo)": "allow", "[`owner/repo`](https://github.com/owner/repo)": "allow",
		"[other/one](https://github.com/owner/repo)": "allow", "https://github.com/owner/repo": "allow", "`git@github.com:owner/repo.git`": "allow",
		"[owner/repo](https://github.com/other/one)": "", "[owner/repo](https://other.example.invalid/owner/repo)": "", "[owner/repo](owner/repo)": "", "[x](../owner/repo.md)": "",
		"`owner/repo` (old)": "", "see owner/repo": "", "**owner/repo**": "", "``owner/repo``": "", "`owner/repo": "", "owner/repo, owner/repo2": "",
		"other/one | owner/repo": "", "fork of owner/repo | other/one": "", "owner/repo2": "", "owner/repo.git": "",
		"owner/repo | direct | pr": "", "Team: core | owner/repo": "allow", "see https://github.com/other/one | owner/repo": "allow",
	} {
		f.answers(t, cell, origin, nil, want)
	}
}

// An origin that ends in `.git/` isn't found by the plain name. One whose path
// is a single word is found only by a row written like it, and not at all with
// the word right after the colon.
func TestAllowKnownLimits(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	for _, c := range []struct{ cell, origin, want string }{
		{"owner/repo", "https://github.com/owner/repo.git/", ""},
		{"https://github.com/owner/repo.git", "https://github.com/owner/repo.git/", "allow"},
		{"git@forge:app", "git@forge:app", ""},
		{"git@forge:/app", "git@forge:/app", "allow"},
		{"ssh://git@forge/app", "ssh://git@forge/app", "allow"},
		{"git@forge:/app", "ssh://git@forge/app", ""},
		{"https://forge/app", "https://forge:443/app", ""},
	} {
		f.git(f.dir, "remote", "set-url", "origin", c.origin)
		areas := t.TempDir()
		writeArea(t, areas, "a.md", "| "+c.cell+" | direct |\n")
		got := gate(t, areas, f.dir, "git push origin main")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, `"`+c.want+`"`) {
			t.Errorf("row %s, origin %s: want %q, got %s", c.cell, c.origin, c.want, got)
		}
	}
}

// Rows that disagree about a repository give no allow, however each writes it.
func TestAllowRowsThatDisagree(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	for _, origin := range []string{"https://github.com/owner/repo.git/", "git@github.com:owner/repo.git"} {
		f.git(f.dir, "remote", "set-url", "origin", origin)
		for _, rows := range []string{
			"| owner/repo | pr |\n| https://github.com/owner/repo.git | direct |\n", "| https://github.com/owner/repo.git | direct |\n| owner/repo | pr |\n",
			"| owner/repo | direct |\n| git@github.com:owner/repo.git/ | direct | pr |\n",
			"| https://github.com/owner/repo.git | direct |\n| git@work:owner/repo.git | pr |\n", "| https://github.com/owner/repo.git | direct |\n| owner/repo (old) | pr |\n",
			"| https://github.com/owner/repo.git | direct |\n| Owner/Repo | pr |\n", "| git@github.com:OWNER/repo | direct |\n| https://github.com/owner/repo.git | pr |\n",
		} {
			areas := t.TempDir()
			writeArea(t, areas, "a.md", rows)
			for _, command := range []string{"git push origin main", "git push origin feat"} {
				if got := gate(t, areas, f.dir, command); strings.Contains(got, `"allow"`) {
					t.Errorf("%q for %s with\n%s: %s", command, origin, rows, got)
				}
			}
		}
	}
}

// Without a row that names the repository, a push that is clear gets no answer,
// also when its words can be read as a second push that would be refused.
func TestAllowMissingIsNoRefusal(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	f.git(f.dir, "branch", "push")
	areas := t.TempDir()
	writeArea(t, areas, "a.md", "| owner/repo | pr |\n")
	const command = "git -C . push origin feat -o git push"
	for origin, want := range map[string]string{"git@github.com:owner/repo.git": "allow", "git@other.example.invalid:owner/repo.git": ""} {
		f.git(f.dir, "remote", "set-url", "origin", origin)
		wantDecision(t, gate(t, areas, f.dir, command), want, origin+": "+command)
	}
	f.git(f.dir, "remote", "set-url", "origin", "git@github.com:owner/repo.git")
	f.git(f.dir, "config", "remote.origin.vcs", "x")
	wantDecision(t, gate(t, areas, f.dir, command), "", "remote.origin.vcs: "+command)
}

// Two settings make git push with another program than its own.
func TestAllowOtherProgram(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"remote.origin.vcs", "remote.origin.receivepack"} {
		for _, value := range []string{"x", ""} {
			t.Run(key+"="+value, func(t *testing.T) {
				t.Parallel()
				f := newOriginFixture(t)
				const origin = "git@github.com:owner/repo.git"
				f.answers(t, "owner/repo", origin, nil, "allow")
				f.git(f.dir, "config", key, value)
				f.answers(t, "owner/repo", origin, nil, "")
			})
		}
	}
}

// Names from the SSH settings that the workspace says stand for GitHub.
func TestAllowSSHHosts(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	hosts := []string{"other", "work"}
	for _, o := range []string{"git@work:owner/repo.git", "work:owner/repo", "ssh://git@work/owner/repo", "ssh://git@work:22/owner/repo"} {
		f.answers(t, "owner/repo", o, hosts, "allow")
		f.answers(t, "https://github.com/owner/repo", o, hosts, "allow")
		f.answers(t, "work:owner/repo", o, hosts, "allow")
		f.answers(t, "owner/repo", o, nil, "")
		f.answers(t, "owner/repo", o, []string{"other"}, "")
	}
	f.answers(t, "owner/repo", "https://github.com/owner/repo", hosts, "allow")
	f.answers(t, "work:owner/repo", "https://github.com/owner/repo", hosts, "allow")
	for _, o := range []string{"https://work/owner/repo", "ssh://git@work:2222/owner/repo", "git@Work:owner/repo.git", "git@work2:owner/repo.git", "work@example.invalid:owner/repo", "git@work:x/repo", "http://work/owner/repo"} {
		f.answers(t, "owner/repo", o, hosts, "")
	}
}

// The folder of the push decides, however the command gets there. In a
// submodule that is the submodule's own origin.
func TestAllowFolderOrigin(t *testing.T) {
	t.Parallel()
	f := newPushFixture(t)
	source := gitRepo(t, filepath.Join(f.base, "source"), "x/x")
	f.git(f.pr, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", filepath.ToSlash(source), "sub")
	sub := filepath.Join(f.pr, "sub")
	f.git(sub, "branch", "feat")
	for origin, want := range map[string]string{
		"git@github.com:org/%.git": "allow", "git@other.example.invalid:org/%.git": "", "https://other.example.invalid/x/org/%": "", "git@github.com:rg/%.git": "",
	} {
		for repo, branch := range map[string]string{"direct-repo": "main", "pr-repo": "feat"} {
			f.git(sub, "remote", "set-url", "origin", strings.Replace(origin, "%", repo, 1))
			push := " push origin " + branch
			f.check(sub, map[string][]string{want: {"git" + push}})
			f.check(f.pr, map[string][]string{want: {"cd " + slashed(sub) + " && git" + push, "git -C " + slashed(sub) + push, "cd sub && git" + push}})
		}
	}
}

// The address that git really uses counts, not the one in the settings.
func TestAllowRewrittenOrigin(t *testing.T) {
	t.Parallel()
	f := newOriginFixture(t)
	f.git(f.dir, "config", "url.https://github.com/.insteadOf", "gh:")
	f.git(f.dir, "config", "url.https://other.example.invalid/moved/.insteadOf", "https://github.com/moved/")
	f.answers(t, "owner/repo", "gh:owner/repo", nil, "allow")
	f.answers(t, "moved/owner", "https://github.com/moved/owner", nil, "")
}

func TestReadAddressWindowsPaths(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("drive letters are paths on Windows only")
	}
	for s, want := range map[string]bool{`C:\x\owner\repo`: true, "C:/x/owner/repo": true, `\\nas\owner\repo`: true, "C:owner/repo": false} {
		if a, ok := readAddress(s, []string{"C"}); ok != want || ok && a.literal != s {
			t.Errorf("readAddress(%q) = %+v, %v", s, a, ok)
		}
	}
}

func FuzzReadAddress(f *testing.F) {
	for _, s := range []string{
		"https://github.com/o/r", "https://u:p@github.com:443/o/r.git", "ssh://git@github.com/o/r", "git@github.com:o/r", "https://x\\@github.com/o/r", "https://a@b@github.com/o/r",
		"https://github.com:x@y/o/r", "ssh://h%2Fx@github.com/o/r", "ssh://a%40h%2F@github.com/o/r", "", ":", "://", "ssh://", "https:///o/r", "a::b", "[o/r](https://github.com/o/r)", "`o/r`", "``", "`",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		_, _ = cellAddress(s, []string{"work"})
		a, ok := readAddress(s, nil)
		if !ok {
			if a != (address{}) {
				t.Errorf("%q names nothing, but reads as %+v", s, a)
			}
			return
		}
		if a.literal != "" && a != (address{literal: s}) {
			t.Errorf("%q on another server reads as %+v", s, a)
		}
		if a.literal != "" || !strings.Contains(s, "://") {
			return
		}
		if rest, ssh := strings.CutPrefix(s, "ssh://"); ssh {
			// Git decodes the address, and then looks for the host.
			decoded, err := url.PathUnescape(rest)
			if err != nil {
				t.Fatalf("%q can't be decoded", s)
			}
			server, _, _ := strings.Cut(decoded, "/")
			server = server[strings.LastIndex(server, "@")+1:]
			if host, _, _ := strings.Cut(server, ":"); !strings.EqualFold(host, githubHost) {
				t.Errorf("%q is on %q for git, on %s for cg", s, host, githubHost)
			}
		}
		u, err := url.Parse(s)
		if err != nil {
			// net/url refuses paths that cg compares as written; its view of
			// the server is what counts here.
			end := strings.Index(s, "://") + 3
			end += strings.Index(s[end:], "/")
			if u, err = url.Parse(s[:end]); err != nil {
				t.Skip("net/url can't read the server either")
			}
		}
		if !strings.EqualFold(u.Hostname(), githubHost) {
			t.Errorf("%q is on %q for net/url, on %s for cg", s, u.Hostname(), githubHost)
		}
	})
}
