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
// The check is an allow-list, not a shell parser. Shipped text may run only
// the programs in allowedPrograms; anything else fails the test, and so does
// any word that names a path starting with ./, ../, .\ or ..\, git given
// configuration on its command line (-c, --config-env), gh extension
// install, PATH set in front of a command, and a fence left open at the end
// of a file. A failure is fixed by rewording the text, or,
// for a program the agent should run, by adding it to the list in review.
//
// What is checked:
//   - Shell fences (shellFences): every command. The code is split into
//     commands on newlines, ;, &, |, backticks and parentheses, quotes
//     ignored, so $( … ) and ( … ) hold commands of their own. Each command's
//     program must be in allowedPrograms, after leading variable assignments
//     (X=1), a console prompt ($, >, PS …>) and the keywords in
//     commandPrefixes. A command that starts with for, or holds only a
//     closing keyword (done, fi, }), runs nothing; one that is only a
//     placeholder (exactly <word>, ... or …) is skipped.
//   - Markdown fences (markdown, md): checked as a document of their own.
//   - Inline code spans that read as a command: two or more words with a
//     first word that is a lowercase name (letters, digits, _ . + -, so not
//     a key: or a call()), starts with $ or a quote, is ! or {, or is a
//     relative path (it holds / or \ and doesn't start with /, ~ or a URL
//     scheme); or a single word that is a relative path ending in a script
//     or program suffix (runnableSuffix). They are checked like a shell
//     fence. Spans in inlineMentions are prose or samples, not commands, and
//     are skipped.
//   - Each line of every other fence (untagged, text, yaml, …): checked like
//     a shell fence when it reads as a command by the relative-path rules
//     above (those fences hold sample output and wrapped prose, whose lines
//     start with lowercase words too).
//   - Every other inline span and fence line: the path rule above.
//
// It errs towards failing: quotes don't protect a separator, so
// echo "a; b" checks b as a program. Not covered: a span or non-shell fence
// line whose first word starts with an uppercase letter or a / (prose such
// as `Done when:`, `status: done`, sample output such as `MATCH: x` and
// slash commands such as `/wrap pause` look the same); in a non-shell fence,
// a line whose program is a bare name or follows another word (bash x,
// run: .cg/bin/cg), unless it names a path the path rule finds; a single-word span
// naming a program without a script suffix (`.cg/bin/cg` reads the same as
// a folder or file name); programs an allowed program runs through its own
// configuration files or options other than those named above; heredoc bodies
// (checked as commands, so they fail); indented code blocks, HTML code tags
// and inline spans that wrap across lines.

// allowedPrograms are the programs shipped text may tell the agent to run:
// cg itself, git and gh, and a few shell builtins and system tools. None of
// them is an interpreter, task runner or wrapper (bash, python3, node, go,
// make, npx, env, sudo, xargs, find, sed are deliberately absent); git can
// run a program named in configuration, so git -c fails the test.
var allowedPrograms = map[string]bool{
	"cg": true, "git": true, "gh": true,
	"cd": true, "ls": true, "cat": true, "cp": true, "mkdir": true, "rm": true,
	"read": true, "top": true, "vm_stat": true,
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
	"powershell": true, "pwsh": true, "ps1": true, "ps": true, "posh": true,
	"cmd": true, "bat": true, "batch": true,
}

// inlineMentions are inline code spans in shipped text that read like a
// command but are prose, sample output or a named pattern, not an
// instruction to run something. Each entry must still occur in shipped text.
var inlineMentions = map[string]string{
	"raw → exploring → ready → promoted | parked | rejected": "idea status vocabulary",
	"accepts expired refresh tokens":                         "sample test name in a resume example",
	"bun test integration/auth.test.ts":                      "sample failing test in a resume example",
	"none — worktree clean before pause":                     "sample resume field",
	"changed (+0 ~2 -0)":                                     "sample cg share output",
	"no author email for the publish commit":                 "sample cg share output",
	"push succeeded; could not verify":                       "sample wrap report",
	"find -exec":                                             "a pattern the bulk-ops note names",
	"sed -i":                                                 "a mass-edit verb the bulk-ops note names",
	"run it":                                                 "an approval phrase the bulk-ops note quotes",
	"go install github.com/mnemcik/consigliere@latest":       "builds cg from a module version, outside the workspace",
}

var (
	inlineCodePattern = regexp.MustCompile("`([^`\n]+)`")
	runnableSuffix    = regexp.MustCompile(`(?i)\.(sh|bash|zsh|py|rb|pl|js|mjs|cjs|ts|mts|cts|ps1|exe|bat|cmd)$`)
	assignment        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)
	commandSplit      = regexp.MustCompile("\r?\n|&&|\\|\\||[;&|`()]")
	// relativePath finds a word, or the value of an option or assignment
	// (--x=./y, PATH=./bin:…), that starts with ./, ../, .\ or ..\.
	relativePath = regexp.MustCompile(`(^|[\s=:"'(<>])\.\.?[/\\]`)
	psPrompt     = regexp.MustCompile(`^\s*PS [^>]*>`)
	// programName is a first word that reads as a program: a lowercase
	// name (not a key: or a call()), one that starts with $ or a quote, or
	// the ! or { that starts a command.
	programName = regexp.MustCompile(`^([a-z][a-z0-9_.+-]*|[$"'].*|[!{])$`)
)

// hasRelativePath reports whether text names a path starting with ./, ../,
// .\ or ..\ .
func hasRelativePath(text string) bool {
	return relativePath.MatchString(text)
}

// commandWords returns a command's program and its arguments, or nil when
// it runs nothing.
func commandWords(command string) []string {
	words := strings.Fields(psPrompt.ReplaceAllString(command, ""))
	for i, w := range words {
		if strings.HasPrefix(w, "#") {
			words = words[:i]
			break
		}
	}
	for len(words) > 0 && (assignment.MatchString(words[0]) || commandPrefixes[words[0]]) {
		words = words[1:]
	}
	if len(words) == 0 || words[0] == "for" || (len(words) == 1 && closingKeywords[words[0]]) {
		return nil
	}
	return words
}

// placeholder reports whether a command is only a word that stands for a
// command the reader fills in (<cmd>, ..., …).
func placeholder(words []string) bool {
	w := words[0]
	return len(words) == 1 && (w == "..." || w == "…" ||
		(len(w) > 2 && strings.HasPrefix(w, "<") && strings.HasSuffix(w, ">")))
}

// pathAssignment reports whether a command sets PATH in front of its
// program, which can make the shell find a program in the workspace.
func pathAssignment(command string) bool {
	for _, w := range strings.Fields(command) {
		if !assignment.MatchString(w) {
			return false
		}
		if strings.EqualFold(strings.TrimSuffix(strings.SplitN(w, "=", 2)[0], "+"), "PATH") {
			return true
		}
	}
	return false
}

// ghExtensionInstall reports whether gh is told to install an extension,
// which may come from a folder in the workspace.
func ghExtensionInstall(words []string) bool {
	return len(words) > 2 && (words[1] == "extension" || words[1] == "extensions" || words[1] == "ext") &&
		words[2] == "install"
}

// gitConfigOption reports whether git is given configuration on its command
// line, which can name a program for it to run (alias.x=!…, core.hooksPath,
// core.fsmonitor, core.sshCommand).
func gitConfigOption(words []string) bool {
	for _, w := range words[1:] {
		if w == "-c" || strings.HasPrefix(w, "--config-env") {
			return true
		}
	}
	return false
}

// checkCommands returns the problems in shell code: programs not in
// allowedPrograms, and relative paths.
func checkCommands(code string) []string {
	var found []string
	if hasRelativePath(code) {
		found = append(found, "relative path in "+strings.TrimSpace(code))
	}
	for _, command := range commandSplit.Split(strings.ReplaceAll(code, "\\\n", " "), -1) {
		words := commandWords(command)
		if words == nil || placeholder(words) {
			continue
		}
		p := strings.TrimSuffix(strings.ToLower(words[0]), ".exe")
		switch {
		case !allowedPrograms[p]:
			found = append(found, "program "+words[0]+" in "+strings.TrimSpace(command))
		case p == "git" && gitConfigOption(words):
			found = append(found, "git configuration on the command line in "+strings.TrimSpace(command))
		case p == "gh" && ghExtensionInstall(words):
			found = append(found, "gh extension install in "+strings.TrimSpace(command))
		case pathAssignment(command):
			found = append(found, "PATH set in front of the program in "+strings.TrimSpace(command))
		}
	}
	return found
}

// commandSpan reports whether an inline code span, or with fenceLine a line
// of a fence that isn't a shell fence, reads as a command.
func commandSpan(span string, fenceLine bool) bool {
	words := strings.Fields(span)
	for len(words) > 0 && assignment.MatchString(words[0]) {
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	bare := strings.Trim(words[0], `"'`)
	relative := strings.ContainsAny(bare, `/\`) && !strings.HasPrefix(bare, "/") &&
		!strings.HasPrefix(bare, "~") && !strings.Contains(bare, "://")
	if len(words) == 1 {
		return relative && runnableSuffix.MatchString(bare)
	}
	return relative || (!fenceLine && programName.MatchString(words[0]))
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
// same character at least as long; one left open runs to the end, and
// unclosed reports it.
func splitFences(doc string) (fences []fence, rest string, unclosed bool) {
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
	return fences, out.String(), open
}

// checkDoc returns the problems in a Markdown document, and the
// inlineMentions it skipped.
func checkDoc(doc string) (found, mentions []string) {
	fences, rest, unclosed := splitFences(doc)
	if unclosed {
		// Often a nested fence that closed its outer one early, which
		// would leave the rest of the file unchecked.
		found = append(found, "a fence is left open at the end of the file")
	}
	for _, f := range fences {
		if shellFences[f.lang] {
			found = append(found, checkCommands(f.body)...)
			continue
		}
		if f.lang == "markdown" || f.lang == "md" {
			inner, innerMentions := checkDoc(f.body)
			found = append(found, inner...)
			mentions = append(mentions, innerMentions...)
			continue
		}
		for _, line := range strings.Split(f.body, "\n") {
			found = append(found, checkSpan(strings.TrimSpace(line), true)...)
		}
	}
	for _, m := range inlineCodePattern.FindAllStringSubmatch(rest, -1) {
		if inlineMentions[m[1]] != "" {
			mentions = append(mentions, m[1])
			continue
		}
		found = append(found, checkSpan(m[1], false)...)
	}
	return found, mentions
}

// checkSpan checks an inline code span, or a line of a fence that isn't a
// shell fence: as shell code when it reads as a command, otherwise only for
// relative paths.
func checkSpan(span string, fenceLine bool) []string {
	if commandSpan(strings.TrimSpace(psPrompt.ReplaceAllString(span, "")), fenceLine) {
		return checkCommands(span)
	}
	if hasRelativePath(span) {
		return []string{"relative path in " + span}
	}
	return nil
}

// TestShippedTextRunsOnlyAllowedPrograms fails if any embedded Markdown file
// (slash commands, skills, notes, the workspace CLAUDE.md, item templates)
// tells the agent to run a program outside allowedPrograms, or names a path
// starting with ./ or .\ in code.
func TestShippedTextRunsOnlyAllowedPrograms(t *testing.T) {
	checked := map[string]bool{}
	seen := map[string]bool{}
	err := fs.WalkDir(FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := fs.ReadFile(FS, p)
		if err != nil {
			return err
		}
		checked[p] = true
		found, mentions := checkDoc(string(data))
		for _, problem := range found {
			t.Errorf("%s: %s", p, problem)
		}
		for _, m := range mentions {
			seen[m] = true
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
	for m := range inlineMentions {
		if !seen[m] {
			t.Errorf("inlineMentions entry %q no longer occurs in shipped text; remove it", m)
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
		// Programs outside the list.
		"```bash\n.cg/bin/cg sync\n```",
		"```bash\n~/.local/bin/cg sync\n```",
		"```sh\ncd x && scripts/run.sh --all\n```",
		"Run `bash scripts/setup.sh` first.",
		"Run `python3 tools/check.py` first.",
		"Run `\"$CLAUDE_PROJECT_DIR\"/.claude/hooks/x.sh arg`.",
		"Run `source .env` first.",
		"```bash\ngo run .\n```",
		"```bash\nnpx some-tool\n```",
		"```bash\nmake setup\n```",
		"```bash\nsudo cg sync\n```",
		"```bash\nenv cg sync\n```",
		"```bash\n$TOOL sync\n```",
		"```bash\ncg sync | xargs cg\n```",
		"```bash\ncg x \"$(python3 tools/x.py)\"\n```",
		"```bash\ncg a `bash x`\n```",
		"```bash\nif cg a; then bash x; fi\n```",
		"```sh\nfor f in *; do bash \"$f\"; done\n```",
		"```console\n$ python3 x.py\n```",
		"```powershell\nPS C:\\> pwsh -File x.ps1\n```",
		"```cmd\n%CLAUDE_PROJECT_DIR%\\hooks\\x.bat\n```",
		"```bash\ncg sync \\\n  && bash x\n```",
		"```bash\ncat <<EOF\nbash x\nEOF\n```",
		"> ```bash\n> bash x\n> ```",
		"````markdown\n```bash\nls\n```\n```bash\nbash x\n```\n````",
		"```bash\nbash x\n",
		// Relative paths, wherever they stand in code.
		"Run `FOO=1 ./tool`.",
		"Run `.\\.cg\\bin\\cg.exe sync`.",
		"```\n./.cg/bin/cg sync\n```",
		"```text\nrun ../tools/x\n```",
		"```bash\ngit -c core.fsmonitor=./x status\n```",
		"```bash\nPATH=./bin:$PATH cg sync\n```",
		"```bash\ncg x \"./y\"\n```",
		"Run `(./x)` here.",
		// Relative program paths without ./, inline and in other fences.
		"Run `.cg/bin/cg sync` now.",
		"Run `.claude/hooks/x.sh arg` now.",
		"Run `scripts/area-tags.sh --all` now.",
		"Run `Scripts/x.sh arg` now.",
		"```\n.cg/bin/cg sync\n```",
		"```\nscripts/run.sh --all\n```",
		"```{bash}\nbash x\n```",
		// Placeholders excuse only themselves; ! and { start commands.
		"```bash\n... bash x\n```",
		"Run `! bash x`.",
		"Run `{ bash x; }`.",
		// Programs an allowed program would run.
		"```bash\ngit -c alias.x=!scripts/x.sh x\n```",
		"Run `git --config-env=core.hooksPath=X status`.",
		"Run `sed -f scripts/x.sed f`.",
		// Dot-source and a leading redirection are no placeholders.
		"```bash\n. scripts/env.sh\n. .env\n```",
		"```bash\n< /dev/null bash scripts/x.sh\n```",
		// Allowed programs pointed at the workspace.
		"```bash\nPATH=.cg/bin:$PATH cg sync\n```",
		"```bash\nX=1 PATH+=:.cg/bin cg sync\n```",
		"```bash\ngh extension install .\n```",
		// A nested fence that closes its outer fence leaves the file open.
		"```markdown\n```bash\ncg sync\n```\n```\nRun `bash x`.\n",
	}
	for _, doc := range bad {
		if found, _ := checkDoc(doc); len(found) == 0 {
			t.Errorf("not reported: %q", doc)
		}
	}

	good := []string{
		"```bash\ncg match $ARGUMENTS\n```",
		"```bash\ncg.exe sync\n```",
		"```bash\ngit status && gh pr view 1 | cat\n```",
		"```bash\n# cg sync prints the plan first\ncg sync\n```",
		"```bash\nX=1 cg sync # a comment\n```",
		"```console\n$ cg sync\n```",
		"```powershell\nPS C:\\work> cg sync\n```",
		"```sh\nfor f in a b; do cg x \"$f\"; done\n```",
		"```sh\nif cg a; then cg b; else cg c; fi\n```",
		"```sh\nwhile read -r x; do cg y; done\n```",
		"```bash\ncg sync \\\n  --dry-run\n```",
		"```\nMATCH: {project-name}\nPATH: projects/{folder-slug}/\n```",
		"```\nprojects/foo/README.md\nprojects/\n  foo/\n```",
		"```json\n{\"cmd\": \"python3 x.py\"}\n```",
		"The badge file is `.claude/session-context/<session_id>.json`.",
		"Never run a `cg` binary from inside the workspace.",
		"Use `cg tags` to list them, or `git log --oneline`.",
		"Measure with `vm_stat 1 3`, `top -l 2 -i 1` or `time <cmd>`.",
		"Loops such as `for X in $(...)` and `while read`.",
		"Status `Done when:` and `/wrap pause`.",
		"Set `status: done` and check `count(old) == 1`.",
		"The `## Meta` section and `<!-- user:section -->`.",
		"Files `README.md`, `projects/<slug>/`, `.cg/bin/`.",
		"Statuses: `raw → exploring → ready → promoted | parked | rejected`.",
		"```\nMATCH: {project-name}\nPATH: projects/{folder-slug}/\n- [Bullet points]\n```",
		"Open `https://github.com/mnemcik/consigliere/releases` or `~/bin/x arg`.",
		"```text\n$ cg sync\nbash x is the old way\n```",
	}
	for _, doc := range good {
		if found, _ := checkDoc(doc); len(found) != 0 {
			t.Errorf("reported %q: %v", doc, found)
		}
	}
}
