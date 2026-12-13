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
// The test is an allow-list plus path rules, with no judgement about which
// text is a command. It fails on:
//   - Shell fences (shellFences): a command whose program is not in
//     allowedPrograms, and any variable set in a command (X=1, with or
//     without a program after it; PATH or GIT_* could point an allowed
//     program at the workspace). The code is split into commands on
//     newlines, ;, &, |, backticks and parentheses, quotes ignored, so
//     $( … ) and ( … ) hold commands of their own. Before the program come
//     a console prompt ($, >, PS …>) and the keywords in commandPrefixes. A
//     for loop sets its variable, so it fails too. A command that holds only
//     a closing keyword (done, fi, }) runs nothing; one that is only a
//     placeholder (exactly <word>, ... or …) is skipped.
//   - All code (every fence and every inline code span): a path starting
//     with ./, ../, .\ or ..\; a relative path ending in a script or program
//     suffix (runnableSuffix; quotes ignored; not starting with /, ~, a
//     drive letter or a URL scheme); any mention of .cg/bin.
//   - A fence nested in a fence with the same marker, at least as wide and
//     with an info string, or a fence left open at the end of a file: either
//     can hide the rest of the file from the check. A markdown fence's body
//     is checked as a document of its own, and its lines as code too.
//
// A failure is fixed by rewording the text, or, for a program the agent
// should run, by adding it to allowedPrograms in review.
//
// It errs towards failing: quotes don't protect a separator, so
// echo "a; b" checks b as a program, and a file name such as
// hooks/guard.sh in a listing fails like a command. Not covered:
//   - Programs in inline code spans and in fences that aren't shell fences
//     (untagged, text, yaml, …): they hold prose and sample output, so only
//     the path rules apply there. A program named by a bare name or by a
//     path without a script suffix outside .cg/bin (bash x, tools/x)
//     passes there.
//   - What an allowed program does with its options, arguments, variables
//     already set in the environment or its configuration files (git -c,
//     git --git-dir, gh alias set --shell).
//   - A script named without a folder (bash setup.sh passes outside shell
//     fences) or by a drive-relative Windows path (C:x.ps1); in cmd and bat
//     fences, cmd.exe looks in the current folder before PATH, so even an
//     allowed name can resolve to a workspace file.
//   - A nested fence with the same marker and no info string; indented
//     code blocks, HTML code tags and inline spans that wrap across lines.
//   - A URL runs to the next space, so a script glued after one by a
//     separator (https://x.com&&scripts/x.sh) passes: & is both a shell
//     separator and part of a URL's query, and only a shell parser could
//     tell them apart.
//   - Heredoc bodies are checked as commands, so they fail.

// allowedPrograms are the programs a shell fence in shipped text may run:
// cg itself, git and gh, and a few shell builtins and system tools. None of
// them is an interpreter, task runner or wrapper (bash, python3, node, go,
// make, npx, env, sudo, xargs, find and sed are deliberately absent, and
// so is read, which sets a variable).
var allowedPrograms = map[string]bool{
	"cg": true, "git": true, "gh": true,
	"cd": true, "ls": true, "cat": true, "cp": true, "mkdir": true, "rm": true,
	"top": true, "vm_stat": true,
}

// commandPrefixes come before a command's program; they run nothing
// themselves.
var commandPrefixes = map[string]bool{
	"if": true, "elif": true, "while": true, "until": true, "then": true, "do": true, "else": true,
	"!": true, "{": true, "time": true, "$": true, ">": true,
}

// closingKeywords end a compound command; a command holding only one runs
// nothing.
var closingKeywords = map[string]bool{"done": true, "fi": true, "}": true, "esac": true, ";;": true}

// shellFences are the info strings of fences that hold commands to run.
var shellFences = map[string]bool{
	"bash": true, "sh": true, "shell": true, "zsh": true, "console": true,
	"fish": true, "ksh": true, "csh": true, "tcsh": true, "dash": true,
	"shell-session": true, "sh-session": true, "shellsession": true, "terminal": true,
	"powershell": true, "pwsh": true, "ps1": true, "ps": true, "posh": true,
	"cmd": true, "bat": true, "batch": true,
}

var (
	inlineCodePattern = regexp.MustCompile("`([^`\n]+)`")
	runnableSuffix    = regexp.MustCompile(`(?i)\.(sh|bash|zsh|py|rb|pl|js|mjs|cjs|ts|mts|cts|ps1|exe|bat|cmd)$`)
	assignment        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	commandSplit      = regexp.MustCompile("\r?\n|&&|\\|\\||[;&|`()]")
	psPrompt          = regexp.MustCompile(`^\s*PS [^>]*>`)
	// relativeStart finds a ./, ../, .\ or ..\ that starts a path: one not
	// inside a name (a./b, x../y) and not after a /, so after a space, a
	// separator, a quote, = or :, or glued to a one-letter option (-C./x).
	relativeStart = regexp.MustCompile(`(^|[^\w./\\]|(^|\s)-\w)\.\.?[/\\]`)
	// outsidePath is a path that is not relative: absolute, home, a drive
	// letter, a UNC path or a URL.
	outsidePath = regexp.MustCompile(`^(/|~|[A-Za-z]:[/\\]|\\\\|[A-Za-z][A-Za-z0-9+.-]*://)`)
	cgBin       = regexp.MustCompile(`(?i)\.cg[/\\]bin`)
	quotes      = strings.NewReplacer(`"`, "", `'`, "")
	// pathSplit cuts code into words at spaces and shell separators, so a
	// path glued to one (scripts/x.sh&&cg) is a word of its own; < and >
	// stay inside words, so a placeholder path (scripts/<name>.sh) is one.
	pathSplit = regexp.MustCompile("[\\s;&|()`,]+")
	// url is a URL with everything up to the next space, so a query that
	// names a script (?a=1&next=scripts/x.sh) stays part of the URL.
	url = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'` + "`" + `]*`)
)

// checkPaths returns the path-rule problems in code.
func checkPaths(code string) []string {
	var found []string
	if relativeStart.MatchString(code) {
		found = append(found, "relative path in "+strings.TrimSpace(code))
	}
	if cgBin.MatchString(quotes.Replace(code)) {
		found = append(found, ".cg/bin in "+strings.TrimSpace(code))
	}
	for _, w := range pathSplit.Split(url.ReplaceAllString(code, " "), -1) {
		bare := quotes.Replace(w)
		if strings.ContainsAny(bare, `/\`) && !outsidePath.MatchString(bare) && runnableSuffix.MatchString(bare) {
			found = append(found, "relative script path "+bare+" in "+strings.TrimSpace(code))
		}
	}
	return found
}

// commandWords returns a command's program and its arguments, or nil when
// it runs nothing, and whether it sets a variable.
func commandWords(command string) (words []string, assigns bool) {
	words = strings.Fields(psPrompt.ReplaceAllString(command, ""))
	for i, w := range words {
		if strings.HasPrefix(w, "#") {
			words = words[:i]
			break
		}
	}
	for len(words) > 0 && (assignment.MatchString(words[0]) || commandPrefixes[words[0]]) {
		assigns = assigns || assignment.MatchString(words[0])
		words = words[1:]
	}
	if len(words) > 0 && words[0] == "for" {
		return nil, true // the loop sets its variable
	}
	if len(words) == 0 || (len(words) == 1 && closingKeywords[words[0]]) {
		return nil, assigns
	}
	return words, assigns
}

// placeholder reports whether a command is only a word that stands for a
// command the reader fills in (<cmd>, ..., …).
func placeholder(words []string) bool {
	w := words[0]
	return len(words) == 1 && (w == "..." || w == "…" ||
		(len(w) > 2 && strings.HasPrefix(w, "<") && strings.HasSuffix(w, ">")))
}

// checkShell returns the program and variable problems in a shell fence's
// body.
func checkShell(code string) []string {
	var found []string
	for _, command := range commandSplit.Split(strings.ReplaceAll(code, "\\\n", " "), -1) {
		words, assigns := commandWords(command)
		if assigns {
			found = append(found, "variable set in "+strings.TrimSpace(command))
		}
		if words == nil || placeholder(words) {
			continue
		}
		if !allowedPrograms[strings.TrimSuffix(strings.ToLower(words[0]), ".exe")] {
			found = append(found, "program "+words[0]+" in "+strings.TrimSpace(command))
		}
	}
	return found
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
// same character at least as long; one left open runs to the end. Inside a
// fence, only as many blockquote markers (>) are removed as the fence opened
// with. bad
// reports a fence left open at the end, or a line inside a fence that opens
// a fence with the same character, at least as wide, and an info string: a
// nested fence that would close its outer fence early.
func splitFences(doc string) (fences []fence, rest string, bad bool) {
	var out strings.Builder
	var body strings.Builder
	var open bool
	var char byte
	var width int
	var lang string
	var depth int // blockquote depth of the open fence
	for _, line := range strings.Split(doc, "\n") {
		trimmed := strings.TrimRight(strings.TrimLeft(line, " \t"), "\r")
		quoted := 0
		for strings.HasPrefix(trimmed, ">") && (!open || quoted < depth) { // a blockquote
			trimmed = strings.TrimLeft(trimmed[1:], " \t")
			quoted++
		}
		if open {
			n := fenceRun(trimmed, char)
			if n >= width && strings.TrimSpace(trimmed[n:]) == "" {
				fences = append(fences, fence{lang, body.String()})
				open = false
				continue
			}
			if n >= width && strings.TrimSpace(trimmed[n:]) != "" {
				bad = true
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
			open, char, width, depth = true, c, n, quoted
			lang = strings.Trim(strings.ToLower(strings.Fields(info + " x")[0]), "{}.")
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
	return fences, out.String(), bad || open
}

// checkDoc returns the problems in a Markdown document.
func checkDoc(doc string) []string {
	var found []string
	fences, rest, bad := splitFences(doc)
	if bad {
		found = append(found, "a fence is nested in a fence with the same marker, or left open at the end of the file")
	}
	for _, f := range fences {
		if f.lang == "markdown" || f.lang == "md" {
			found = append(found, checkDoc(f.body)...)
		}
		if shellFences[f.lang] {
			found = append(found, checkShell(f.body)...)
		}
		for _, line := range strings.Split(f.body, "\n") {
			found = append(found, checkPaths(line)...)
		}
	}
	for _, m := range inlineCodePattern.FindAllStringSubmatch(rest, -1) {
		found = append(found, checkPaths(m[1])...)
	}
	return found
}

// TestShippedTextRunsNoWorkspaceProgram fails if any embedded Markdown file
// (slash commands, skills, notes, the workspace CLAUDE.md, item templates)
// breaks the rules above.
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
		for _, problem := range checkDoc(string(data)) {
			t.Errorf("%s: %s", p, problem)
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

func TestCheckDoc(t *testing.T) {
	bad := []string{
		// The fallbacks this test was written for, as they stood.
		"```bash\n./.cg/bin/cg match $ARGUMENTS\n```",
		"```bash\n./.cg/bin/cg init $ARGUMENTS\n```",
		"If `cg` is not on PATH, try the workspace-local binary `./.cg/bin/cg sync`.",
		"Run `scripts/area-tags.sh` (if present) to list all tags.",
		// Shell fences: programs outside the list.
		"```bash\n~/.local/bin/cg sync\n```",
		"```sh\ncd x && scripts/run --all\n```",
		"```bash\ngo run .\n```",
		"```bash\nnpx some-tool\n```",
		"```bash\nsudo cg sync\n```",
		"```bash\n$TOOL sync\n```",
		"```bash\ncg sync | xargs cg\n```",
		"```bash\ncg x \"$(python3 tools/x)\"\n```",
		"```bash\ncg a `bash x`\n```",
		"```bash\nif cg a; then bash x; fi\n```",
		"```sh\nfor f in *; do bash \"$f\"; done\n```",
		"```sh\nfor PATH in .; do git status; done\n```",
		"```fish\nbash x\n```",
		"```shell-session\n$ bash x\n```",
		"```console\n$ python3 x\n```",
		"```powershell\nPS C:\\> pwsh -File x\n```",
		"```bash\ncg sync \\\n  && bash x\n```",
		"```bash\ncat <<EOF\nbash x\nEOF\n```",
		"> ```bash\n> bash x\n> ```",
		"```{bash}\nbash x\n```",
		"```bash\n... bash x\n```",
		"```bash\n. env\n```",
		"```bash\n<\n```",
		"```bash\nread -r x\n```",
		// Shell fences: variables.
		"```bash\nPATH=x:$PATH cg sync\n```",
		"```bash\nPATH=x:$PATH\ncg sync\n```",
		"```console\n$ GIT_SSH_COMMAND=x git fetch\n```",
		"```bash\ntime X=1 cg sync\n```",
		// Path rules, in any code.
		"Run `FOO=1 ./tool`.",
		"Run `.\\.cg\\bin\\cg.exe sync`.",
		"```\n./x sync\n```",
		"```text\nrun ../tools/x\n```",
		"```bash\ngit -c core.fsmonitor=./x status\n```",
		"```bash\ncg x \"./y\"\n```",
		"Run `(./x)` here.",
		"Run `.cg/bin/cg sync` now.",
		"```\n.cg/bin/cg sync\n```",
		"The binary is `.cg/bin/cg`.",
		"Run `bash scripts/setup.sh` first.",
		"Run `\"$CLAUDE_PROJECT_DIR\"/.claude/hooks/x.sh arg`.",
		"```yaml\nrun: scripts/x.py\n```",
		"```text\n$ tools/x.ps1 --all\n```",
		"Run `scripts/<name>.sh --all`.",
		"Run `cg a;./x`, `cd x&&./tool` or `cg x|../tool`.",
		"Run `{./x}`.",
		"Run `git -C./x status`.",
		"```\ncg a;./x\n```",
		"```text\nrun `./x`\n```",
		"Run `scripts/run.sh&&cg sync`.",
		"Run `cg a;tools/x.py`.",
		"```markdown\n./.cg/bin/cg sync\n```",
		"```md\nrun scripts/x.sh first\n```",
		"Run `\"$PWD/.cg\"/bin/cg sync`.",
		// Fences that hide the rest of the file.
		"```text\nls\n",
		"```bash\n> ```\nbash x\n```\n> ```\n",
		"```\n```bash\ncg sync\n```\n```\nRun `bash x`.\n\n```bash\nbash y\n```\n",
		"````markdown\n```bash\nls\n```\n```bash\nbash x\n```\n````",
	}
	for _, doc := range bad {
		if len(checkDoc(doc)) == 0 {
			t.Errorf("not reported: %q", doc)
		}
	}

	good := []string{
		"```bash\ncg match $ARGUMENTS\n```",
		"```bash\ncg.exe sync\n```",
		"```bash\ngit status && gh pr view 1 | cat\n```",
		"```bash\n# cg sync prints the plan first\ncg sync # a comment\n```",
		"```bash\ngit log --format=%h\ncg x --flag=value\n```",
		"```console\n$ cg sync\n```",
		"```powershell\nPS C:\\work> cg sync\n```",
		"```sh\nif cg a; then cg b; else cg c; fi\n```",
		"```bash\ncg sync \\\n  --dry-run\n```",
		"> ```bash\n> cg sync\n> ```",
		"Paths `a./b`, `x../y`, `docs/../README.md` and `..`.",
		"```\nMATCH: {project-name}\nPATH: projects/{folder-slug}/\n```",
		"```json\n{\"cmd\": \"python3 x\"}\n```",
		"````markdown\n```bash\ncg sync\n```\n````",
		"The badge file is `.claude/session-context/<session_id>.json`.",
		"Never run a `cg` binary from inside the workspace.",
		"Use `cg tags`, `git log --oneline`, `sed -i` or `bun test x`.",
		"Measure with `vm_stat 1 3`, `top -l 2 -i 1` or `time <cmd>`.",
		"Loops such as `for X in $(...)` and `while read`.",
		"Files `README.md`, `projects/<slug>/`, `.cg/`.",
		"Install `github.com/mnemcik/consigliere@latest` or run `~/bin/x.sh arg`.",
		"Open `https://example.com/install.sh` or `C:\\tools\\x.ps1`.",
		"Open `https://example.com/get?a=1&next=scripts/run.sh`.",
	}
	for _, doc := range good {
		if found := checkDoc(doc); len(found) != 0 {
			t.Errorf("reported %q: %v", doc, found)
		}
	}
}
