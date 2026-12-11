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
//
// The check is a heuristic over shell-like text, not a shell parser. It
// reads fenced code blocks and inline code spans, splits them into commands
// (on ;, &, |, &&, ||, newlines, $( and backticks), and reports a command
// when:
//   - its command word is a relative path: always in a shell fence; in an
//     inline span or another fence only when the path starts with ./ or ../,
//     has arguments, ends in a script or program suffix, or is under a bin
//     folder (a lone file name in prose is not a command);
//   - it starts with a wrapper (sudo, env, timeout, xargs, nice, …) or an
//     interpreter (sh, bash, pwsh, python, node, ruby, perl, npx, bun, deno,
//     go run) and any later word looks like a workspace path: a relative
//     path, a word with a script suffix, or . / .. as the first argument
//     that isn't an option. Options and their values are not interpreted, so
//     a quoted command line (sh -c, env -S) is covered too.
// It errs towards reporting: a false report fails the test loudly and the
// text can be reworded, while a miss would ship. A module named with
// python -m counts too, since Python looks it up in the current folder first.
// Not covered: a script named without a path or suffix (bash setup), test
// and task runners (go test, bun test, deno test, make, npm run, deno task,
// go generate), which run the project's own code by design, npx package names (npm can resolve them to the
// workspace's node_modules/.bin, but every npx use would then fail) and code
// inside an interpreter's -c or -e string that loads a file.

var (
	inlineCodePattern = regexp.MustCompile("`([^`\n]+)`")
	commandSeparator  = regexp.MustCompile("&&|\\|\\||[;|&\n`]|\\$\\(")
	runnableSuffix    = regexp.MustCompile(`(?i)\.(sh|bash|zsh|py|rb|pl|js|mjs|cjs|ts|mts|cts|tsx|jsx|ps1|exe|bat|cmd)$`)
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

// interpreters run a script or module named on their command line.
var interpreters = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "source": true, ".": true, "pwsh": true, "powershell": true,
	"python": true, "python3": true, "node": true, "ruby": true, "perl": true, "npx": true,
	"bun": true, "deno": true,
}

// wrappers run the command that follows them, after their own options.
var wrappers = map[string]bool{
	"exec": true, "command": true, "env": true, "sudo": true, "nohup": true, "time": true, "nice": true,
	"xargs": true, "timeout": true, "watch": true,
}

// keywords and console prompts come before a command word.
var keywords = map[string]bool{
	"if": true, "elif": true, "while": true, "until": true, "then": true, "do": true, "else": true,
	"!": true, "{": true, "(": true, "$": true, "%": true, ">": true, "PS>": true,
}

// psPrompt is a PowerShell prompt such as `PS C:\Program Files> `.
var psPrompt = regexp.MustCompile(`^\s*PS [^>]*>\s*`)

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

// pathLike reports whether an argument of a wrapper or interpreter looks
// like a file in the workspace: a relative path or a name with a script
// suffix. URLs, versioned modules or packages (…@latest), absolute and home
// paths and options don't count.
func pathLike(word string) bool {
	word = strings.Trim(word, "\"'()`;")
	if i := strings.IndexByte(word, '='); i >= 0 { // --opt=value, VAR=value
		return pathLike(word[i+1:])
	}
	switch {
	case word == "", strings.HasPrefix(word, "-"), strings.HasPrefix(word, "/"), strings.HasPrefix(word, "~"),
		strings.HasPrefix(word, "$HOME"), strings.Contains(word, "://"), strings.Contains(word, "@"):
		return false
	}
	return strings.ContainsAny(word, `/\`) || runnableSuffix.MatchString(word)
}

// workspaceProgram returns the first command in code that runs a program from
// a path inside the workspace, or "". strict is true for a shell fence. See
// the comment at the top of this file for what counts.
func workspaceProgram(code string, strict bool) string {
	for _, cmd := range commandSeparator.Split(code, -1) {
		cmd = psPrompt.ReplaceAllString(cmd, "")
		if programIn(strings.Fields(cmd), strict) {
			return strings.TrimSpace(cmd)
		}
	}
	return ""
}

func programIn(words []string, strict bool) bool {
	for len(words) > 0 && (keywords[words[0]] || envAssignment.MatchString(words[0])) {
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	first := words[0]
	if wrappers[first] || interpreters[first] || first == "go" && len(words) > 1 && words[1] == "run" {
		args := words[1:]
		if first == "go" {
			args = words[2:]
		}
		firstArg := true
		for i, w := range args {
			bare := strings.Trim(w, `"'`)
			if strings.HasPrefix(first, "python") && strings.HasPrefix(bare, "-m") {
				if len(bare) > 2 || i+1 < len(args) {
					return true // python -m <module>
				}
			}
			if pathLike(w) {
				return true
			}
			if firstArg && !strings.HasPrefix(bare, "-") {
				if (first == "bun" || first == "deno") && bare == "test" {
					return false // a test runner
				}
				if (interpreters[first] || first == "go") && (bare == "." || bare == "..") {
					return true
				}
				firstArg = false
			}
		}
		return false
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
		for strings.HasPrefix(trimmed, ">") { // a blockquote
			trimmed = strings.TrimLeft(trimmed[1:], " \t")
		}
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
		"```bash\nbun ./x.ts\n```",
		"Run `bun scripts/x.ts`.",
		"```bash\ndeno ./x.ts\n```",
		"```bash\nbun x.js\n```",
		"```sh\nsudo --user root ./x\n```",
		"```sh\ntimeout --signal KILL 5 ./x\n```",
		"```sh\nxargs --max-args 1 ./x\n```",
		"```sh\nenv --chdir d ./x\n```",
		"```sh\nexec -a n ./x\n```",
		"```sh\nnice -n 5 ./x\n```",
		"```sh\npython3 -mtools.x\n```",
		"```sh\nenv -S \"./x arg\"\n```",
		"> ```bash\n> ./x\n> ```",
		"```powershell\nPS C:\\> ./x\n```",
		"```x``` text\n```bash\ntools/cg-check\n```",
		"```bash\nbash -lc ./x\n```",
		"```sh\nenv -S './.cg/bin/cg sync'\n```",
		"```bash\nbun ./tools/setup.ts\n```",
		"```bash\nnpx .\nnpx --yes .\n```",
		"```bash\nnpx -c ./x\n```",
		"```bash\nnpx -p ./tool cmd\n```",
		"```bash\nperl -p ./x.pl\n```",
		"```bash\nruby -p x.rb\n```",
		"```sh\nenv -i -S ./x\n```",
		"```sh\nenv --split-string=./x\n```",
		"```bash\ngo run -exec ./tools/wrap github.com/a/b@latest\n```",
		"```bash\nbun x ./tool\nbun x.mjs\n```",
		"```bash\nbun --cwd d ./x.ts\n```",
		"```bash\ndeno --config deno.json ./x.ts\n```",
		"```bash\nbash -c -- ./x\n```",
		"```powershell\nPS C:\\Program Files> ./x\n```",
		"```bash\nnode -e 'require(\"./tools/x\")'\n```",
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
		"```bash\nbun install\ndeno fmt\ngo build ./...\n```",
		"```bash\npython3 -c \"import json\"\nnode -e \"console.log(1)\"\n```",
		"```bash\nnpx prettier --write .\nnpx cg-tool\n```",
		"```bash\nbash -o pipefail -c \"cg sync\"\n```",
		"```bash\ngo run -exec foo github.com/a/b@latest\n```",
		"```bash\nbash -lc 'cg sync'\nperl -e 'print 1'\nruby -e 'p 1'\n```",
		"```bash\nperl -mstrict -e 1\npython3 -Bc 1\nbun test integration/auth.test.ts\n```",
		"```bash\ngo run -modfile x.mod github.com/a/b@latest\n```",
		"```bash\nsudo -u root cg sync\ntimeout -s KILL 5 cg sync\n```",
	}
	for _, doc := range good {
		if hits := findWorkspacePrograms(doc); len(hits) != 0 {
			t.Errorf("false positive in %q: %q", doc, hits)
		}
	}
}
