package templates

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// A shared or cloned workspace can carry files someone else wrote, an
// executable included. Shipped text the agent follows (commands, skills,
// notes, the workspace CLAUDE.md and every other embedded Markdown file)
// must therefore never tell it to run a program from a path inside the
// workspace: the agent would run whatever was committed there, with the
// user's rights.

var (
	// A fence opens with three or more backticks or tildes and closes with
	// the same character; groups 2 and 3 (backticks) or 5 and 6 (tildes) are
	// the info string and the body.
	fencePattern      = regexp.MustCompile("(?s)(?:\\A|\n)[ \t]*(```+)([^\n]*)\n(.*?)\n[ \t]*```+|(?:\\A|\n)[ \t]*(~~~+)([^\n]*)\n(.*?)\n[ \t]*~~~+")
	inlineCodePattern = regexp.MustCompile("`([^`\n]+)`")
	commandSeparator  = regexp.MustCompile("&&|\\|\\||[;|&\n`]|\\$\\(")
	duration          = regexp.MustCompile(`^[0-9.]+[smhd]?$`)
	runnableSuffix    = regexp.MustCompile(`(?i)\.(sh|bash|zsh|py|rb|pl|js|ps1|exe|bat|cmd)$`)
	binSegment        = regexp.MustCompile(`(^|[/\\])bin[/\\]`)
	envAssignment     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// shellFences are the info strings of fences that hold commands to run. In
// any other fence (output samples, file listings, JSON) only the forms that
// count in an inline code span count.
var shellFences = map[string]bool{
	"bash": true, "sh": true, "shell": true, "zsh": true, "console": true,
	"powershell": true, "pwsh": true, "ps1": true, "cmd": true, "bat": true,
}

// interpreters run the program or script named by their first argument
// that isn't an option (for `go run`, `deno run` and the like, after the
// subcommand).
var interpreters = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "source": true, ".": true,
	"python": true, "python3": true, "node": true, "ruby": true, "perl": true,
	"pwsh": true, "powershell": true, "npx": true, "go": true, "deno": true, "bun": true,
}

// subcommands are skipped after an interpreter: `go run ./tool`.
var subcommands = map[string]bool{"run": true, "exec": true}

// prefixes run the command that follows them, after their own options.
var prefixes = map[string]bool{
	"exec": true, "command": true, "env": true, "sudo": true, "nohup": true, "time": true,
	"xargs": true, "timeout": true, "watch": true,
	"if": true, "while": true, "until": true, "then": true, "do": true, "else": true, "!": true, "{": true, "(": true,
}

// skipOptions drops leading option words, such as -x or --flag.
func skipOptions(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		words = words[1:]
	}
	return words
}

// workspacePath reports whether word names a path that may lie inside the
// workspace: any relative path, including one under a variable such as
// "$CLAUDE_PROJECT_DIR"/... . Absolute paths and paths under the home folder
// are outside the workspace; a bare name is looked up on PATH.
func workspacePath(word string) bool {
	word = strings.Trim(word, `"'`)
	if !strings.ContainsAny(word, `/\`) {
		return false
	}
	return !strings.HasPrefix(word, "/") && !strings.HasPrefix(word, "~")
}

// workspaceProgram returns the first command in code that runs a program from
// a path inside the workspace, or "". strict is true for a fenced block,
// where every command word counts. In an inline code span a lone relative
// path is usually a file name mentioned in prose, so it counts only when it
// is written to be run: starting with ./ or ../, followed by arguments,
// ending in a script or program suffix, or under a bin folder.
func workspaceProgram(code string, strict bool) string {
	for _, cmd := range commandSeparator.Split(code, -1) {
		words := strings.Fields(cmd)
		for len(words) > 0 && (envAssignment.MatchString(words[0]) || prefixes[words[0]]) {
			prefix := words[0]
			words = skipOptions(words[1:])
			if prefix == "timeout" && len(words) > 0 && duration.MatchString(words[0]) {
				words = words[1:]
			}
		}
		if len(words) == 0 {
			continue
		}
		first := words[0]
		if interpreters[first] {
			args := skipOptions(words[1:])
			if len(args) > 0 && subcommands[args[0]] {
				args = skipOptions(args[1:])
			}
			if len(args) > 0 && workspacePath(args[0]) {
				return strings.TrimSpace(cmd)
			}
			continue
		}
		if !workspacePath(first) {
			continue
		}
		bare := strings.Trim(first, `"'`)
		if strict || len(words) > 1 || strings.HasPrefix(bare, "./") || strings.HasPrefix(bare, "../") ||
			strings.HasPrefix(bare, `.\`) || strings.HasPrefix(bare, `..\`) ||
			runnableSuffix.MatchString(bare) || binSegment.MatchString(bare) {
			return strings.TrimSpace(cmd)
		}
	}
	return ""
}

// findWorkspacePrograms returns every command in a Markdown document that
// runs a program from a path inside the workspace.
func findWorkspacePrograms(doc string) []string {
	var found []string
	rest := fencePattern.ReplaceAllStringFunc(doc, func(block string) string {
		m := fencePattern.FindStringSubmatch(block)
		info, body := m[2], m[3]
		if m[4] != "" {
			info, body = m[5], m[6]
		}
		lang := strings.ToLower(strings.Fields(info + " x")[0])
		if hit := workspaceProgram(body, shellFences[lang]); hit != "" {
			found = append(found, hit)
		}
		return ""
	})
	for _, m := range inlineCodePattern.FindAllStringSubmatch(rest, -1) {
		if hit := workspaceProgram(m[1], false); hit != "" {
			found = append(found, hit)
		}
	}
	return found
}

// TestShippedTextRunsNoWorkspaceProgram fails if any embedded Markdown file
// (slash commands, skills, notes, the workspace CLAUDE.md, item templates)
// tells the agent to run a program from a path inside the workspace.
func TestShippedTextRunsNoWorkspaceProgram(t *testing.T) {
	checked := map[string]bool{}
	err := fs.WalkDir(FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := fs.ReadFile(FS, p)
		if err != nil {
			return err
		}
		checked[p] = true
		for _, hit := range findWorkspacePrograms(string(data)) {
			t.Errorf("%s runs a program from inside the workspace: %q", p, hit)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded FS: %v", err)
	}
	for _, p := range []string{"commands/match-project.md", "skills/wrap/SKILL.md", "workspace/CLAUDE.md"} {
		if !checked[p] {
			t.Errorf("%s was not checked", p)
		}
	}
}

func TestFindWorkspacePrograms(t *testing.T) {
	bad := []string{
		"```bash\n./.cg/bin/cg match $ARGUMENTS\n```",
		"```bash\n./.cg/bin/cg init $ARGUMENTS\n```",
		"If `cg` is not on PATH, try the workspace-local binary `./.cg/bin/cg sync`.",
		"```bash\n.cg/bin/cg sync\n```",
		"```sh\ncd x && scripts/run.sh --all\n```",
		"Run `bash scripts/setup.sh` first.",
		"Run `python3 tools/check.py` first.",
		"Run `\"$CLAUDE_PROJECT_DIR\"/.claude/hooks/x.sh arg`.",
		"Run `FOO=1 ./tool`.",
		"Run `.\\.cg\\bin\\cg.exe sync`.",
		"```bash\necho \"$(./bin/helper)\"\n```",
		"~~~sh\n./x run\n~~~",
		"````bash\n./x run\n````",
		"```bash\nbash -x scripts/x.sh\n```",
		"```bash\nsudo -E ./x\n```",
		"```bash\nenv -i ./x\n```",
		"```bash\nbash -c ./x\n```",
		"```bash\ngo run ./tools/x\n```",
		"Run `npx ./tool`.",
		"```bash\nif [ -x ./x ]; then ./x; fi\n```",
		"```bash\nls | xargs .cg/bin/cg\n```",
		"```\n./.cg/bin/cg sync\n```",
		"Run `scripts/area-tags.sh` to list them.",
		"If `cg` is missing, run `.cg/bin/cg`.",
		"```sh\nif ./bin/check; then cg sync; fi\n```",
		"```sh\nfor f in *; do ./x \"$f\"; done\n```",
		"```sh\ncg a & ./bin/helper\n```",
		"```sh\necho `./bin/helper`\n```",
		"```sh\ntimeout 5 ./x\n```",
		"```sh\nsh -c './x'\n```",
	}
	for _, doc := range bad {
		if len(findWorkspacePrograms(doc)) == 0 {
			t.Errorf("not caught: %q", doc)
		}
	}
	good := []string{
		"```bash\ncg match $ARGUMENTS\n```",
		"The badge file is `.claude/session-context/<session_id>.json`.",
		"```bash\n~/.local/bin/cg sync\n/usr/local/bin/cg sync\n```",
		"Never run a `cg` binary from inside the workspace.",
		"```\nMATCH: {project-name}\nPATH: projects/{folder-slug}/\n```",
		"Build it with `go install github.com/mnemcik/consigliere@latest`.",
		"```\nprojects/foo/README.md\nprojects/\n  foo/\n```",
		"```text\nareas/home.md\n```",
		"```bash\ngo test ./...\n```",
	}
	for _, doc := range good {
		if hits := findWorkspacePrograms(doc); len(hits) != 0 {
			t.Errorf("false positive in %q: %q", doc, hits)
		}
	}
}
