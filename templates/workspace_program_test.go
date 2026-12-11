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
// (see splitCommands: newlines always, comments skipped, and outside quotes
// on ;, &, |, backticks and parentheses), and reports a command
// when the rules below match. As a backstop it also splits the text, minus
// # comments, only on newlines and on ;, &, | followed by a space, ignoring
// quotes and nesting, and reports any part whose command word starts with
// ./, ../, .\ or ..\ (see explicitRun), so a scanner mistake can't hide an
// explicit relative run. The rules: a command is reported when:
//   - its command word is a relative path: always in a shell fence; in an
//     inline span or another fence only when the path starts with ./ or ../,
//     has arguments, ends in a script or program suffix, or is under a bin
//     folder (a lone file name in prose is not a command);
//   - it starts with a wrapper (the wrappers map below) or an interpreter
//     (the interpreters map, any python* name, and go … run), named bare,
//     by an absolute path or with .exe, and a later word names a workspace
//     file: a relative path or a word with a script suffix; for a shell,
//     source, python, node, ruby or perl also a bare first argument (bash
//     setup, source .env; for the . command only in a shell fence or with a
//     dot name, since ". Word" starts sentences); for go run its first
//     argument unless it is a module@version; . or .. anywhere (for npx
//     only first); python -m <module>, which Python looks up in the current
//     folder first. An interpreter or wrapper further on (sudo python3 -m x,
//     sh -c 'go run .') is checked as a command of its own;
//   - its program comes from a substitution ($(which python3) tools/x.py)
//     and an argument is a relative path or has a script suffix, or -m (or
//     a python flag bundle ending in m) comes before its first plain
//     argument (a bare name is not enough: $(which cg) sync is a
//     subcommand; git commit -m is not python).
// Only a few options are interpreted: inline code (-c, -e, -Command), after
// which a shell's command line is checked and other interpreters' code is
// not, and some options that take a value, whose value is skipped after
// being checked for a path. Variables count as possibly inside the
// workspace ($CLAUDE_PROJECT_DIR, $env:TEMP, $XDG_CONFIG_HOME), except the
// home and system folder ones ($HOME, ${HOME}, $env:LOCALAPPDATA, %APPDATA%).
//
// It errs towards reporting: a false report fails the test loudly and the
// text can be reworded, while a miss would ship. Not covered: a bare name
// after bun or deno (it may be a subcommand); test and task runners (go
// test, bun test, deno test, make, npm run, deno task, go generate), which
// run the project's own code by design; npx package names (npm can resolve
// them to the workspace's node_modules/.bin, but every npx use would then
// fail); code inside an interpreter's -c or -e string; inline code spans
// that wrap across lines, indented code blocks and HTML code tags.

var (
	inlineCodePattern = regexp.MustCompile("`([^`\n]+)`")
	runnableSuffix    = regexp.MustCompile(`(?i)\.(sh|bash|zsh|py|rb|pl|js|mjs|cjs|ts|mts|cts|tsx|jsx|ps1|exe|bat|cmd)$`)
	binSegment        = regexp.MustCompile(`(^|[/\\])bin[/\\]`)
	envAssignment     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	explicitSplit     = regexp.MustCompile(`[;&|][ \t]+|\n`)
	lineComment       = regexp.MustCompile(`(?m)(^|[ \t])#.*$`)
	explicitPath      = regexp.MustCompile(`^\.\.?[/\\]`)
	arrayStart        = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=\((.*)$`)
	pyModule          = regexp.MustCompile(`^-[bBdEiIOPqsSuvx]*m`)
	windowsWord       = regexp.MustCompile(`^["']?[\w.-]*\\[\w.]`)
	// remoteName is an npm scope (@scope/pkg) or an scp-style remote
	// (git@host:owner/repo), neither of which names a workspace file.
	remoteName = regexp.MustCompile(`^(@|[\w.-]+@[\w.-]+:)`)
	// outsidePath is an absolute or home path, Windows forms included:
	// /x, ~/x, $HOME/x, C:\x, \\server\x, $env:VAR\x, %VAR%\x.
	outsidePath = regexp.MustCompile(`(?i)^(/|~($|/|[a-z_])|\$\{?home\b\}?|[a-z]:[\\/]|\\\\|\$\{?env:(userprofile|localappdata|appdata|programfiles|programfiles\(x86\)|programdata|systemroot|windir|home)\b\}?|%(userprofile|localappdata|appdata|programfiles|programfiles\(x86\)|programdata|systemroot|windir|home)%)`)
)

// shellFences are the info strings of fences that hold commands to run. In
// any other fence (output samples, file listings, JSON) only the forms that
// count in an inline code span count.
var shellFences = map[string]bool{
	"bash": true, "sh": true, "shell": true, "zsh": true, "console": true,
	"powershell": true, "pwsh": true, "ps1": true, "ps": true, "posh": true,
	"cmd": true, "bat": true, "batch": true,
}

// interpreters run a script or module named on their command line.
var interpreters = map[string]bool{
	"bash": true, "sh": true, "zsh": true, "source": true, ".": true, "pwsh": true, "powershell": true,
	"python": true, "python3": true, "node": true, "ruby": true, "perl": true, "npx": true,
	"bun": true, "deno": true,
}

// wrappers run the command that follows them, after their own options.
var wrappers = map[string]bool{
	"exec": true, "command": true, "builtin": true, "eval": true, "env": true, "sudo": true, "doas": true, "setsid": true, "nohup": true,
	"time": true, "nice": true, "ionice": true, "chrt": true, "stdbuf": true, "unbuffer": true,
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
	return strings.ContainsAny(word, `/\`) && !outsidePath.MatchString(word)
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
	case word == "", strings.HasPrefix(word, "-"), outsidePath.MatchString(word), strings.Contains(word, "://"):
		return false
	case strings.HasPrefix(word, "./"), strings.HasPrefix(word, "../"), strings.HasPrefix(word, `.\`), strings.HasPrefix(word, `..\`):
		return true
	}
	// A version after the last path element (module@v1, pkg@latest), an npm
	// scope or an scp-style remote names something remote; an @ that starts
	// a later element (node_modules/@scope) is part of a path.
	if runnableSuffix.MatchString(word) {
		return true // a script file, even with an @ in its name
	}
	if remoteName.MatchString(word) {
		return false // @scope/pkg, git@host:x
	}
	last := word[strings.LastIndexAny(word, `/\`)+1:]
	if strings.Index(last, "@") > 0 {
		return false
	}
	return strings.ContainsAny(word, `/\`) || runnableSuffix.MatchString(word)
}

// valuedOptions are options whose value is the next word.
var valuedOptions = map[string]map[string]bool{
	"bash": {"-o": true, "-O": true, "+o": true, "+O": true, "--rcfile": true, "--init-file": true},
	"sh":   {"-o": true, "+o": true},
	"pwsh": {"-ExecutionPolicy": true, "-WorkingDirectory": true, "-ConfigurationName": true, "-OutputFormat": true,
		"-InputFormat": true, "-WindowStyle": true},
	"powershell": {"-ExecutionPolicy": true, "-WorkingDirectory": true, "-OutputFormat": true, "-InputFormat": true,
		"-WindowStyle": true},
	"zsh": {"-o": true, "+o": true},
	"go run": {"-C": true, "-tags": true, "-ldflags": true, "-gcflags": true, "-asmflags": true, "-o": true,
		"-exec": true, "-toolexec": true, "-modfile": true, "-mod": true, "-pkgdir": true, "-p": true,
		"-pgo": true, "-covermode": true, "-coverpkg": true, "-overlay": true, "-gccgoflags": true,
		"-installsuffix": true, "-compiler": true},
	"python": {"-W": true, "-X": true},
	"node":   {"-r": true, "--require": true, "--import": true, "--loader": true, "-C": true, "--conditions": true},
	"ruby":   {"-I": true, "-r": true, "-C": true, "-E": true, "--encoding": true},
	"perl":   {"-I": true},
}

// inlineCodeOption reports whether opt makes the interpreter run the next
// argument as code rather than a file.
func inlineCodeOption(name string, python bool, opt string) bool {
	switch {
	case shells[name]:
		low := strings.ToLower(opt)
		return low == "-command" || !strings.HasPrefix(opt, "--") && strings.HasSuffix(opt, "c")
	case python:
		return !strings.HasPrefix(opt, "--") && strings.HasSuffix(opt, "c")
	case name == "node":
		return opt == "--eval" || opt == "--print" || flagBundle.MatchString(opt) &&
			(strings.HasSuffix(opt, "e") || strings.HasSuffix(opt, "p"))
	case name == "ruby":
		return flagBundle.MatchString(opt) && strings.HasSuffix(opt, "e")
	case name == "perl":
		return flagBundle.MatchString(opt) && (strings.HasSuffix(opt, "e") || strings.HasSuffix(opt, "E"))
	}
	return false
}

// flagBundle is a bundle of single-letter flags that take no value (-ne,
// -lne, -pe), not an option with an attached value (-Mautodie, -rdate, -Ke,
// or -i with a backup suffix: -ie, -pie).
var flagBundle = regexp.MustCompile(`^-[alnpswWE]{0,3}[eEp]$`)

// dialect is the shell a fence's language names, for the rules that differ.
type dialect int

const (
	otherText  dialect = iota // inline spans and other fences: read as both of the next two
	posixShell                // sh, bash, zsh fences: \ escapes the next character
	powerShell                // \ is a path separator; ` escapes the next character
	cmdShell                  // ' is not a quote and # is not a comment
)

// dialectOf returns the dialect of a fence's language.
func dialectOf(lang string) dialect {
	switch lang {
	case "cmd", "bat", "batch":
		return cmdShell
	case "powershell", "pwsh", "ps1", "ps", "posh":
		return powerShell
	case "bash", "sh", "shell", "zsh", "console":
		return posixShell
	}
	return otherText
}

// splitCommands splits shell-like text into commands. A newline always ends
// a command and any quote, and a # that starts a word comments out the rest
// of its line (not in cmd), so an apostrophe in a comment or in prose can't
// hide later lines. Outside quotes it also splits on ; & | backticks and
// parentheses, except inside a shell array (name=( … ), name+=( … )); inside double
// quotes so does a backtick; inside single quotes nothing splits. The body
// of a $( … ) is a command of its own, and the substitution stands as one
// word ($_) in the command around it, so "$(pwd)"/x.sh is still a path that
// may be inside, and cat "$(pwd)/x" stays an argument of cat. A ) that
// closes a ( or ends a case pattern inside the body ends a command there
// instead (counted outside quotes only). An unclosed $( ends at the line's
// end. A backslash escapes the next character in POSIX shells, a backtick in
// PowerShell (where it is no separator). In cmd, quotes, $( and # mean
// nothing. Inline spans and fences of no known shell are read both as a
// POSIX shell and as PowerShell (see workspaceProgramIn).
func splitCommands(code string, d dialect) []string {
	var cmds []string
	var cur strings.Builder
	cut := func() {
		cmds = append(cmds, cur.String())
		cur.Reset()
	}
	// Each open $( … ) saves the quote state, the text of the command around
	// it and the array depth; quote is the current state (0 outside quotes)
	// and array the depth of open name=( … ) arrays.
	type frame struct {
		quote byte
		outer string
		array int
		open  []byte // the body's open constructs, unquoted: ( or c for case
	}
	var stack []frame
	var quote byte
	array := 0
	for i := 0; i < len(code); i++ {
		c := code[i]
		switch {
		case c == '\n':
			for len(stack) > 0 {
				cut() // an unclosed $( … ) ends at the line's end
				cur.WriteString(stack[len(stack)-1].outer)
				stack = stack[:len(stack)-1]
			}
			quote, array = 0, 0
			cut()
		case (c == '\\' && d == posixShell || c == '`' && d == powerShell) && quote != '\'' && i+1 < len(code) && code[i+1] != '\n':
			cur.WriteByte(c)
			cur.WriteByte(code[i+1])
			i++
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
			cur.WriteByte(c)
		case c == '$' && i+1 < len(code) && code[i+1] == '(' && d != cmdShell:
			stack = append(stack, frame{quote: quote, outer: cur.String(), array: array})
			cur.Reset()
			quote, array = 0, 0
			i++
		case quote == '"':
			switch c {
			case '"':
				quote = 0
				cur.WriteByte(c)
			case '`':
				cut()
			default:
				cur.WriteByte(c)
			}
		case d != cmdShell && (c == '\'' || c == '"'):
			quote = c
			cur.WriteByte(c)
		case c == '#' && d != cmdShell && (cur.Len() == 0 || strings.ContainsRune(" \t", rune(code[i-1]))):
			for i+1 < len(code) && code[i+1] != '\n' {
				i++ // a comment
			}
		case c == '(' && i > 1 && code[i-1] == '=' && (isNameByte(code[i-2]) || code[i-2] == '+' && i > 2 && isNameByte(code[i-3])):
			array++
			cur.WriteByte(c)
		case c == ')' && array > 0:
			array--
			cur.WriteByte(c)
		case len(stack) > 0 && atCommandStart(cur.String()) && shellWord(code[i:], "case"):
			top := &stack[len(stack)-1]
			top.open = append(top.open, 'c')
			cur.WriteByte(c)
		case len(stack) > 0 && atCommandStart(cur.String()) && shellWord(code[i:], "esac"):
			top := &stack[len(stack)-1]
			if n := len(top.open); n > 0 && top.open[n-1] == 'c' {
				top.open = top.open[:n-1]
			}
			cur.WriteByte(c)
		case c == '(' && len(stack) > 0:
			top := &stack[len(stack)-1]
			top.open = append(top.open, '(')
			cut()
		case c == ')' && len(stack) > 0 && len(stack[len(stack)-1].open) > 0:
			// Ends a subshell (pop its () or a case pattern (case stays).
			top := &stack[len(stack)-1]
			if n := len(top.open); top.open[n-1] == '(' {
				top.open = top.open[:n-1]
			}
			cut()
		case c == ')' && len(stack) > 0:
			cut()
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			quote, array = top.quote, top.array
			cur.WriteString(top.outer)
			cur.WriteString("$_")
		case strings.IndexByte(";&|`()", c) >= 0:
			cut()
		default:
			cur.WriteByte(c)
		}
	}
	for len(stack) > 0 {
		cut()
		cur.WriteString(stack[len(stack)-1].outer)
		stack = stack[:len(stack)-1]
	}
	cut()
	return cmds
}

// shellWord reports whether text starts with the reserved word w (not a
// longer name, and not an assignment such as case=1).
func shellWord(text, w string) bool {
	return strings.HasPrefix(text, w) &&
		(len(text) == len(w) || !isNameByte(text[len(w)]) && text[len(w)] != '=')
}

// atCommandStart reports whether the text of a command so far ends where a
// reserved word such as case can start: nothing yet, or after then, do,
// else, {, ! or another word that starts a command.
func atCommandStart(cur string) bool {
	for _, w := range strings.Fields(cur) {
		if !reservedStart[w] {
			return false
		}
	}
	return true
}

// reservedStart holds the words after which a reserved word such as case
// can still start a command.
var reservedStart = map[string]bool{
	"then": true, "do": true, "else": true, "elif": true, "if": true, "while": true,
	"until": true, "!": true, "{": true, "time": true,
}

// unclosedQuote reports whether a line of code, read as a POSIX shell with
// \ as an escape, ends inside a quote: a sign of Windows paths such as
// "..\" that the POSIX reading gets wrong.
func unclosedQuote(code string) bool {
	for _, line := range strings.Split(code, "\n") {
		var quote byte
		for i := 0; i < len(line); i++ {
			switch c := line[i]; {
			case c == '\\' && quote != '\'':
				i++
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '\'' || c == '"':
				quote = c
			}
		}
		if quote != 0 {
			return true
		}
	}
	return false
}

// explicitRun finds a command that starts with ./, ../, .\ or ..\ in text
// with # comments removed, split only on newlines and on ; & | followed by a
// space, ignoring quotes and parentheses. It is a backstop for the scanner
// above: a scanner that misreads quotes or nesting cannot hide an explicit
// relative run written the usual way (a; ./x, a | ./x). It can report a
// quoted "; ./x" that is not a command; such text can be reworded.
func explicitRun(code string) string {
	code = lineComment.ReplaceAllString(code, "")
	for _, part := range explicitSplit.Split(code, -1) {
		part = psPrompt.ReplaceAllString(part, "")
		f := strings.Fields(part)
		for len(f) > 0 && (keywords[f[0]] || envAssignment.MatchString(f[0])) {
			f = f[1:]
		}
		if len(f) > 0 && explicitPath.MatchString(strings.TrimLeft(f[0], "\"'({")) {
			return strings.TrimSpace(part)
		}
	}
	return ""
}

// runner reports whether word names an interpreter or a wrapper.
func runner(word string) bool {
	name := commandName(word)
	return interpreters[name] || wrappers[name] || strings.HasPrefix(name, "python")
}

func isNameByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// skipCode returns the index of the last word of the inline code that starts
// at args[i]: one word, or up to the word that closes its quote.
func skipCode(args []string, i int) int {
	if i >= len(args) {
		return i
	}
	w := args[i]
	q := w[:1]
	if q != "'" && q != `"` || len(w) > 1 && strings.HasSuffix(w, q) {
		return i
	}
	for i+1 < len(args) {
		i++
		if strings.HasSuffix(args[i], q) {
			break
		}
	}
	return i
}

// shells run a script named as their first argument, or a command line.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "pwsh": true, "powershell": true}

// commandName is a command word without quotes and without an absolute path.
func commandName(word string) string {
	name := strings.Trim(word, "\"'(")
	if outsidePath.MatchString(name) {
		name = name[strings.LastIndexAny(name, `/\`)+1:]
	}
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		name = name[:len(name)-4] // go.exe, node.exe
	}
	return name
}

// scriptArg reports whether an interpreter's bare argument may name a file in
// the workspace: anything but an absolute or home path, a URL or a remote
// module or package with a version (module@v1).
func scriptArg(word string) bool {
	word = strings.Trim(word, "\"'()`;")
	if word == "" || outsidePath.MatchString(word) || strings.Contains(word, "://") || remoteName.MatchString(word) {
		return false
	}
	if runnableSuffix.MatchString(word) {
		return true
	}
	last := word[strings.LastIndexAny(word, `/\`)+1:]
	return strings.Index(last, "@") <= 0
}

// workspaceProgram returns the first command in code that runs a program from
// a path inside the workspace, or "". strict is true for a shell fence. See
// the comment at the top of this file for what counts.
func workspaceProgram(code string, strict bool) string {
	return workspaceProgramIn(code, strict, otherText)
}

// workspaceProgramIn is workspaceProgram for text in the shell dialect d.
// Text of no known shell is read both as a POSIX shell and as PowerShell
// would read it. A hit of the POSIX reading counts. A hit of the PowerShell
// reading counts when the POSIX reading leaves a quote open on a line (as
// "..\" does), or when its command word is a Windows path (tools\x,
// .\x.ps1) or an interpreter or wrapper; otherwise not, since that reading
// misreads POSIX escapes such as \".
func workspaceProgramIn(code string, strict bool, d dialect) string {
	if d == otherText {
		if hit := workspaceProgramIn(code, strict, posixShell); hit != "" {
			return hit
		}
		loose := unclosedQuote(code)
		for _, cmd := range splitCommands(code, powerShell) {
			cmd = psPrompt.ReplaceAllString(cmd, "")
			f := strings.Fields(cmd)
			for len(f) > 0 && (keywords[f[0]] || envAssignment.MatchString(f[0])) {
				f = f[1:]
			}
			if len(f) > 0 && (loose || windowsWord.MatchString(f[0]) || runner(f[0])) && programIn(f, strict) {
				return strings.TrimSpace(cmd)
			}
		}
		return ""
	}
	for _, cmd := range splitCommands(code, d) {
		cmd = psPrompt.ReplaceAllString(cmd, "")
		if programIn(strings.Fields(cmd), strict) {
			return strings.TrimSpace(cmd)
		}
	}
	return ""
}

func programIn(words []string, strict bool) bool {
	for len(words) > 0 && (keywords[words[0]] || envAssignment.MatchString(words[0])) {
		if m := arrayStart.FindStringSubmatch(words[0]); len(m) == 2 && !strings.Contains(m[1], ")") {
			// The elements of name=( … ) up to the one that closes it.
			j := 1
			for j < len(words) && !strings.Contains(words[j], ")") {
				j++
			}
			if j < len(words) {
				words = words[j:]
			}
		}
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	first := words[0]
	if strings.Trim(first, `"'`) == "$_" {
		// The program comes from a substitution ($(which python3) x.py):
		// it may be an interpreter, so any argument that looks like a
		// workspace file counts, and so does -m (python's module search).
		for _, w := range words[1:] {
			if pathLike(w) {
				return true
			}
		}
		for _, w := range words[1:] {
			if !strings.HasPrefix(w, "-") {
				break // -m counts only before the first plain argument
			}
			if pyModule.MatchString(w) {
				return true
			}
		}
		return false
	}
	name := commandName(first) // /usr/bin/env counts as env
	goRun := -1
	if name == "go" {
		for i, w := range words[1:] {
			if w == "run" {
				goRun = i + 1
				break
			}
		}
	}
	python := strings.HasPrefix(name, "python") && !strings.ContainsAny(name, `/\`)
	interp := interpreters[name] || python
	if !wrappers[name] && !interp && goRun < 0 {
		goto plain
	}
	// An interpreter or wrapper further on (after a wrapper, or inside an
	// sh -c line) is checked as a command of its own.
	for i := 1; i < len(words); i++ {
		if n := commandName(words[i]); interpreters[n] || strings.HasPrefix(n, "python") && !strings.ContainsAny(n, `/\`) || n == "go" || wrappers[n] {
			if programIn(words[i:], strict) {
				return true
			}
			break
		}
	}
	{
		args := words[1:]
		valued := valuedOptions[name]
		if goRun > 0 {
			args, valued = words[goRun+1:], valuedOptions["go run"]
		}
		if python {
			valued = valuedOptions["python"]
		}
		firstArg := !wrappers[name]
		for i := 0; i < len(args); i++ {
			bare := strings.Trim(args[i], `"'`)
			if pathLike(args[i]) {
				return true
			}
			if strings.HasPrefix(bare, "-") || strings.HasPrefix(bare, "+") {
				switch {
				case python && !strings.HasPrefix(bare, "--") && strings.IndexByte(bare, 'm') > 0:
					return true // python -m <module>, -Bm, -mpkg
				case inlineCodeOption(name, python, bare):
					firstArg = false
					if !shells[name] {
						// Skip the code (not covered); options after it are
						// still checked.
						i = skipCode(args, i+1)
					}
				case valued[bare]:
					// The option's value, which may name a program (go run
					// -exec) and may be quoted across words.
					end := skipCode(args, i+1)
					for _, v := range args[min(i+1, len(args)):min(end+1, len(args))] {
						if pathLike(v) {
							return true
						}
					}
					i = end
				}
				continue
			}
			if goRun > 0 {
				if !scriptArg(bare) {
					goto plain // module@version: the rest are its arguments
				}
				return true // go run <file or package>
			}
			if interp && name != "npx" && (bare == "." || bare == "..") {
				return true
			}
			if !firstArg {
				continue
			}
			firstArg = false
			switch name {
			case "bun", "deno":
				if bare == "test" {
					return false // a test runner
				}
			case "npx":
				if bare == "." || bare == ".." {
					return true
				}
			case ".":
				// `. file` sources it. Outside a shell fence a sentence that
				// starts with ". Word" is prose, so there only a dot name
				// (. .envrc) counts.
				if scriptArg(bare) && (strict || strings.HasPrefix(bare, ".")) {
					return true
				}
			default:
				if scriptArg(bare) {
					return true // bash setup, source .env, node tool
				}
			}
		}
	}
plain:
	bare := strings.Trim(first, "\"'()") // a subshell: (./x)
	if !workspacePath(bare) {
		return false
	}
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
		hit := workspaceProgramIn(f.body, shellFences[f.lang], dialectOf(f.lang))
		if hit == "" {
			hit = explicitRun(f.body)
		}
		if hit != "" {
			found = append(found, hit)
		}
	}
	for _, m := range inlineCodePattern.FindAllStringSubmatch(rest, -1) {
		hit := workspaceProgram(m[1], false)
		if hit == "" {
			hit = explicitRun(m[1])
		}
		if hit != "" {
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
		"```bash\ngo -C tools run .\n```",
		"```bash\ngo run -tags foo .\n```",
		"```bash\nnode ./node_modules/@s/p/x.js\nbash tools/@x.sh\n```",
		"```bash\n/usr/bin/env ./x\n```",
		"Run `/usr/bin/env bash tools/x`.",
		"```sh\nsetsid ./x\ndoas ./x\n```",
		"```sh\npython3.12 tools/x.py\npython3 -Bm tools.x\n```",
		"Run `(./x)` here.",
		"```bash\npython/setup.sh\n```",
		"Run `python_tools/run.py`.",
		"```bash\n. envfile\n```",
		"```bash\nbash ./scripts/deploy@v2.sh\nnpx ./tool@1\n```",
		"```bash\ngo run main.go\n```",
		"```bash\nsudo python3 -m tools.x\n```",
		"```bash\nenv node .\n```",
		"```bash\ntimeout 60 go run .\n```",
		"```bash\nsh -c 'python3 -m tools.x'\n```",
		"```bash\nbash -c 'go run .'\n```",
		"```bash\ngo run -tags integration .\n```",
		"```bash\npython3 -W ignore .\n```",
		"Run `source .env` first.",
		"```bash\n. .envrc\nbash setup\n```",
		"Run `node tool`.",
		"```powershell\n& $env:CLAUDE_PROJECT_DIR\\.claude\\hooks\\x.ps1\n```",
		"```cmd\n%CLAUDE_PROJECT_DIR%\\hooks\\x.bat\n```",
		"```cmd\n%CD%\\tools\\x.bat\n```",
		"```powershell\npowershell.exe -File .\\tools\\x.ps1\n```",
		"```cmd\nC:\\Go\\bin\\go.exe run .\nnode.exe tools/x.js\n```",
		"Run `bash.exe setup`.",
		"```bash\nnode --require /abs/x.js tool\nruby -I /usr/lib tool\n```",
		"```bash\neval ./x\nbuiltin source .env\n```",
		"```bash\nruby -E UTF-8 tools/x.rb\n```",
		"```bash\nruby -E UTF-8 setup\n```",
		"```bash\nruby -Ke tools/x.rb\n```",
		"```bash\nruby -e x -r ./lib/x\n```",
		"```bash\nnode -e 1 -r ./x.js\n```",
		"```bash\nperl -e 'print 1' -I ./lib x\n```",
		"```bash\nnode @scripts/x.js\nbash @setup.sh\n```",
		"```bash\n~+/tools/x\n```",
		"```bash\nbash scripts/deploy@v2.sh\npython3 tools/x@2.py\n```",
		"```bash\ncase $1 in\nstart) ./scripts/start.sh ;;\nesac\n```",
		"```bash\nf() { ./x; }\n```",
		"```bash\ndiff <(./x) y\n```",
		"```bash\nVAR=$(cmd) ./x\n```",
		"```bash\nperl -Mautodie tools/x.pl\nruby -rdate tools/x.rb\n```",
		"```bash\nbash -c \"cg sync && ./x\"\n```",
		"```bash\n# Don't forget\n./scripts/setup.sh\n```",
		"```bash\ncat <<EOF\nit's\nEOF\n./x run\n```",
		"```bash\necho it\\'s; ./x\n```",
		"```cmd\necho it's & .\\x.bat\n```",
		"```bash\necho \"$(a; ./x)\"\n```",
		"```zsh\ndiff =(./x) y\n```",
		"```bash\nperl -ie tools/x.pl\nperl -pie tools/x.pl\nruby -ie tools/x.rb\n```",
		"```bash\n$(pwd)/scripts/x.sh\n```",
		"```bash\n$(dirname \"$0\")/x.sh\n```",
		"```cmd\necho # & .\\x.bat\n```",
		"```powershell\ncd ..\\; .\\x.ps1\n```",
		"```powershell\nSet-Location \"..\\\"; .\\x.ps1\n```",
		"```cmd\ncd tools\\& .\\x.bat\n```",
		"```bash\npython3 $(x) -m tools.x\n```",
		"```bash\nbash $(x) setup\n```",
		"```bash\nsource $(x) .env\n```",
		"```bash\nVAR=\"$(cmd)\" ./x\n```",
		"```bash\nVAR=$(cmd)x ./x\n```",
		"`X=\"$(pwd)\" ./x`",
		"`bash $(pwd)/scripts/setup`",
		"```bash\ntags=(\"$(git tag)\") && ./scripts/release.sh\n```",
		"```powershell\nSet-Location \"$env:CLAUDE_PROJECT_DIR\\\"; .\\x.ps1\n```",
		"```cmd\necho Step #2 & .\\setup.bat\n```",
		"```bash\necho $(case x in a) ./x;; esac)\n```",
		"```bash\necho \"$( (cd t); ./x )\"\n```",
		"`cd ..\\; .\\x.ps1`",
		"`cd tools\\& .\\x.bat`",
		"`Set-Location \"..\\\"; .\\x.ps1`",
		"```batch\ncd tools\\& .\\x.bat\n```",
		"```ps\ncd ..\\; .\\x.ps1\n```",
		"```powershell\necho \"`\"\"; .\\x.ps1\n```",
		"```bash\n$(which python3) tools/x.py\n$(command -v node) ./x.js\n```",
		"```bash\ncd \"$(echo \"(\")\" && ./x\n```",
		"```bash\nn=\"$(grep -c \"(\" f)\" && ./scripts/x.sh\n```",
		"```bash\ntest \"$(grep -c case f)\" -gt 0 && ./scripts/x.sh\n```",
		"```bash\necho \"$(case x in a) y;; esac; (cd t); ./x)\"\n```",
		"```bash\necho \"$(echo \")\"; (cd t); ./x)\"\n```",
		"```bash\necho \"$(echo esac; case x in a) ./x;; esac)\"\n```",
		"`echo it\\'s; ./x`",
		"```\necho it\\'s; ./x\n```",
		"```batch\ntools\\cg\n```",
		"```ps\ntools\\cg\n```",
		"```posh\ntools/cg\n```",
		"```bash\nX=\"=(\" ./x\n```",
		"```bash\nOPTS=\"--x=(y\" ./tool\n```",
		"```bash\necho \"$( (case x in a) y;; esac); ./x)\"\n```",
		"`echo \"$( (case x in a) y;; esac); ./x)\"`",
		"```bash\necho \"$(if t; then case x in a) y;; esac; fi; ./x)\"\n```",
		"```bash\necho \"$(for a in b; do case x in a) y;; esac; done; ./x)\"\n```",
		"```bash\necho \"$({ case x in a) y;; esac; }; ./x)\"\n```",
		"```bash\n$(which python3) -mtools.check\n```",
		"```bash\necho \"$(x; case=1)\" ./x\n```",
		"```bash\necho \"$(if true; then case x in a) ./x;; esac; fi)\"\n```",
		"`cd \"C:\\\"; python tools/x.py`",
		"`cd \"C:\\work\\\"; python -m tools.check`",
		"```text\ncd \"C:\\\"; node tools/x.js\n```",
		"`Get-Content \"$HOME\\\" | python tools/x.py`",
		"`Set-Location \"..\\\"; tools/x.ps1`",
		"`cd \"..\\\"; python tools/x.py`",
		"`cd \"..\\\"; bin/cg sync`",
		"```bash\n$(which python3) -u -m tools.check\n\"$(command -v python3)\" -B -m tools.check\n$(which python3) -Bm tools.check\n```",
		"```text\nWrite-Host \"C:\\x\\\"; node tools/x.js\n```",
		"```bash\necho \"$(sort > case)\"; python3 tools/x.py\n```",
		"```bash\necho \"$(x > case)\";./x\n```",
		"```bash\necho \"$(echo { case)\";tools/x.sh\n```",
		"```bash\n\"$(command -v python3)\" -m tools.check\n```",
		"```bash\necho \"$(grep -c 'a case b' f)\"; ./x\necho \"$(printf '(')\"; ./x\n```",
		"`echo \"a \\\"b\"; ./x`",
		"```powershell\nSet-Location \"$env:TEMP\\\"; .\\x.ps1\n```",
		"```bash\necho \"$(cd tools; ./x)\"\n```",
		"```bash\necho \"a \\\"b\"; ./x\n```",
		"```bash\n# Don't run this as root\n./.cg/bin/cg sync\n```",
		"```bash\n# Build the workspace's helper\ncg sync\n.cg/bin/cg sync\n```",
		"```text\nIt's an example\n./x run\n```",
		"```bash\necho \\\"hi\n./x\n```",
		"```bash\n\"$(pwd)\"/scripts/x.sh\nbash \"$(pwd)/scripts/x.sh\"\n```",
		"```powershell\n& \"$env:CLAUDE_PROJECT_DIR\\.claude\\hooks\\x.ps1\"\n```",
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
		"```bash\ngo run github.com/mnemcik/consigliere@latest sync\n```",
		"```bash\nnpx -y @modelcontextprotocol/server-filesystem /tmp\nnpx @biomejs/biome check\n```",
		"```bash\nsudo git clone git@github.com:o/r.git\n```",
		"```bash\ngo run -pgo off github.com/a/b@latest\n```",
		"```bash\n${HOME}/.local/bin/cg sync\n```",
		"```bash\ncat \"$(git rev-parse --show-toplevel)/README.md\"\nls \"$(pwd)/docs\"\nls \"$(pwd)\"/docs\n```",
		"```bash\nmkdir -p \"$(dirname \"$f\")/sub\"\nexport PATH=\"$(pwd)/bin:$PATH\"\n```",
		"```bash\necho $(date) done\ncp $(which cg) ./bin/\n```",
		"```bash\nfiles+=( projects/a/README.md )\n```",
		"```bash\n$(which cg) sync\n```",
		"```bash\nfiles=(\"docs/a.md\" \"docs/b.md\")\nfiles=('docs/a.md' 'docs/b.md')\nfiles=(\"README.md\" docs/x.md)\n```",
		"`grep -E \"\\\"(a|b)\\\"\" docs/x.md`",
		"```json\n{\"cmd\": \"say \\\"hi; ok\\\" docs/x.md\"}\n```",
		"```bash\n$(which git) commit -m \"msg\"\n```",
		"```bash\nfiles=(\"projects/a/README.md\" docs/x.md)\n```",
		"```bash\nsed -i \"s|../templates|./templates|g\" x.md\n```",
		"`grep -E \"a|./b\" f`",
		"```bash\n# Do not run the binary directly; ./bin/cg may be stale\n```",
		"```bash\nfiles=( projects/a/README.md )\nfiles=(README.md docs/x.md)\n```",
		"```bash\ncp \"$(git rev-parse --show-toplevel)\"/x.md docs/\nls $(dirname x)/foo\necho \"$(pwd)/projects exists\"\n```",
		"```powershell\n& \"${env:LOCALAPPDATA}\\cg\\cg.exe\" sync\n```",
		"```bash\ngo run -ldflags \"-X main.v=1\" github.com/a/b@latest\n```",
		"```powershell\npwsh -NoProfile -ExecutionPolicy Bypass -Command \"cg sync\"\n```",
		"```bash\nperl -ne 'print' file\nnode -pe 1+1\nperl -pi -e 's/a/b/' README.md\n```",
		"```bash\nnode -p \"require('./package.json').version\"\nfiles=(projects/*/README.md)\n```",
		"```powershell\npwsh -File C:\\tools\\x.ps1\n& \"$env:LOCALAPPDATA\\cg\\cg.exe\" sync\n```",
		"```bash\nbash $HOME/bin/x.sh\n```",
		"```bash\nsudo -u root cg sync\ntimeout -s KILL 5 cg sync\n```",
	}
	for _, doc := range good {
		if hits := findWorkspacePrograms(doc); len(hits) != 0 {
			t.Errorf("false positive in %q: %q", doc, hits)
		}
	}
}
