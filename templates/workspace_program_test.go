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

// shells run their first argument as a script, or with -c (-Command) their
// argument as a command line.
var shells = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "source": true, ".": true, "pwsh": true, "powershell": true,
}

// interpreters run the script or module named by their first argument that
// isn't an option. runners do so after a run subcommand: `go run .`.
var (
	interpreters = map[string]bool{"python": true, "python3": true, "node": true, "ruby": true, "perl": true, "npx": true}
	runners      = map[string]bool{"go": true, "deno": true, "bun": true}
)

// prefixes run the command that follows them, after their own options.
// Shell keywords and console prompts count as prefixes too.
var prefixes = map[string]bool{
	"exec": true, "command": true, "env": true, "sudo": true, "nohup": true, "time": true,
	"xargs": true, "timeout": true, "watch": true,
	"if": true, "elif": true, "while": true, "until": true, "then": true, "do": true, "else": true,
	"!": true, "{": true, "(": true, "$": true, "%": true, ">": true, "PS>": true,
}

// valuedOptions are the prefix options that take the next word as a value.
var valuedOptions = map[string]map[string]bool{
	"sudo":    {"-u": true, "-g": true, "-C": true, "-D": true, "-h": true, "-p": true, "-r": true, "-t": true, "-U": true},
	"env":     {"-u": true, "-C": true, "-S": true},
	"timeout": {"-s": true, "-k": true},
	"watch":   {"-n": true},
	"xargs":   {"-n": true, "-I": true, "-L": true, "-P": true, "-d": true, "-E": true, "-s": true, "-a": true},
}

// skipOptions drops leading option words, such as -x or --flag, and the
// value of each one listed in valued.
func skipOptions(words []string, valued map[string]bool) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		if valued[words[0]] && len(words) > 1 {
			words = words[1:]
		}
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

// workspaceArg reports whether an interpreter's script argument may lie in
// the workspace. The interpreter resolves it against the current folder, so
// a bare name (`setup.sh`, `.`) counts; an absolute or home path, a URL, a
// versioned module or package (`…@latest`) and an option don't.
func workspaceArg(word string) bool {
	word = strings.Trim(word, `"'`)
	switch {
	case word == "", strings.HasPrefix(word, "-"), strings.HasPrefix(word, "/"), strings.HasPrefix(word, "~"),
		strings.HasPrefix(word, "$HOME"), strings.Contains(word, "://"), strings.Contains(word, "@"):
		return false
	}
	return true
}

// workspaceProgram returns the first command in code that runs a program from
// a path inside the workspace, or "". strict is true for a shell fence,
// where every command word counts. In an inline code span or another fence a
// lone relative path is usually a file name mentioned in prose, so it counts
// only when it is written to be run: starting with ./ or ../, followed by
// arguments, ending in a script or program suffix, or under a bin folder
// (a folder path ending in / doesn't count).
func workspaceProgram(code string, strict bool) string {
	for _, cmd := range commandSeparator.Split(code, -1) {
		if programIn(strings.Fields(cmd), strict) {
			return strings.TrimSpace(cmd)
		}
	}
	return ""
}

func programIn(words []string, strict bool) bool {
	for len(words) > 0 && (envAssignment.MatchString(words[0]) || prefixes[words[0]]) {
		prefix := words[0]
		words = skipOptions(words[1:], valuedOptions[prefix])
		if prefix == "timeout" && len(words) > 0 && duration.MatchString(words[0]) {
			words = words[1:]
		}
	}
	if len(words) == 0 {
		return false
	}
	first := words[0]
	switch {
	case shells[first]:
		args := words[1:]
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			if opt := strings.ToLower(args[0]); opt == "-c" || opt == "-command" {
				line := strings.Trim(strings.Join(args[1:], " "), `"'`)
				return workspaceProgram(line, true) != ""
			}
			args = args[1:]
		}
		return len(args) > 0 && workspaceArg(args[0])
	case interpreters[first]:
		args := words[1:]
		for len(args) > 0 && strings.HasPrefix(args[0], "-") {
			if args[0] == "-m" && len(args) > 1 {
				return workspaceArg(args[1])
			}
			args = args[1:]
		}
		return len(args) > 0 && workspaceArg(args[0])
	case runners[first]:
		args := skipOptions(words[1:], nil)
		if len(args) == 0 || args[0] != "run" {
			return false
		}
		args = skipOptions(args[1:], nil)
		return len(args) > 0 && workspaceArg(args[0])
	}
	if !workspacePath(first) {
		return false
	}
	bare := strings.Trim(first, `"'`)
	return strict || len(words) > 1 || strings.HasPrefix(bare, "./") || strings.HasPrefix(bare, "../") ||
		strings.HasPrefix(bare, `.\`) || strings.HasPrefix(bare, `..\`) || runnableSuffix.MatchString(bare) ||
		(binSegment.MatchString(bare) && !strings.HasSuffix(bare, "/") && !strings.HasSuffix(bare, `\`))
}

// fence is one fenced code block: its info string's first word, lowercased,
// and its body.
type fence struct{ lang, body string }

// fenceRun returns the length of the run of c that line starts with.
func fenceRun(line string, c byte) int {
	n := 0
	for n < len(line) && line[n] == c {
		n++
	}
	return n
}

// splitFences separates a Markdown document into its fenced code blocks and
// the rest of the text. A fence opens with a line starting with three or
// more backticks or tildes and closes with a line holding only a run of the
// same character at least as long; one left open runs to the end.
func splitFences(doc string) (fences []fence, rest string) {
	var out strings.Builder
	var body strings.Builder
	var open bool
	var char byte
	var width int
	var lang string
	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimRight(strings.TrimLeft(line, " \t"), "\r")
		if open {
			if n := fenceRun(trimmed, char); n >= width && strings.TrimSpace(trimmed[n:]) == "" {
				fences = append(fences, fence{lang, body.String()})
				open = false
				continue
			}
			body.WriteString(trimmed + "\n")
			continue
		}
		for _, c := range []byte{'`', '~'} {
			n := fenceRun(trimmed, c)
			info := trimmed[n:]
			if n < 3 || (c == '`' && strings.Contains(info, "`")) {
				continue
			}
			open, char, width = true, c, n
			lang = strings.ToLower(strings.Fields(info + " x")[0])
			body.Reset()
			break
		}
		if !open {
			out.WriteString(line + "\n")
		}
	}
	if open {
		fences = append(fences, fence{lang, body.String()})
	}
	return fences, out.String()
}

// findWorkspacePrograms returns every command in a Markdown document that
// runs a program from a path inside the workspace.
func findWorkspacePrograms(doc string) []string {
	var found []string
	fences, rest := splitFences(doc)
	for _, f := range fences {
		if hit := workspaceProgram(f.body, shellFences[f.lang]); hit != "" {
			found = append(found, hit)
		}
	}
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
		"```\n```\nSome text\n```bash\n./x\n```\n",
		"```bash\n```\ntext\n```bash\n./x\n```",
		"```bash\n./x run\n",
		"````markdown\n```bash\nls\n```\n```bash\n./x\n```\n````",
		"Run `bash setup.sh` first.",
		"```bash\npython3 check.py\n```",
		"```bash\npython3 -m tools.check\n```",
		"```bash\ngo run .\n```",
		"```console\n$ ./.cg/bin/cg sync\n```",
		"```sh\nif cg a; then cg b; elif ./bin/check; then cg c; fi\n```",
		"```sh\nsudo -u root ./x\n```",
		"```sh\nwatch -n 5 ./x\n```",
		"```sh\ntimeout -s KILL 5 ./x\n```",
		"```sh\nenv -u VAR ./x\n```",
		"```sh\nxargs -n 1 ./x\n```",
		"```powershell\npwsh -Command \"./x.ps1\"\n```",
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
		"```bash\nbash -c 'cg sync'\n```",
		"The binaries live in `.cg/bin/` or `bin/`.",
		"```bash\ngo run github.com/mnemcik/consigliere@latest\n```",
		"```bash\nsource ~/.zshrc\n```",
		"Use ```` ``` ```` fences, then run `cg sync`.",
	}
	for _, doc := range good {
		if hits := findWorkspacePrograms(doc); len(hits) != 0 {
			t.Errorf("false positive in %q: %q", doc, hits)
		}
	}
}
