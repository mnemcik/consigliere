package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Tests for #440, part C (an installed x becomes cg-x) and D1.

// renameManifest is version version of an extension with every kind of
// contribution. The old version ships one more of each kind than the new one,
// under the id or file name "gone".
func renameManifest(name, version string, old bool) string {
	gone := func(s string) string {
		if old {
			return ", " + s
		}
		return ""
	}
	return fmt.Sprintf(`{
  "manifest": 2, "name": %q, "version": %q, "description": "all of it",
  "contributes": {
    "claude-md-sections": [{ "id": "rules", "path": "text/rules.md" }%s],
    "gitignore": [{ "id": "cache", "path": "text/cache.txt" }%s],
    "notes": [{ "src": "notes/a.md", "dest": "notes/tool-a.md" }, { "src": "notes/b.md", "dest": "notes/tool-b.md" }, { "src": "notes/c.md", "dest": "notes/tool-c.md" }%s],
    "templates": [{ "src": "tpl/t.md", "dest": "templates/tool.md" }],
    "hooks": [{ "event": "SessionStart", "wrapper": "hooks/gate.sh", "command": "cg-tool gate" }%s],
    "git-hooks": [{ "hook": "post-commit", "script": "git/pc.sh" }%s],
    "skills": [{ "src": "skills/tool" }],
    "commands": [{ "command": "tool", "binary": "cg-tool" }]
  }
}`, name, version,
		gone(`{ "id": "gone", "path": "text/gone.md" }`),
		gone(`{ "id": "gone", "path": "text/gone.txt" }`),
		gone(`{ "src": "notes/gone.md", "dest": "notes/tool-gone.md" }`),
		gone(`{ "event": "Stop", "wrapper": "hooks/gone.sh", "command": "cg-tool stop" }`),
		gone(`{ "hook": "pre-push", "script": "git/gone.sh" }`))
}

// releaseRename makes repo's next version: manifest, with new text in what it
// ships.
func releaseRename(t *testing.T, repo, manifest string) {
	t.Helper()
	releaseExtRepo(t, repo, manifest)
	for _, rel := range []string{"text/rules.md", "text/cache.txt", "notes/a.md", "notes/b.md", "notes/c.md", "tpl/t.md", "hooks/gate.sh", "git/pc.sh", "skills/tool/SKILL.md"} {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		mustWrite(t, p, readFile(t, p)+"# new text\n")
	}
	if _, err := gitx.Run(context.Background(), repo, "commit", "--quiet", "-am", "text"); err != nil {
		t.Fatal(err)
	}
}

// renameCase is a workspace with extension tool 1.0.0, and other text and
// another extension around it, and the repo of its next version, cg-tool 2.0.0.
type renameCase struct{ cfgHome, ws, repo, other string }

func newRenameCase(t *testing.T) *renameCase {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home) // no user-scope skill of the same name
	t.Setenv("USERPROFILE", home)
	c := &renameCase{cfgHome: t.TempDir(), ws: hooksWorkspace(t)}
	mustWrite(t, filepath.Join(c.ws, "CLAUDE.md"), "# Mine\n\nbefore\n")
	mustWrite(t, filepath.Join(c.ws, ".gitignore"), "mine/\n")
	if err := os.MkdirAll(filepath.Join(c.ws, "notes"), 0o750); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(c.ws, "notes", "INDEX.md"), "# Notes\n\nbefore\n")
	c.repo = makeExtRepo(t, renameManifest("tool", "1.0.0", true))
	mustRunExt(t, c.cfgHome, c.ws, "install", c.repo)
	c.other = makeExtRepo(t, `{
  "manifest": 2, "name": "other", "version": "1.0.0", "description": "another one",
  "contributes": {
    "claude-md-sections": [{ "id": "rules", "path": "text/rules.md" }],
    "gitignore": [{ "id": "cache", "path": "text/cache.txt" }],
    "notes": [{ "src": "notes/o.md", "dest": "notes/other.md" }],
    "hooks": [{ "event": "SessionStart", "wrapper": "hooks/gate.sh", "command": "cg-other gate" }]
  }
}`)
	mustRunExt(t, c.cfgHome, c.ws, "install", c.other)
	for _, rel := range []string{"CLAUDE.md", ".gitignore", "notes/INDEX.md"} {
		p := filepath.Join(c.ws, filepath.FromSlash(rel))
		mustWrite(t, p, readFile(t, p)+"\nafter\n")
	}
	// C4: an edited note that the new version changes too, and a deleted one.
	mustWrite(t, filepath.Join(c.ws, "notes", "tool-b.md"), "my own b\n")
	if err := os.Remove(filepath.Join(c.ws, "notes", "tool-c.md")); err != nil {
		t.Fatal(err)
	}
	releaseRename(t, c.repo, renameManifest("cg-tool", "2.0.0", false))
	return c
}

// quietInit runs cg init without its summary.
func quietInit(t *testing.T, cfgHome, ws string) (out string, err error) {
	t.Helper()
	captureStdout(t, func() { out, err = runInitForce(t, cfgHome, ws) })
	return out, err
}

// copyWorkspace copies the workspace, so that several runs can start from it.
func copyWorkspace(t *testing.T, from string) string {
	t.Helper()
	to := t.TempDir()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	return to
}

// files is snapshotDir without git's own files.
func files(t *testing.T, ws string) map[string]string {
	t.Helper()
	out := snapshotDir(t, ws)
	maps.DeleteFunc(out, func(p, _ string) bool { return strings.HasPrefix(p, ".git/") })
	return out
}

var oldName = regexp.MustCompile(`(ext:|/)tool[-:"]`)

// wantToolRenamed checks C2 to C4 in a workspace of newRenameCase whose tool became
// cg-tool.
func wantToolRenamed(t *testing.T, ws string) {
	t.Helper()
	got := files(t, ws)
	for p, body := range got {
		if p == ".cg/ext/tool.json" || strings.Contains(p, "/tool-") && !strings.HasPrefix(p, "notes/") && !strings.HasPrefix(p, ".cg/ext/") && strings.Contains(p, "hooks") {
			t.Errorf("%s is still there", p)
		}
		if strings.HasPrefix(p, "notes/tool-") {
			continue
		}
		for _, line := range strings.Split(body, "\n") {
			if oldName.MatchString(strings.ReplaceAll(line, "notes/tool-", "")) && !strings.Contains(line, "](tool-") && !strings.Contains(line, `"repo"`) {
				t.Errorf("%s has the old name: %s", p, line)
			}
		}
	}
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(cfg.Extensions))
	for i := range cfg.Extensions {
		names[i] = cfg.Extensions[i].Name + "@" + cfg.Extensions[i].Version
	}
	if want := []string{"cg-tool@2.0.0", "other@1.0.0"}; !slices.Equal(names, want) {
		t.Errorf(".cg.json lists %v, want %v", names, want)
	}
	var led map[string]any
	if err := json.Unmarshal([]byte(got[".cg/ext/cg-tool.json"]), &led); err != nil || led["name"] != "cg-tool" {
		t.Errorf("ledger of cg-tool: %v\n%s", err, got[".cg/ext/cg-tool.json"])
	}
	settings := got[".claude/settings.json"]
	if n := strings.Count(settings, "cg-tool-gate.sh"); n != 1 {
		t.Errorf("the hook is registered %d times:\n%s", n, settings)
	}
	for _, p := range []string{".claude/hooks/cg-tool-gate.sh", ".cg/git-hooks/post-commit.d/cg-tool-pc.sh"} {
		if !strings.Contains(got[p], "# new text") {
			t.Errorf("%s isn't the new version's: %q", p, got[p])
		}
	}
	// C3: every text in its place, with everything around it.
	order := func(p string, parts ...string) {
		t.Helper()
		at, text := 0, strings.ReplaceAll(got[p], "\r\n", "\n")
		// In a CRLF file a removed block leaves the blank line before it.
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
		for _, part := range parts {
			i := strings.Index(text[at:], part)
			if i < 0 {
				t.Errorf("%s: no %q after the parts before it:\n%s", p, part, got[p])
				return
			}
			at += i + len(part)
		}
	}
	order("CLAUDE.md", "# Mine\n\nbefore\n\n<!-- ext:cg-tool:section:start=rules -->\nrules for rules# new text\n<!-- ext:cg-tool:section:end=rules -->\n\n<!-- ext:other:section:start=rules -->\nrules for rules\n<!-- ext:other:section:end=rules -->\n\nafter\n")
	order(".gitignore", "mine/\n\n# ext:cg-tool:gitignore:start=cache\n", "# new text\n# ext:cg-tool:gitignore:end=cache\n\n# ext:other:gitignore:start=cache\n", "# ext:other:gitignore:end=cache\n\nafter\n")
	order("notes/INDEX.md", "# Notes\n\nbefore\n\n<!-- ext:cg-tool:index:start -->\n## From the cg-tool extension\n", "](tool-a.md)", "<!-- ext:cg-tool:index:end -->\n\n<!-- ext:other:index:start -->\n", "<!-- ext:other:index:end -->\n\nafter\n")
	// C4.
	if !strings.Contains(got["notes/tool-a.md"], "# new text") || got["notes/tool-b.md"] != "my own b\n" || !strings.Contains(got["templates/tool.md"], "# new text") ||
		!strings.Contains(got[".claude/skills/tool/SKILL.md"], "# new text") {
		t.Error("a note, template or skill isn't what an update leaves")
	}
	for _, p := range []string{"notes/tool-c.md", "notes/tool-gone.md"} {
		if _, ok := got[p]; ok {
			t.Errorf("%s is there", p)
		}
	}
}

// C1 to C4, C8: update, install and cg init rename the extension.
func TestRename(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	for name, run := range map[string]func(t *testing.T, ws string) (string, error){
		"update":     func(t *testing.T, ws string) (string, error) { return runExtCfg(t, c.cfgHome, ws, "update") },
		"update one": func(t *testing.T, ws string) (string, error) { return runExtCfg(t, c.cfgHome, ws, "update", "tool") },
		"install":    func(t *testing.T, ws string) (string, error) { return runExtCfg(t, c.cfgHome, ws, "install", c.repo) },
		"init": func(t *testing.T, ws string) (string, error) {
			recordedAt(t, ws, "tool", "") // from before the store
			return quietInit(t, t.TempDir(), ws)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ws := copyWorkspace(t, c.ws)
			out, err := run(t, ws)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			wantToolRenamed(t, ws)
			if strings.Count(out, "tool is now called cg-tool\n") != 1 || strings.Count(out, "Restart open agent sessions") != 1 {
				t.Errorf("doesn't say what it did:\n%s", out)
			}
			if got := ensureGitHooks(context.Background(), ws); len(got) > 0 {
				t.Errorf("its git hook isn't approved: %v", got)
			}
			if name == "init" {
				return
			}
			before := files(t, ws)
			if out := mustRunExt(t, c.cfgHome, ws, "update", "cg-tool"); strings.Contains(out, "is now called") || strings.Contains(out, "Restart") {
				t.Errorf("the second update renames again:\n%s", out)
			}
			after := files(t, ws)
			// An update registers its hooks again, after the others.
			after[".claude/settings.json"] = before[".claude/settings.json"]
			sameFiles(t, "after a second update", after, before)
			if out := mustRunExt(t, c.cfgHome, ws, "pending"); out != "cg-tool\tnotes/tool-b.md\ncg-tool\tnotes/tool-c.md\n" {
				t.Errorf("pending: %q", out)
			}
			mustRunExt(t, c.cfgHome, ws, "resolve", "cg-tool", "notes/tool-b.md", "--keep")
			mustRunExt(t, c.cfgHome, ws, "remove", "cg-tool")
			for p, body := range files(t, ws) {
				if strings.Contains(body, "cg-tool") || strings.Contains(p, "cg-tool") {
					t.Errorf("after the removal %s has cg-tool:\n%s", p, body)
				}
			}
		})
	}
}

// sameFiles reports the files that differ between got and want.
func sameFiles(t *testing.T, when string, got, want map[string]string) {
	t.Helper()
	for _, p := range slices.Sorted(maps.Keys(want)) {
		if body, ok := got[p]; !ok {
			t.Errorf("%s: %s is gone", when, p)
		} else if body != want[p] {
			t.Errorf("%s: %s is\n%s\nwant\n%s", when, p, body, want[p])
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			t.Errorf("%s: %s is new", when, p)
		}
	}
}

// C2, C3 with CRLF files, and with a notes index that has moved.
func TestRenameCRLFAndMovedIndex(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	t.Run("CRLF", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		for _, rel := range []string{"CLAUDE.md", ".gitignore", "notes/INDEX.md"} {
			p := filepath.Join(ws, filepath.FromSlash(rel))
			mustWrite(t, p, strings.ReplaceAll(readFile(t, p), "\n", "\r\n"))
		}
		mustRunExt(t, c.cfgHome, ws, "update", "tool")
		wantToolRenamed(t, ws)
		for _, text := range []string{"# Mine\r\n\r\nbefore\r\n", "<!-- ext:other:section:end=rules -->\r\n\r\nafter\r\n"} {
			if got := readFile(t, filepath.Join(ws, "CLAUDE.md")); !strings.Contains(got, text) {
				t.Errorf("the text around the block changed: %q", got)
			}
		}
		if got := readFile(t, filepath.Join(ws, "notes", "INDEX.md")); strings.Count(got, "\n") != strings.Count(got, "\r\n") {
			t.Errorf("mixed line endings in the index: %q", got)
		}
	})
	t.Run("moved index", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		moveIndex(t, ws)
		mustRunExt(t, c.cfgHome, ws, "update", "tool")
		old, now := readFile(t, filepath.Join(ws, "notes", "INDEX.md")), readFile(t, filepath.Join(ws, "notes", "LIST.md"))
		if strings.Contains(old, "tool") || !strings.Contains(old, "before\n\n<!-- ext:other:index:start -->") {
			t.Errorf("the old index:\n%s", old)
		}
		if strings.Count(now, "ext:cg-tool:index:start") != 1 {
			t.Errorf("the new index:\n%s", now)
		}
	})
}

// moveIndex gives ws another notes index.
func moveIndex(t *testing.T, ws string) {
	t.Helper()
	mustWrite(t, filepath.Join(ws, "notes", "LIST.md"), "# List\n")
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Indexes = map[string]string{dirNotes: "notes/LIST.md"}
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
}

// errStopped is the failure of failAt and stopAt.
var errStopped = errors.New("stopped by the test")

// failAt makes the n-th change to a file fail, once it is made. The changes
// that undo the run then work.
func failAt(t *testing.T, n int) (reached func() bool) {
	t.Helper()
	count := 0
	extension.AfterWrite = func(string) error {
		count++
		if count == n {
			return errStopped
		}
		return nil
	}
	t.Cleanup(func() { extension.AfterWrite = nil })
	return func() bool { extension.AfterWrite = nil; return count >= n }
}

// stopAt runs f and cuts it off right after its n-th change to a file, as when
// the process is killed. reached says whether there was one.
func stopAt(t *testing.T, n int, f func()) (reached bool) {
	t.Helper()
	count := 0
	extension.AfterWrite = func(string) error {
		count++
		if count == n {
			panic(errStopped)
		}
		return nil
	}
	defer func() {
		extension.AfterWrite = nil
		if r := recover(); r != nil {
			if err, ok := r.(error); !ok || !errors.Is(err, errStopped) {
				panic(r)
			}
			reached = true
		}
	}()
	f()
	return false
}

// modes are the permissions of the files in ws, without git's.
func modes(t *testing.T, ws string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(ws, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		out[p[len(ws):]] = info.Mode().String()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// C6, C7: an update, with or without a rename, that fails after any of its
// writes leaves every file as it was, and one that is cut off there is finished
// by the next run.
func TestUpdateFailsOrStopsAtEveryWrite(t *testing.T) {
	requireGit(t)
	for _, next := range []string{"cg-tool", "tool"} {
		t.Run("to "+next, func(t *testing.T) {
			c := newRenameCase(t)
			releaseExtRepo(t, c.repo, renameManifest(next, "2.0.1", false))
			if next == "cg-tool" {
				moveIndex(t, c.ws) // so the run changes two of them
			}
			done := copyWorkspace(t, c.ws)
			mustRunExt(t, c.cfgHome, done, "update", "tool")
			before, beforeModes, want := files(t, c.ws), modes(t, c.ws), files(t, done)

			failed := 0
			for n := 1; ; n++ {
				ws := copyWorkspace(t, c.ws)
				reached := failAt(t, n)
				out, err := runExtCfg(t, c.cfgHome, ws, "update", "tool")
				if !reached() {
					break
				}
				if err == nil { // only the old ledger was left to delete
					sameFiles(t, fmt.Sprintf("change %d", n), files(t, ws), want)
					continue
				}
				failed++
				if !errors.Is(err, errStopped) && !strings.Contains(err.Error(), errStopped.Error()) {
					t.Fatalf("change %d: %v\n%s", n, err, out)
				}
				sameFiles(t, fmt.Sprintf("failed at change %d", n), files(t, ws), before)
				if got := modes(t, ws); !maps.Equal(got, beforeModes) {
					t.Errorf("failed at change %d: modes %v, want %v", n, got, beforeModes)
				}
			}
			stopped := 0
			for n := 1; ; n++ {
				ws := copyWorkspace(t, c.ws)
				if !stopAt(t, n, func() { mustRunExt(t, c.cfgHome, ws, "update", "tool") }) {
					break
				}
				stopped++
				name := "tool"
				if cfg, err := workspace.Detect(ws); err != nil {
					t.Fatal(err)
				} else if findRef(cfg.Extensions, name) == nil {
					name = "cg-tool" // it stopped after the last step
				} else {
					// C5 refuses a rename without it.
					mustExist(t, extension.LedgerPath(ws, "tool"))
				}
				mustRunExt(t, c.cfgHome, ws, "update", name)
				sameFiles(t, fmt.Sprintf("stopped at change %d", n), files(t, ws), want)
			}
			if failed < 12 || stopped < 12 {
				t.Errorf("only %d failures and %d stops", failed, stopped)
			}

			// The last step: .cg.json itself can't be written.
			ws := copyWorkspace(t, c.ws)
			failConfigSave(t, ws)
			out, err := runExtCfg(t, c.cfgHome, ws, "update", "tool")
			wantConflict(t, err, out, workspace.ConfigFile)
			sameFiles(t, "without .cg.json", files(t, ws), before)
		})
	}
}

// C7: an install of the new version that was cut off is finished by the same
// install.
func TestStoppedInstallFinishesTheRename(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	for n := 1; ; n++ {
		ws := copyWorkspace(t, c.ws)
		if !stopAt(t, n, func() { mustRunExt(t, c.cfgHome, ws, "install", c.repo) }) {
			if n < 12 {
				t.Errorf("only %d changes", n-1)
			}
			break
		}
		mustRunExt(t, c.cfgHome, ws, "install", c.repo)
		wantToolRenamed(t, ws)
	}
}

// C6: a first install that fails leaves no trace.
func TestInstallFailsAtEveryWrite(t *testing.T) {
	requireGit(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	mustWrite(t, filepath.Join(ws, "CLAUDE.md"), "# Mine\n")
	repo := makeExtRepo(t, renameManifest("tool", "1.0.0", true))
	before := files(t, ws)
	for n := 1; ; n++ {
		reached := failAt(t, n)
		_, err := runExtCfg(t, cfgHome, ws, "install", repo)
		if !reached() {
			if err != nil || n < 10 {
				t.Errorf("after %d changes: %v", n, err)
			}
			break
		}
		if err == nil {
			t.Fatalf("change %d didn't fail", n)
		}
		sameFiles(t, fmt.Sprintf("change %d", n), files(t, ws), before)
	}
}

// C6: when the second of two extensions fails, the first stays, is recorded,
// and its git hooks run. In update and in cg init.
func TestSecondExtensionFailsAtEveryWrite(t *testing.T) {
	requireGit(t)
	manifest := func(name, version string) string {
		return fmt.Sprintf(`{ "manifest": 2, "name": %[1]q, "version": %[2]q, "description": "two of them",
  "contributes": {
    "claude-md-sections": [{ "id": "rules", "path": "text/%[2]s.md" }],
    "notes": [{ "src": "notes/%[2]s.md", "dest": "notes/%[1]s.md" }],
    "hooks": [{ "event": "SessionStart", "wrapper": "hooks/gate.sh", "command": "x" }],
    "git-hooks": [{ "hook": "post-commit", "script": "git/pc.sh" }]
  } }`, name, version)
	}
	cfgHome, base := t.TempDir(), hooksWorkspace(t)
	repos := map[string]string{}
	for _, name := range []string{"aa", "bb"} {
		repos[name] = installRepo(t, cfgHome, base, manifest(name, "1.0.0"))
	}
	run := func(t *testing.T, start, first map[string]string, from string, do func(ws string) error) {
		t.Helper()
		seen := map[string]bool{}
		for n := 1; ; n++ {
			ws := copyWorkspace(t, from)
			reached := failAt(t, n)
			err := do(ws)
			if !reached() {
				break
			}
			if err == nil {
				continue
			}
			got := files(t, ws)
			if maps.Equal(got, start) {
				seen["none"] = true
				continue
			}
			seen["first"] = true
			sameFiles(t, fmt.Sprintf("change %d", n), got, first)
			if _, err := os.Stat(filepath.Join(ws, ".git", "hooks", "post-commit")); err != nil {
				t.Errorf("change %d: the git hook of the first one isn't installed: %v", n, err)
			}
		}
		if !seen["none"] || !seen["first"] {
			t.Errorf("states seen: %v", seen)
		}
	}
	dropDispatcher := func(ws string) {
		if err := os.Remove(filepath.Join(ws, ".git", "hooks", "post-commit")); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("init", func(t *testing.T) {
		// Something for cg init to put back.
		from := copyWorkspace(t, base)
		if out, err := quietInit(t, cfgHome, from); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, name := range []string{"aa", "bb"} {
			if err := os.Remove(filepath.Join(from, ".claude", "hooks", name+"-gate.sh")); err != nil {
				t.Fatal(err)
			}
		}
		dropDispatcher(from)
		// A machine with bb's source restores only aa.
		cfg, err := workspace.Detect(from)
		if err != nil {
			t.Fatal(err)
		}
		half := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", half)
		if _, err := extension.FetchTree(context.Background(), findRef(cfg.Extensions, "bb").Repo, findRef(cfg.Extensions, "bb").Commit); err != nil {
			t.Fatal(err)
		}
		first := copyWorkspace(t, from)
		if out, err := quietInit(t, half, first); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		run(t, files(t, from), files(t, first), from, func(ws string) error {
			_, err := quietInit(t, t.TempDir(), ws)
			return err
		})
	})
	t.Run("update", func(t *testing.T) {
		for name, repo := range repos {
			releaseExtRepo(t, repo, manifest(name, "2.0.0"))
		}
		from := copyWorkspace(t, base)
		dropDispatcher(from)
		first := copyWorkspace(t, from)
		mustRunExt(t, cfgHome, first, "update", "aa")
		run(t, files(t, from), files(t, first), from, func(ws string) error {
			_, err := runExtCfg(t, cfgHome, ws, "update")
			return err
		})
	})
}

// A file that moves to an extension the same run renamed stays: the later one,
// which drops it, sees that the renamed one has it.
func TestFileMovesToARenamedExtension(t *testing.T) {
	requireGit(t)
	manifest := func(name, version string, notes ...string) string {
		list := make([]string, len(notes))
		for i, n := range notes {
			list[i] = fmt.Sprintf(`{ "src": "notes/%[1]s.md", "dest": "notes/%[1]s.md" }`, n)
		}
		return fmt.Sprintf(`{ "manifest": 2, "name": %q, "version": %q, "description": "notes", "contributes": { "notes": [%s] } }`, name, version, strings.Join(list, ", "))
	}
	cfgHome, base := t.TempDir(), newWorkspace(t)
	a := installRepo(t, cfgHome, base, manifest("aa", "1.0.0", "a"))
	b := installRepo(t, cfgHome, base, manifest("bb", "1.0.0", "b", "shared"))
	releaseExtRepo(t, a, manifest("cg-aa", "2.0.0", "a", "shared"))
	releaseExtRepo(t, b, manifest("bb", "2.0.0", "b"))
	for name, run := range map[string]func(ws string) (string, error){
		"update": func(ws string) (string, error) { return runExtCfg(t, cfgHome, ws, "update") },
		"init": func(ws string) (string, error) {
			recordedAt(t, ws, "aa", "")
			recordedAt(t, ws, "bb", "")
			return quietInit(t, t.TempDir(), ws)
		},
	} {
		ws := copyWorkspace(t, base)
		if out, err := run(ws); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		mustExist(t, filepath.Join(ws, "notes", "shared.md"))
		if led, err := extension.LoadLedger(ws, "cg-aa"); err != nil || led == nil || !slices.Contains(led.Notes, "notes/shared.md") {
			t.Errorf("%s: ledger %+v, %v", name, led, err)
		}
	}
}

// C5: what cg refuses, with the reason, and nothing changed.
func TestRenameRefused(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	edit := func(t *testing.T, ws string, change func(cfg *workspace.Config)) {
		t.Helper()
		cfg, err := workspace.Detect(ws)
		if err != nil {
			t.Fatal(err)
		}
		change(cfg)
		if err := cfg.Save(ws); err != nil {
			t.Fatal(err)
		}
	}
	refused := func(t *testing.T, ws string, args []string, parts ...string) {
		t.Helper()
		before := files(t, ws)
		out, err := runExtCfg(t, c.cfgHome, ws, args...)
		wantConflict(t, err, out, parts...)
		sameFiles(t, strings.Join(args, " "), files(t, ws), before)
	}
	t.Run("both installed", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		edit(t, ws, func(cfg *workspace.Config) {
			e := *findRef(cfg.Extensions, "tool")
			e.Name = "cg-tool"
			cfg.UpsertExtension(&e)
		})
		for _, args := range [][]string{{"update"}, {"update", "tool"}, {"install", c.repo, "--force"}} {
			refused(t, ws, args, `"tool" is now called "cg-tool", and both are installed`, "`cg extension remove tool`, then `cg extension update cg-tool`")
		}
		mustRunExt(t, c.cfgHome, ws, "remove", "tool")
		if err := os.Remove(filepath.Join(ws, "notes", "tool-b.md")); err != nil { // edited, so it was kept
			t.Fatal(err)
		}
		mustRunExt(t, c.cfgHome, ws, "update", "cg-tool")
	})
	t.Run("listed twice", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		edit(t, ws, func(cfg *workspace.Config) {
			cfg.Extensions = append(cfg.Extensions, *findRef(cfg.Extensions, "tool"))
		})
		for _, args := range [][]string{{"update", "tool"}, {"install", c.repo}} {
			refused(t, ws, args, `lists "tool" 2 times`)
		}
	})
	t.Run("text under both names", func(t *testing.T) {
		for rel, block := range map[string]string{
			"CLAUDE.md":      "<!-- ext:cg-tool:section:start=rules -->\nx\n<!-- ext:cg-tool:section:end=rules -->\n",
			".gitignore":     "# ext:cg-tool:gitignore:start=gone\nx\n# ext:cg-tool:gitignore:end=gone\n",
			"notes/INDEX.md": "<!-- ext:cg-tool:index:start -->\nx\n<!-- ext:cg-tool:index:end -->\n",
		} {
			ws := copyWorkspace(t, c.ws)
			p := filepath.Join(ws, filepath.FromSlash(rel))
			mustWrite(t, p, readFile(t, p)+block)
			refused(t, ws, []string{"update"}, rel, "two names", "ext:tool:", "ext:cg-tool:")
		}
	})
	t.Run("another name", func(t *testing.T) {
		ws, repo := copyWorkspace(t, c.ws), makeExtRepo(t, commandsManifest("plain", "1.0.0", "plain"))
		mustRunExt(t, c.cfgHome, ws, "install", repo)
		releaseExtRepo(t, repo, commandsManifest("cg-other", "2.0.0", "plain"))
		refused(t, ws, []string{"update"}, `"cg-other"`, `"plain"`, "cg extension remove plain")
	})
	t.Run("a source that may not", func(t *testing.T) {
		serveAs(t, map[string]string{otherRepoURL: c.repo})
		ws := copyWorkspace(t, c.ws)
		recordedFrom(t, ws, "tool")
		refused(t, ws, []string{"update"}, `"cg-tool"`, otherRepoURL, "names starting with cg- are for cg's own", "cg extension remove tool")
		refused(t, ws, []string{"install", otherRepoURL, "--switch-source"}, `"cg-tool"`, otherRepoURL)
	})
	t.Run("no ledger", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		p := extension.LedgerPath(ws, "tool")
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"update"}, {"install", c.repo, "--force"}} {
			refused(t, ws, args, `"tool" is now called "cg-tool"`, ".cg/ext/tool.json is missing", "from git")
		}
		if err := os.Symlink("nothing.json", p); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
		for _, args := range [][]string{{"update"}, {"install", c.repo, "--force"}} {
			out, err := runExtCfg(t, c.cfgHome, ws, args...)
			wantConflict(t, err, out, ".cg/ext/tool.json", "leads to nothing", "from git")
			if cfg, err := workspace.Detect(ws); err != nil || findRef(cfg.Extensions, "tool") == nil {
				t.Errorf("tool is no longer recorded: %v", err)
			}
		}
	})
	t.Run("a ledger that leads outside", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		p := extension.LedgerPath(ws, "tool")
		away := filepath.Join(t.TempDir(), "tool.json")
		mustWrite(t, away, readFile(t, p))
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(away, p); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
		refused(t, ws, []string{"update"}, ".cg/ext/tool.json", "outside the workspace")
	})
	t.Run("the old version", func(t *testing.T) {
		ws := copyWorkspace(t, c.ws)
		mustRunExt(t, c.cfgHome, ws, "update")
		first, err := gitx.Run(context.Background(), c.repo, "rev-list", "--max-parents=0", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		refused(t, ws, []string{"install", c.repo, "--ref", strings.TrimSpace(first), "--force", "--switch-source"}, `"tool"`, `an old version of "cg-tool"`, "cg extension remove cg-tool")
	})
}

// C1, B4: cg-x from another source or another folder is an extension of its
// own, also with --switch-source.
func TestNoRenameFromAnotherPlace(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	installRepo(t, cfgHome, ws, commandsManifest("demo", "1.0.0", "demo"))
	mustRunExt(t, cfgHome, ws, "install", makeExtRepo(t, commandsManifest("cg-demo", "1.0.0", "other")), "--switch-source")
	mono := makeMonorepo(t, map[string]string{"a": commandsManifest("tool", "1.0.0", "a"), "b": commandsManifest("cg-tool", "1.0.0", "b")})
	mustRunExt(t, cfgHome, ws, "install", mono, "--path", "a")
	mustRunExt(t, cfgHome, ws, "install", mono, "--path", "b")
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo", "cg-demo", "tool", "cg-tool"} {
		if findRef(cfg.Extensions, name) == nil {
			t.Errorf("%s isn't installed", name)
		}
	}
}

// C7: a ledger left under the old name goes with the next install, update or
// removal, so nobody else's extension of that name takes it over. One that
// belongs to an installed extension stays.
func TestLeftoverLedgerGoes(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	old := readFile(t, extension.LedgerPath(c.ws, "tool"))
	mustRunExt(t, c.cfgHome, c.ws, "update")
	for name, args := range map[string][]string{
		"update":                 {"update"},
		"update of another":      {"update", "other"},
		"install of another":     {"install", c.other},
		"removal of another":     {"remove", "other"},
		"someone else's tool":    {"install", makeExtRepo(t, commandsManifest("tool", "1.0.0", "their"))},
		"removal of the new one": {"remove", "cg-tool"},
	} {
		t.Run(name, func(t *testing.T) {
			ws := copyWorkspace(t, c.ws)
			mustWrite(t, extension.LedgerPath(ws, "tool"), old)
			mustRunExt(t, c.cfgHome, ws, args...)
			led, err := extension.LoadLedger(ws, "tool")
			if err != nil {
				t.Fatal(err)
			}
			if theirs := name == "someone else's tool"; theirs != (led != nil) || theirs && len(led.Hooks) > 0 {
				t.Errorf("the ledger of tool is %+v", led)
			}
			if theirs := name == "someone else's tool"; theirs {
				before := files(t, ws)
				mustRunExt(t, c.cfgHome, ws, "update", "other")
				sameFiles(t, "with both installed", files(t, ws), before)
			}
		})
	}
}

// A file there that isn't one stays, with a warning, and the command goes on.
func TestLeftoverThatIsNoLedgerIsReported(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	mustRunExt(t, c.cfgHome, c.ws, "update")
	p := extension.LedgerPath(c.ws, "tool")
	mustWrite(t, p, "mine\n")
	for _, args := range [][]string{{"update"}, {"install", c.other}, {"remove", "other"}} {
		if out := mustRunExt(t, c.cfgHome, c.ws, args...); !strings.Contains(out, "warning: .cg/ext/tool.json stays") {
			t.Errorf("%v: no warning:\n%s", args, out)
		}
		if got := readFile(t, p); got != "mine\n" {
			t.Errorf("%v: %q", args, got)
		}
	}
}

// C9: until someone updates, the old name works.
// D1: afterwards the commands that take a name give the new one.
func TestOldNameBeforeAndAfter(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	if out := mustRunExt(t, c.cfgHome, c.ws, "list"); strings.Contains(out, "won't run") || !strings.Contains(out, "tool") {
		t.Errorf("before: %s", out)
	}
	if got := ensureGitHooks(context.Background(), c.ws); len(got) > 0 {
		t.Errorf("before: its git hook isn't approved: %v", got)
	}
	mustRunExt(t, c.cfgHome, c.ws, "update")
	before := files(t, c.ws)
	for _, args := range [][]string{{"remove", "tool"}, {"update", "tool"}, {"diff", "tool", "notes/tool-b.md"}, {"resolve", "tool", "notes/tool-b.md", "--keep"}} {
		out, err := runExtCfg(t, c.cfgHome, c.ws, args...)
		wantConflict(t, err, out, `"tool" is not installed`, `"cg-tool" is; use that name`)
	}
	if _, err := runExtCfg(t, c.cfgHome, c.ws, "remove", "nothing"); err == nil || strings.Contains(err.Error(), "use that name") {
		t.Errorf("remove nothing: %v", err)
	}
	sameFiles(t, "after the refusals", files(t, c.ws), before)
}

// Every reader of an installed extension's ledger goes through EntryLedger,
// which knows its name during a rename.
func TestLedgersAreReadThroughEntryLedger(t *testing.T) {
	seen := 0
	for _, top := range []string{".", filepath.Join("..", "internal")} {
		err := filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || p == filepath.Join("..", "internal", "extension", "ledger.go") {
				return err
			}
			seen++
			for i, line := range strings.Split(readFile(t, p), "\n") {
				if code, _, _ := strings.Cut(line, "//"); strings.Contains(code, "LoadLedger(") {
					t.Errorf("%s:%d reads a ledger with LoadLedger; use EntryLedger", p, i+1)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen < 50 {
		t.Errorf("only %d source files found", seen)
	}
}

// A clone from before the store is keyed by name, so a renamed extension's has
// the old one. Another source's clone of that name isn't touched.
func TestPurgeFindsTheCloneUnderTheOldName(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	mustRunExt(t, c.cfgHome, c.ws, "update")
	clone := filepath.Join(filepath.Dir(legacyCloneDir(c.cfgHome)), "tool")
	for _, tc := range []struct {
		from string
		gone bool
	}{{c.repo, true}, {makeExtRepo(t, commandsManifest("tool", "1.0.0", "tool")), false}} {
		if _, err := gitx.Run(context.Background(), "", "clone", "--quiet", tc.from, clone); err != nil {
			t.Fatal(err)
		}
		if !tc.gone {
			// The question is about the clone, whatever repository git is told of.
			other := filepath.Join(t.TempDir(), "clone")
			if _, err := gitx.Run(context.Background(), "", "clone", "--quiet", c.repo, other); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
		}
		if out := mustRunExt(t, c.cfgHome, copyWorkspace(t, c.ws), "remove", "cg-tool"); strings.Contains(out, "legacy clone left") != tc.gone {
			t.Errorf("from %s: %s", tc.from, out)
		}
		mustRunExt(t, c.cfgHome, copyWorkspace(t, c.ws), "remove", "--purge", "cg-tool")
		if _, err := os.Stat(clone); os.IsNotExist(err) != tc.gone {
			t.Errorf("from %s: %v", tc.from, err)
		}
	}
	// A clone that names no origin, while the user's settings do.
	if _, err := gitx.RunClean(context.Background(), clone, "remote", "remove", "origin"); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(t.TempDir(), "gitconfig")
	mustWrite(t, global, fmt.Sprintf("[remote \"origin\"]\n\turl = %q\n", c.repo))
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	mustRunExt(t, c.cfgHome, copyWorkspace(t, c.ws), "remove", "--purge", "cg-tool")
	mustExist(t, clone)
}

// After a cut-off cg init, what the docs say finishes it, also for skill files
// that git ignores, which an update doesn't write again.
func TestFinishAStoppedInit(t *testing.T) {
	requireGit(t)
	c := newRenameCase(t)
	mustRunExt(t, c.cfgHome, c.ws, "update")
	ignore := filepath.Join(c.ws, ".gitignore")
	mustWrite(t, ignore, readFile(t, ignore)+".claude/skills/\n")
	want := files(t, c.ws)
	ws, home := copyWorkspace(t, c.ws), t.TempDir()
	for _, dir := range []string{"hooks", "skills"} {
		if err := os.RemoveAll(filepath.Join(ws, ".claude", dir)); err != nil {
			t.Fatal(err)
		}
	}
	if !stopAt(t, 1, func() { _, _ = runInitForce(t, home, ws) }) {
		t.Fatal("cg init changed nothing")
	}
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", home)
	source := extension.SourceRoot(findRef(cfg.Extensions, "cg-tool"))
	mustExist(t, source) // so the next cg init takes it for restored
	if err := os.RemoveAll(source); err != nil {
		t.Fatal(err)
	}
	if out, err := runInitForce(t, home, ws); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := files(t, ws)
	for rel, body := range want {
		if (strings.HasPrefix(rel, ".claude/hooks/") || strings.HasPrefix(rel, ".claude/skills/")) && strings.Contains(rel, "tool") && got[rel] != body {
			t.Errorf("%s: %q, want %q", rel, got[rel], body)
		}
	}
}
