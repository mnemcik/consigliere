package templates

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// A shared or cloned workspace can carry files someone else wrote, an
// executable included. A shipped command or skill must therefore never tell
// the agent to run a program from a path inside the workspace: the agent
// would run whatever was committed there, with the user's rights.

var (
	fencePattern      = regexp.MustCompile("(?s)```[^\n]*\n(.*?)```")
	inlineCodePattern = regexp.MustCompile("`([^`\n]+)`")
	commandSeparator  = regexp.MustCompile(`&&|\|\||[;|\n]|\$\(`)
	envAssignment     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// interpreters run the program named by their first argument.
var interpreters = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "source": true, ".": true,
	"python": true, "python3": true, "node": true, "ruby": true, "perl": true,
	"pwsh": true, "powershell": true,
}

// prefixes run the command that follows them.
var prefixes = map[string]bool{"exec": true, "command": true, "env": true, "sudo": true, "nohup": true, "time": true}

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
// is written to be run: starting with ./ or ../, or followed by arguments.
func workspaceProgram(code string, strict bool) string {
	for _, cmd := range commandSeparator.Split(code, -1) {
		words := strings.Fields(cmd)
		for len(words) > 0 && (envAssignment.MatchString(words[0]) || prefixes[words[0]]) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		first := words[0]
		if interpreters[first] && len(words) > 1 && workspacePath(words[1]) {
			return strings.TrimSpace(cmd)
		}
		if !workspacePath(first) {
			continue
		}
		bare := strings.Trim(first, `"'`)
		if strict || len(words) > 1 || strings.HasPrefix(bare, "./") || strings.HasPrefix(bare, "../") ||
			strings.HasPrefix(bare, `.\`) || strings.HasPrefix(bare, `..\`) {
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
		body := fencePattern.FindStringSubmatch(block)[1]
		if hit := workspaceProgram(body, true); hit != "" {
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

// TestShippedCommandsRunNoWorkspaceProgram fails if any shipped slash command
// or skill tells the agent to run a program from a path inside the workspace.
func TestShippedCommandsRunNoWorkspaceProgram(t *testing.T) {
	checked := 0
	for _, root := range []string{"commands", "skills"} {
		err := fs.WalkDir(FS, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
				return err
			}
			data, err := fs.ReadFile(FS, p)
			if err != nil {
				return err
			}
			checked++
			for _, hit := range findWorkspacePrograms(string(data)) {
				t.Errorf("%s runs a program from inside the workspace: %q", p, hit)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	if checked == 0 {
		t.Fatal("no shipped command or skill was checked")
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
	}
	for _, doc := range good {
		if hits := findWorkspacePrograms(doc); len(hits) != 0 {
			t.Errorf("false positive in %q: %q", doc, hits)
		}
	}
}
