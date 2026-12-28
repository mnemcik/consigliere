package pushpolicy

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// The rule for `git push`: a repository declared `pr` gets an allow only when
// the whole command can be read (readCommands), everything in it is known
// (planPush), and every target of every push is clearly a branch other than
// the default one (pushRepo.judge). When it can be read but other commands
// stand beside the push, a push to the default branch is still denied
// (denyPush). An allow also needs a table row that names this very repository
// (declares), while a deny goes by the wider Lookup. Anything else gets no answer, so the normal permission flow
// decides: branch protection on the server is what stops a push. A repository declared `direct` is read
// the same way, but its pushes may go to any branch of origin.

var (
	// pushRe finds a text that may hold a `git push`, also with options between
	// the two words, in quotes too. Only such a command is read.
	pushRe = regexp.MustCompile("(?s)(^|[\\s;&|()\"'`{}])git[\\s>](.*\\s)?push([\\s;&|()<>\"'`{}]|$)")
	// branchNameRe is a plain branch name: nothing git reads as an expression
	// or a pattern.
	branchNameRe = regexp.MustCompile(`^[\pL\pN_][\pL\pN_./#%+=,@-]*$`)
	shortFlagsRe = regexp.MustCompile(`^-[ufvqnd46]+$`)
)

// maxPushRepos and maxPushNames cap how many folders and branch names git is
// asked about: each takes a few git processes, and a hook that takes too long
// decides nothing. A name past the cap is still compared with the default
// branch, and in a folder past it that is taken to be main; neither gets an
// allow.
const (
	maxPushRepos = 8
	maxPushNames = 16
)

// maxPushFolders caps the folders a command is followed through. One that goes
// through more counts as a command cg can't read.
const maxPushFolders = 64

// maxGitFolders caps the `-C` folders cg looks for on disk, each from every
// folder the command may be in.
const maxGitFolders = 1000

// pushGate decides the pushes in a command that pushRe matches.
func pushGate(ctx context.Context, areasDir string, in *GateInput) (string, bool) {
	repos := newPushRepos(areasDir, in)
	dir, pushes, ok := planPush(in)
	if !ok {
		return denyPush(ctx, repos, in)
	}
	if len(pushes) == 0 {
		return "", false // `git commit -m "… git push …"`
	}
	repo, options, twoReadings := repos.at(ctx, dir), false, false
	switch repo.policy {
	case Direct:
		repo.load(ctx)
	case PR:
	default:
		return "", false
	}
	var branches []string
	sure := true
	slices.SortStableFunc(pushes, gitCall.plainFirst)
	for _, p := range pushes {
		v := repo.judge(ctx, wordTexts(p.args))
		if v.deny != "" {
			if repo.policy == Direct {
				return "", false // no single branch
			}
			return permission("deny", v.deny), true
		}
		options = options || p.options
		twoReadings = twoReadings || p.twoReadings
		// A setting can name a program that git runs, so `-c` gets no allow.
		sure = sure && !v.unsure && !p.settings
		for _, b := range v.branches {
			if !slices.Contains(branches, b) {
				branches = append(branches, b)
			}
		}
	}
	if !sure || len(branches) == 0 || !gitx.FoundByDotGit(ctx, dir) {
		// A second reading has names of its own to ask about. Past the cap on
		// names, denyPush can still find a refusal: it asks about fewer, as it
		// says nothing about HEAD.
		if twoReadings || options && repos.asked.capped {
			return denyPush(ctx, newPushRepos(areasDir, in), in)
		}
		return "", false
	}
	if !repo.named || repo.otherProgram {
		return "", false // nothing in the push itself is unclear, so no second look
	}
	if in.NoAllow {
		return "", false
	}
	if repo.policy == Direct {
		return permission("allow", "area declares direct-push policy for "+session.Neutralise(repo.slug)), true
	}
	return permission("allow", "area declares PR-only policy for "+session.Neutralise(repo.slug)+
		"; pushing feature branch "+session.Neutralise(strings.Join(branches, ", "))+" is allowed (PR enforcement happens at merge time on the host)"), true
}

// denyPush decides a command that may not get an allow: it denies a push to the
// default branch of a PR-only repository when cg can read the whole command.
func denyPush(ctx context.Context, repos *pushRepos, in *GateInput) (string, bool) {
	pushes, ok := placePushes(in)
	if !ok {
		return "", false
	}
	slices.SortStableFunc(pushes, func(a, b placedPush) int { return a.plainFirst(b.gitCall) })
	for _, p := range pushes {
		if len(p.folders) > 0 && !repos.room(p.dir) {
			continue
		}
		repo := repos.at(ctx, p.dir)
		if repo.policy != PR {
			continue
		}
		repo.mayMove = true
		if v := repo.judge(ctx, wordTexts(p.args)); v.deny != "" {
			return permission("deny", v.deny), true
		}
	}
	return "", false
}

// placedPush is a push and a folder it may run in.
type placedPush struct {
	gitCall
	dir string
}

// shellState is a folder the shell may be in after a command, and whether that
// command may have worked there and may have failed. A folder has one state, so
// that the next command is followed only once from it.
type shellState struct {
	dir            string
	worked, failed bool
}

// shellKeywords change how the words after them are run.
var shellKeywords = []string{
	"if", "then", "elif", "else", "fi", "for", "while", "until", "select", "do", "done", "case", "esac",
	"function", "coproc", "time", "foreach", "end", "repeat",
}

// placePushes returns every push in the command with each folder it may run
// in. It follows the command as the shell does, where each part may work or
// fail. ok is false when cg can't read the whole command.
func placePushes(in *GateInput) (pushes []placedPush, ok bool) {
	cmds, ok := readCommands(in.Command)
	if !ok {
		return nil, false
	}
	start := hookCwd(in)
	states, seen := []shellState{{dir: start, worked: true}}, []string{start}
	entered, gitFolders := folderCache{}, folderCache{}
	for i, c := range cmds {
		name := c.words[0].text
		if slices.Contains(shellKeywords, name) || strings.Contains(name, "=") || oddFolderChange(c.words, hookCwd(in)) || c.after == "|" && !lineFilter(name, c.words[1:]) {
			return nil, false
		}
		calls := pushCalls(c.words)
		var next []shellState // after a `cd`; other commands stay in the folder
		add := func(dir string, worked, failed bool) {
			at := slices.IndexFunc(next, func(st shellState) bool { return st.dir == dir })
			if at < 0 {
				at, next = len(next), append(next, shellState{dir: dir})
			}
			next[at].worked = next[at].worked || worked
			next[at].failed = next[at].failed || failed
			if !slices.Contains(seen, dir) {
				seen = append(seen, dir)
			}
		}
		for at, st := range states {
			// After `&&` and `||` the shell may skip the command.
			runs := c.after != "&&" && c.after != "||" || c.after == "&&" && st.worked || c.after == "||" && st.failed
			if runs {
				for _, call := range calls {
					if dir, ok := gitFolders.follow(call.folders, st.dir); ok {
						pushes = append(pushes, placedPush{call, dir})
					}
				}
			}
			if name != "cd" {
				states[at].worked, states[at].failed = st.worked || runs, st.failed || runs
				continue
			}
			if c.after == "||" && st.worked {
				add(st.dir, true, false)
			}
			if runs {
				to, entered := entered.get(cdFolder(c.words), st.dir, entersFolder)
				if entered {
					add(to, true, false)
				}
				if !entered || i+1 < len(cmds) && cmds[i+1].after == "|" { // in a pipe, in a shell of its own
					add(st.dir, true, true)
				} else if unknownRoot(to) {
					add(st.dir, false, true)
				}
			}
			if c.after == "&&" && st.failed {
				add(st.dir, false, true)
			}
		}
		if len(seen) > maxPushFolders {
			return nil, false
		}
		if name == "cd" {
			states = next
		}
	}
	return pushes, true
}

// folderCache keeps what the disk said about a folder: a command can name one
// often.
type folderCache map[folderStep]folderResult

type folderStep struct {
	base string
	word shellWord
}

type folderResult struct {
	dir string
	ok  bool
}

func (c folderCache) get(w shellWord, base string, ask func(shellWord, string) (string, bool)) (string, bool) {
	s := folderStep{base, w}
	r, ok := c[s]
	if !ok {
		r.dir, r.ok = ask(w, base)
		c[s] = r
	}
	return r.dir, r.ok
}

// follow is the folder that the `-C` options of a git command lead to from
// base. ok is false when cg can't read one of them, or has looked for
// maxGitFolders already.
func (c folderCache) follow(folders []shellWord, base string) (dir string, ok bool) {
	for _, w := range folders {
		if len(c) >= maxGitFolders {
			return "", false
		}
		if base, ok = c.get(w, base, gitFolder); !ok {
			return "", false
		}
	}
	return base, true
}

// gitFolder is the folder `git -C w` runs in from base. It is read as `cd w`
// is, but git reads it and not the shell: CDPATH doesn't count.
func gitFolder(w shellWord, base string) (dir string, ok bool) {
	if w.status || w.text == "" {
		return "", false
	}
	if p := shellPath(w.text); !w.home && !filepath.IsAbs(p) {
		if os.IsPathSeparator(p[0]) || filepath.VolumeName(p) != "" || unknownRoot(base) {
			return "", false // on Windows: a folder cg doesn't know
		}
		w.text = "./" + w.text
	}
	if shellsDiffer(w, base) {
		return "", false
	}
	return existingFolder(w, base)
}

const (
	gitName  = "git"
	pushName = "push"
)

// gitCall is a `git push`, `git add` or `git commit` with the options before
// that word.
type gitCall struct {
	name     string
	args     []shellWord
	folders  []shellWord // the values of `-C`
	settings bool        // it has a `-c`
	options  bool        // it has any option before its name
	// twoReadings: pushCalls reads another push in the same words.
	twoReadings bool
}

// plainFirst sorts the calls without options first: the others must not use up
// what cg asks git about (maxPushRepos, maxPushNames) before them.
func (c gitCall) plainFirst(d gitCall) int {
	switch {
	case c.options == d.options:
		return 0
	case d.options:
		return -1
	}
	return 1
}

// gitOptions are the options before git's command that change nothing for a
// push.
var gitOptions = map[string]bool{"--no-pager": true, "-P": true, "--no-optional-locks": true, "--no-advice": true}

// gitSettingRe matches the settings that `-c` may name: none can change which
// repository or branch a push names.
var gitSettingRe = regexp.MustCompile(`(?i)^((http|credential|user|commit|gpg|advice|color)\.[^=]|core\.(sshcommand|askpass|hookspath|pager)(=|$))`)

// readGit reads the words after `git`. ok is false when it isn't a push, an
// add or a commit, or has an option that cg doesn't read. end is where its
// options end: a value of `-C` or `-c` is never taken for a command.
func readGit(words []shellWord) (c gitCall, end int, ok bool) {
	ok = true
	for ; end < len(words) && strings.HasPrefix(words[end].text, "-"); end++ {
		c.options = true
		switch w := words[end].text; {
		case w == "-C" || w == "-c":
			end++
			if end == len(words) {
				return c, end, false
			}
			if w == "-C" {
				c.folders = append(c.folders, words[end])
			} else {
				c.settings = true
				ok = ok && gitSettingRe.MatchString(words[end].text)
			}
		case !gitOptions[w]:
			ok = false
		}
	}
	if end == len(words) {
		return c, end, false
	}
	c.name, c.args = words[end].text, words[end+1:]
	return c, end, ok && (c.name == pushName || c.name == "add" || c.name == "commit")
}

// pushCalls returns the push in a command, read in two ways. The first is a
// `git push` without anything between the two words, whatever stands before
// it: another program may run it (`sudo git push`), with options and a user
// `git` of its own (`strace -u git -C git push`). The second skips the options
// of each `git`. It is judged after the others, so it takes no deny from them.
func pushCalls(words []shellWord) (calls []gitCall) {
	switch words[0].text {
	case "echo":
		return nil
	case gitName:
		if c, _, ok := readGit(words[1:]); ok && c.name != pushName {
			return nil // what follows an add or a commit is text or files
		}
	}
	plain := plainPush(words)
	if plain >= 0 {
		calls = append(calls, gitCall{name: pushName, args: words[plain+2:]})
	}
	for i := 0; i < len(words); i++ {
		if words[i].text != gitName {
			continue
		}
		c, end, ok := readGit(words[i+1:])
		if ok {
			if c.name == pushName && i != plain {
				c.options = true
				calls = append(calls, c)
			}
			break
		}
		i += end
	}
	return calls
}

// plainPush is where the first `git push` without options between the two words
// starts, -1 when there is none.
func plainPush(words []shellWord) int {
	for i := range len(words) - 1 {
		if words[i].text != gitName {
			continue
		}
		switch words[i+1].text {
		case "add", "commit":
			return -1
		case pushName:
			return i
		}
	}
	return -1
}

// oddFolderChange reports whether a command may change the folder in a way cg
// doesn't read: it reads only `cd` and `cd <folder>`, to a folder that every
// shell finds in the same place.
func oddFolderChange(words []shellWord, start string) bool {
	name, args := words[0].text, words[1:]
	switch name {
	case "pushd", "popd":
		return true
	case "command", "builtin":
		if len(args) > 0 && (args[0].text == "-v" || args[0].text == "-V") {
			return false // only says what `cd` is
		}
		return slices.ContainsFunc(args, func(w shellWord) bool { return w.text == "cd" || w.text == "pushd" || w.text == "popd" })
	case "cd":
		return len(args) > 1 || len(args) == 1 && (args[0].status || strings.HasPrefix(args[0].text, "-") || strings.HasPrefix(args[0].text, "+")) ||
			shellsDiffer(cdFolder(words), start)
	}
	return false
}

// cdFolder is the folder that `cd` names: the home folder when it names none.
func cdFolder(words []shellWord) shellWord {
	if len(words) > 1 {
		return words[1]
	}
	return shellWord{text: "~/", home: true}
}

// shellsDiffer reports whether shells may look for a folder in different
// places. That is so when a path it depends on has a `..`, which some take by
// name and some through a link: the folder itself, the home folder and, for a
// relative one, PWD and the folder the command starts in. CDPATH adds places.
func shellsDiffer(w shellWord, start string) bool {
	switch {
	case hasParent(w.text):
		return true
	case w.home:
		home, _ := homeFolder()
		return hasParent(home)
	}
	p := filepath.ToSlash(shellPath(w.text))
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
		return false
	}
	return hasParent(os.Getenv("PWD")) || hasParent(start) || os.Getenv("CDPATH") != "" && !strings.HasPrefix(p, "./")
}

func hasParent(p string) bool {
	return slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..")
}

// entersFolder returns the folder that `cd w` leaves the shell in, from base.
// entered is false when it stays in base.
func entersFolder(w shellWord, base string) (dir string, entered bool) {
	if p := shellPath(w.text); unknownRoot(p) {
		return p, true // no folder cg knows
	}
	return existingFolder(w, base)
}

// planPush reads the whole command: each `git push`, and the one folder that
// all its git commands run in. ok is false when a part of it can't be read, or
// isn't one of the commands that may stand beside a push:
//   - one `cd <folder>` at the start, to a folder that exists
//   - `git add` and `git commit`, without `-c`
//   - `echo` with plain text or `$?`
//   - `| tail`, `| head` or `| cat` with only a line count
func planPush(in *GateInput) (dir string, pushes []gitCall, ok bool) {
	dir = hookCwd(in)
	gitDir, folders := "", folderCache{}
	cmds, ok := readCommands(in.Command)
	if !ok {
		return "", nil, false
	}
	for i, c := range cmds {
		name, args := c.words[0].text, c.words[1:]
		known := false
		switch {
		case c.words[0].special():
		case c.after == "|":
			known = lineFilter(name, args)
		case name == "cd":
			if i == 0 && len(args) == 1 && !oddFolderChange(c.words, hookCwd(in)) && (len(cmds) == 1 || cmds[1].after != "|" && cmds[1].after != "||") {
				dir, known = existingFolder(args[0], dir)
			}
		case name == "echo":
			known = !slices.ContainsFunc(args, func(w shellWord) bool { return w.home })
		case name == gitName:
			call, _, readable := readGit(args)
			if !readable || call.settings && call.name != pushName || slices.ContainsFunc(call.args, shellWord.special) {
				break
			}
			to, found := folders.follow(call.folders, dir)
			if !hasParent(to) {
				to = filepath.Clean(to)
			}
			if known = found && (gitDir == "" || to == gitDir); known {
				gitDir = to
			}
			if call.name == pushName {
				call.twoReadings = len(pushCalls(c.words)) > 1
				pushes = append(pushes, call)
			}
		}
		if !known {
			return "", nil, false
		}
	}
	return gitDir, pushes, true
}

func wordTexts(words []shellWord) []string {
	out := make([]string, 0, len(words))
	for _, w := range words {
		out = append(out, w.text)
	}
	return out
}

// shellPath is a path as the shell writes it, for this platform: on Windows,
// Git Bash writes `/c/x` for `C:/x`.
func shellPath(p string) string {
	if runtime.GOOS == "windows" {
		return drivePath(p)
	}
	return p
}

// drivePath turns `/c` and `/c/x` into `c:/` and `c:/x`.
func drivePath(p string) string {
	if len(p) < 2 || p[0] != '/' || (p[1]|0x20) < 'a' || (p[1]|0x20) > 'z' || len(p) > 2 && p[2] != '/' {
		return p
	}
	return p[1:2] + ":/" + strings.TrimPrefix(p[2:], "/")
}

// unknownRoot reports whether p starts at a root that only the shell knows:
// on Windows, `/tmp` is a folder of Git Bash's own.
func unknownRoot(p string) bool { return strings.HasPrefix(p, "/") && !filepath.IsAbs(p) }

// canEnter reports whether path is a folder the shell can enter.
func canEnter(path string) bool {
	if path == "" {
		return false
	}
	fi, err := os.Stat(path + string(filepath.Separator) + ".") //nolint:gosec // only looks, at the folder the shell would enter
	return err == nil && fi.IsDir()
}

// existingFolder is the folder `cd w` goes to from base, if there is one.
func existingFolder(w shellWord, base string) (string, bool) {
	p := shellPath(w.text)
	if p == "" || unknownRoot(p) {
		return "", false
	}
	if w.home {
		home, ok := homeFolder()
		p = strings.TrimLeft(strings.TrimPrefix(p, "~/"), "/")
		if !ok || filepath.VolumeName(p) != "" || filepath.IsAbs(p) {
			return "", false // `~/C:/x` is no folder
		}
		base = home
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	return p, canEnter(p)
}

// homeFolder is the folder that the shell's `~` stands for, if cg knows it.
func homeFolder() (string, bool) {
	home := shellPath(os.Getenv("HOME")) // on Windows too, in Git Bash
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", false
		}
	}
	return home, filepath.IsAbs(home)
}

var lineCountRe = regexp.MustCompile(`^(-n ?|-)\d+$`)

// lineFilter reports whether a command after a pipe only passes lines on.
func lineFilter(name string, args []shellWord) bool {
	switch {
	case slices.ContainsFunc(args, shellWord.special):
		return false
	case name == "cat":
		return len(args) == 0
	case name == "head", name == "tail":
		return len(args) == 0 || lineCountRe.MatchString(strings.Join(wordTexts(args), " "))
	}
	return false
}

// shellWord is one word of a command, with its quotes removed.
type shellWord struct {
	text   string
	status bool // it holds `$?`, kept as written in text
	home   bool // it starts with an unquoted `~/`
}

// special reports whether the shell changes the word's text.
func (w shellWord) special() bool { return w.status || w.home }

// shellCommand is one simple command. after is the operator before it: "" for
// the first one, "&&", "||", ";", "|" or a line break.
type shellCommand struct {
	words []shellWord
	after string
}

// safeRedirectRe matches the redirections that write no file. `&>` isn't one:
// a plain sh reads its `&` as "in the background".
var safeRedirectRe = regexp.MustCompile(`^([12]?>(&[12]|>?[ \t]*/dev/null))([\s;&|]|$)`)

// maxRedirect is how many characters of a redirection are read.
const maxRedirect = 32

// plainUnquoted are the characters, beside letters and digits, that no shell
// gives a meaning in an unquoted word.
const plainUnquoted = "_./:@%+,=-"

// readCommands splits a command line into its simple commands. ok is false
// when it holds anything but plain and quoted words, `$?`, the operators
// `&&`, `||`, `;`, `|` and line breaks, and redirections that write no file:
// what it doesn't know, it doesn't guess.
func readCommands(s string) (cmds []shellCommand, ok bool) {
	r := commandReader{src: []rune(s)}
	for r.pos < len(r.src) {
		if !r.step() {
			return nil, false
		}
	}
	r.endWord()
	if len(r.cur.words) == 0 {
		// Only `;` or a line break may end the command.
		return r.cmds, r.cur.after == "" || r.cur.after == ";" || r.cur.after == "\n"
	}
	return append(r.cmds, r.cur), true
}

type commandReader struct {
	src    []rune
	pos    int
	cmds   []shellCommand
	cur    shellCommand
	word   shellWord
	text   []rune // the word's text so far
	inWord bool
}

func (r *commandReader) add(c rune) {
	r.text = append(r.text, c)
	r.inWord = true
}

func (r *commandReader) endWord() {
	if r.inWord {
		r.word.text = string(r.text)
		r.cur.words = append(r.cur.words, r.word)
	}
	r.word, r.text, r.inWord = shellWord{}, r.text[:0], false
}

// next is the character after the current one, 0 past the end.
func (r *commandReader) next() rune {
	if r.pos+1 < len(r.src) {
		return r.src[r.pos+1]
	}
	return 0
}

// step reads one character, escape, quoted string, redirection or operator.
func (r *commandReader) step() bool {
	c := r.src[r.pos]
	if r.redirection() {
		return true
	}
	switch {
	case c == ' ' || c == '\t':
		r.endWord()
	case c == '\'':
		return r.single()
	case c == '"':
		return r.double()
	case c == '\\':
		escaped := r.next()
		if escaped != '\n' && !printable(escaped) {
			return false
		}
		r.pos++
		if escaped != '\n' { // an escaped line break is no character
			r.add(escaped)
		}
	case c == '$' && r.next() == '?':
		if !r.endsAt(r.pos + 2) {
			return false
		}
		r.add(c)
		r.pos++
		r.add('?')
		r.word.status = true
	case c == '~' && !r.inWord && r.next() == '/':
		r.add(c)
		r.word.home = true
	case c == '=' && len(r.text) == 0:
		return false // zsh reads `=name` as a path, after empty quotes too
	case unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune(plainUnquoted, c):
		r.add(c)
	case strings.ContainsRune(";\n&|", c):
		return r.operator(c)
	default:
		return false
	}
	r.pos++
	return true
}

// redirection reads a redirection that writes no file, if one starts here.
func (r *commandReader) redirection() bool {
	starts := "12>"
	if r.inWord {
		if r.src[r.pos] != '>' {
			return false // before the look at the whole word
		}
		// Right after a word (`feat>/dev/null`), unless it is a number, which
		// belongs to the redirection.
		starts = ">"
		if !slices.ContainsFunc(r.text, func(c rune) bool { return !unicode.IsDigit(c) }) {
			return false
		}
	}
	if !strings.ContainsRune(starts, r.src[r.pos]) {
		return false
	}
	rest := string(r.src[r.pos:min(len(r.src), r.pos+maxRedirect)])
	if len(r.src) > r.pos+maxRedirect {
		rest += "x" // the text goes on: its cut isn't its end
	}
	m := safeRedirectRe.FindStringSubmatch(rest)
	if m == nil {
		return false
	}
	r.endWord()
	r.pos += len(m[1]) // ASCII only
	return true
}

func (r *commandReader) operator(c rune) bool {
	op := string(c)
	if (c == '&' || c == '|') && r.next() == c {
		op += string(c)
	}
	if op == "&" || op == "|" && r.next() == '&' {
		return false
	}
	r.pos += len(op)
	r.endWord()
	if len(r.cur.words) == 0 {
		// A line break may follow an operator, or stand on its own.
		return op == "\n"
	}
	r.cmds = append(r.cmds, r.cur)
	r.cur = shellCommand{after: op}
	return true
}

// zsh reads some characters right after `$?` as a part of it (`$?[…]`, `$?:h`),
// and runs what stands in them. So `$?` is read only where its word ends, or
// before a blank in quotes.

// pastBreaks skips the escaped line breaks at a position.
func (r *commandReader) pastBreaks(at int) int {
	for at+1 < len(r.src) && r.src[at] == '\\' && r.src[at+1] == '\n' {
		at += 2
	}
	return at
}

func (r *commandReader) blankAt(at int) bool {
	return at < len(r.src) && strings.ContainsRune(" \t\n", r.src[at])
}

// endsAt reports whether an unquoted word ends at a position.
func (r *commandReader) endsAt(at int) bool {
	at = r.pastBreaks(at)
	return at >= len(r.src) || r.blankAt(at) || strings.ContainsRune(";&|", r.src[at])
}

func (r *commandReader) single() bool {
	r.inWord = true
	for r.pos++; r.pos < len(r.src); r.pos++ {
		c := r.src[r.pos]
		switch {
		case c == '\'':
			r.pos++
			return true
		case !printable(c):
			return false
		}
		r.add(c)
	}
	return false
}

func (r *commandReader) double() bool {
	r.inWord = true
	for r.pos++; r.pos < len(r.src); r.pos++ {
		c := r.src[r.pos]
		switch {
		case c == '"':
			r.pos++
			return true
		case c == '`' || !printable(c):
			return false
		case c == '$':
			if r.next() != '?' {
				return false
			}
			at := r.pastBreaks(r.pos + 2)
			if at < len(r.src) && r.src[at] == '"' {
				if !r.endsAt(at + 1) {
					return false
				}
			} else if !r.blankAt(at) {
				return false
			}
			r.word.status = true
		case c == '\\' && r.next() == '\n':
			r.pos++
			continue
		case c == '\\' && strings.ContainsRune("$`\"\\", r.next()):
			r.pos++
			c = r.src[r.pos]
		}
		r.add(c)
	}
	return false
}

// printable reports whether c may stand in a quoted word: a line break and a
// tab may, other control characters may not.
func printable(c rune) bool { return c >= ' ' && c != 0x7f || c == '\n' || c == '\t' }

// pushRepos are the repositories of one command, read once per folder.
type pushRepos struct {
	contents []string // of the area files
	refused  bool     // see areaContents
	sshHosts []string
	byDir    map[string]*pushRepo
	asked    askedNames
}

func newPushRepos(areasDir string, in *GateInput) *pushRepos {
	contents, refused := areaContents(areasDir)
	return &pushRepos{contents: contents, refused: refused, sshHosts: in.GitHubSSHHosts, byDir: map[string]*pushRepo{}}
}

// askedNames counts the names git was asked about in one command, over all its
// folders: as branches, as branches of origin and as sources.
type askedNames struct {
	branches, atOrigin, sources int
	capped                      bool // a name was past maxPushNames
}

// more counts one more name, unless there were maxPushNames.
func (rs *pushRepos) more(n *int) bool {
	if *n >= maxPushNames {
		rs.asked.capped = true
		return false
	}
	*n++
	return true
}

// room reports whether git may still be asked about a folder that `-C` names.
func (rs *pushRepos) room(dir string) bool {
	_, ok := rs.byDir[dir]
	return ok || len(rs.byDir) < maxPushRepos
}

func (rs *pushRepos) at(ctx context.Context, dir string) *pushRepo {
	if r, ok := rs.byDir[dir]; ok {
		return r
	}
	r := &pushRepo{all: rs, dir: dir, policy: Unknown, aliases: map[string]string{}, local: map[string]bool{}, origin: map[string]bool{}, tags: map[string]bool{}}
	rs.byDir[dir] = r
	out, err := gitx.RunRaw(ctx, dir, "remote", "get-url", originRemote)
	if err != nil {
		return r
	}
	// As git has it: a blank at either end is a part of the address.
	remote := strings.TrimSuffix(string(out), "\n")
	if strings.TrimSpace(remote) == "" {
		return r
	}
	r.slug = slugFromRemote(remote)
	r.policy = lookup(rs.contents, rs.refused, r.slug)
	// The slug keeps a `.git` with a slash after it, and then misses rows that
	// disagree, so an allow also needs the policy found without them.
	plain := slugFromRemote(strings.TrimRight(remote, "/"))
	r.named = r.policy != Unknown && lookup(rs.contents, rs.refused, plain) == r.policy && declares(rs.contents, remote, r.policy, rs.sshHosts)
	switch {
	case r.policy != PR:
	case len(rs.byDir) > maxPushRepos:
		r.def, r.unsure = "main", true
	default:
		r.load(ctx)
	}
	return r
}

const (
	originRemote = "origin"
	headName     = "HEAD"
)

// pushRepo is what decides where a push from a folder goes.
type pushRepo struct {
	all               *pushRepos
	dir, slug, policy string
	named             bool   // a table row names this very repository, with this policy
	def               string // the default branch, "" when declared direct
	current           string // the current branch, "" when HEAD is detached
	config            map[string][]string
	// unsure: no push from here gets an allow: the clone doesn't know its
	// default branch, or its settings can send a push elsewhere too.
	unsure bool
	// otherProgram: git's settings name another program than its own for a push
	// to origin.
	otherProgram bool
	// mayMove: another command beside the push may go to another branch first,
	// so nothing is said about `HEAD`.
	mayMove bool

	aliases map[string]string // see leadsTo
	local   map[string]bool   // see leadsTo
	origin  map[string]bool   // see atOrigin
	tags    map[string]bool   // see mayBeTag
}

func (r *pushRepo) load(ctx context.Context) {
	if r.policy == PR {
		def, err := gitx.RemoteHead(ctx, r.dir)
		if err != nil {
			def, r.unsure = gitx.DefaultBranch(ctx, r.dir), true
		}
		r.def = def
		// Git reads more than one name as a branch that is itself called
		// `refs/…`.
		r.unsure = r.unsure || strings.HasPrefix(strings.ToLower(def), "refs/")
	}
	if b, err := gitx.HeadBranch(ctx, r.dir); err == nil {
		r.current = b
	}
	if same, err := gitx.PushesWhereItFetches(ctx, r.dir, originRemote); err != nil || !same {
		r.unsure = true
	}
	r.config = map[string][]string{}
	out, err := gitx.RunRaw(ctx, r.dir, "config", "-z", "--get-regexp", `^(push|remote|branch|submodule)\.`)
	if err != nil {
		r.unsure = true
	}
	for _, entry := range strings.Split(string(out), "\x00") {
		key, value, found := strings.Cut(entry, "\n")
		if !found {
			value = "true" // a key without `=`
		}
		r.config[key] = append(r.config[key], value)
	}
	r.otherProgram = len(r.config["remote.origin.vcs"]) > 0 || len(r.config["remote.origin.receivepack"]) > 0
	// An origin that isn't in the settings comes from a file of older gits,
	// which can hold a push mapping too.
	if len(r.config["remote.origin.url"]) == 0 || len(r.config["remote.origin.push"]) > 0 || r.on("push.followtags") || r.pushesSubmodules() {
		r.unsure = true
	}
}

// get is the last value of a setting, the one git uses.
func (r *pushRepo) get(key string) string {
	if v := r.config[key]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

// on reports whether a setting is on; a value that isn't clearly off counts.
func (r *pushRepo) on(key string) bool {
	return !slices.Contains([]string{"", "false", "no", "off", "0"}, strings.ToLower(r.get(key)))
}

// pushesSubmodules reports whether the settings make a push also push the
// repositories inside this one. Whether there are any isn't checked: git also
// pushes one that no .gitmodules names, and the command itself can add it.
func (r *pushRepo) pushesSubmodules() bool {
	return r.on("submodule.recurse") || !slices.Contains([]string{"", "no", "false", "check"}, r.get("push.recursesubmodules"))
}

// verdict is what one push does.
type verdict struct {
	deny     string   // the reason, when it goes to the default branch
	unsure   bool     // a part of it isn't clear
	branches []string // the other branches it goes to
}

func (v *verdict) refuse(reason string) {
	if v.deny == "" {
		v.deny = reason
	}
}

// pushOptions are the options that don't change where a push goes.
var pushOptions = map[string]bool{
	"--set-upstream": true, "--force-if-includes": true,
	"--no-force-with-lease": true, "--no-force-if-includes": true, "--dry-run": true,
	"--verbose": true, "--quiet": true, "--progress": true, "--no-progress": true, "--porcelain": true,
	"--atomic": true, "--no-atomic": true, "--thin": true, "--no-thin": true, "--verify": true, "--no-verify": true,
	"--no-tags": true, "--no-follow-tags": true, "--no-signed": true, "--ipv4": true, "--ipv6": true,
	"--no-recurse-submodules": true, "--recurse-submodules=no": true, "--recurse-submodules=check": true,
}

// broadOption reports whether w is --all, --branches or --mirror, or one of
// them shortened, as git takes it (`--a` could also be --atomic).
func broadOption(w string) bool {
	for _, o := range []struct {
		name string
		min  int
	}{{"--all", 4}, {"--branches", 3}, {"--mirror", 3}} {
		if len(w) >= o.min && strings.HasPrefix(o.name, w) {
			return true
		}
	}
	return false
}

// judge reads the arguments of one `git push` as git does.
func (r *pushRepo) judge(ctx context.Context, args []string) verdict {
	v := verdict{unsure: r.unsure}
	var words []string
	how := pushKind{}
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case w == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case !strings.HasPrefix(w, "-") || w == "-":
			words = append(words, w)
		case w == "-o" || w == "--push-option":
			i++
			v.unsure = v.unsure || i >= len(args)
		case w == "--repo" || w == "--receive-pack" || w == "--exec":
			i++
			v.unsure = true
		case broadOption(w):
			v.refuse(r.broad("--all/--mirror"))
		case w == "--delete" || shortFlagsRe.MatchString(w) && strings.Contains(w, "d"):
			how.deletes = true
			how.forces = how.forces || strings.Contains(w, "f")
		case w == "--force" || w == "--force-with-lease" || strings.HasPrefix(w, "--force-with-lease=") ||
			shortFlagsRe.MatchString(w) && strings.Contains(w, "f"):
			how.forces = true
		case pushOptions[w] || shortFlagsRe.MatchString(w) || strings.HasPrefix(w, "-o") ||
			strings.HasPrefix(w, "--push-option="):
		default:
			v.unsure = true
		}
	}
	if v.deny != "" {
		return v
	}
	remote := r.pushRemote()
	if len(words) > 0 {
		remote = words[0]
	}
	v.unsure = v.unsure || remote != originRemote
	if len(words) < 2 {
		v.unsure = v.unsure || how.deletes
		r.noTarget(ctx, &v)
		return v
	}
	for _, ref := range words[1:] {
		r.target(ctx, &v, ref, how)
	}
	return v
}

// pushRemote is the remote a push without one goes to.
func (r *pushRepo) pushRemote() string {
	for _, key := range []string{"branch." + r.current + ".pushremote", "remote.pushdefault", "branch." + r.current + ".remote"} {
		if v := r.get(key); v != "" {
			return v
		}
	}
	return originRemote
}

// noTarget reads a push that names no target.
func (r *pushRepo) noTarget(ctx context.Context, v *verdict) {
	mode := r.get("push.default")
	if mode == "matching" || r.on("remote.origin.mirror") {
		v.refuse(r.broad("this repository's push settings"))
		return
	}
	if r.current == "" {
		v.unsure = true
		return
	}
	r.branch(ctx, v, r.current)
	switch mode {
	case "", "simple", "current":
	case "upstream", "tracking":
		v.unsure = v.unsure || len(r.config["branch."+r.current+".merge"]) == 0
	default:
		v.unsure = true
	}
}

// pushKind is what a push does with its targets, which are read the same way.
type pushKind struct{ deletes, forces bool }

// target reads one target (a refspec) of a push.
func (r *pushRepo) target(ctx context.Context, v *verdict, ref string, how pushKind) {
	ref, plus := strings.CutPrefix(ref, "+")
	how.forces = how.forces || plus
	at := strings.LastIndex(ref, ":")
	name := ref[at+1:]
	own := at < 0 && !how.deletes // the name is also what is pushed
	switch {
	case ref == ":":
		v.refuse(r.broad("a target of `:`"))
	case strings.Contains(name, "*"):
		before, after, _ := strings.Cut(name, "*")
		full := gitx.BranchRef(r.def)
		if len(full) >= len(before)+len(after) && strings.HasPrefix(full, before) && strings.HasSuffix(full, after) {
			v.refuse(r.broad("a pattern"))
		}
		v.unsure = true
	case own && (name == headName || name == "@") && r.current != "" && !r.mayMove:
		v.unsure = v.unsure || r.mayBeTag(ctx, name) // a tag named HEAD
		r.name(ctx, v, r.current, true)
	case name == headName || name == "@" || at < 0 && name == "tag":
		v.unsure = true
	default:
		if name == r.def { // as written, whatever it starts with
			r.name(ctx, v, name, false)
			return
		}
		v.unsure = v.unsure || gitx.SameName(name, r.def)
		short, found := strings.CutPrefix(name, gitx.BranchRef(""))
		if !found {
			short = strings.TrimPrefix(name, "heads/")
			// By a short name that isn't known to be a branch at origin, git
			// may delete or move a tag there. A new one becomes what its source
			// is: a branch or a tag.
			v.unsure = v.unsure || !own && (how.deletes || how.forces || at == 0 || !r.pushesBranch(ctx, ref[:at])) && !r.atOrigin(ctx, short)
			v.unsure = v.unsure || at > 0 && r.mayBeTag(ctx, ref[:at])
			for _, other := range []string{"refs/", "tags/", "remotes/"} {
				v.unsure = v.unsure || strings.HasPrefix(short, other)
			}
		}
		if own && !plus { // git doesn't look up the upstream branch of `+x`
			r.branch(ctx, v, short)
		} else {
			r.name(ctx, v, short, own)
		}
	}
}

// branch reads a branch of this clone as the target: git pushes it to its
// upstream branch when push.default says so.
func (r *pushRepo) branch(ctx context.Context, v *verdict, name string) {
	mode := r.get("push.default")
	merges := r.config["branch."+name+".merge"]
	r.name(ctx, v, name, true)
	if mode != "upstream" && mode != "tracking" || len(merges) == 0 {
		return
	}
	v.branches = slices.DeleteFunc(v.branches, func(b string) bool { return b == name })
	for _, merge := range merges {
		up, ok := strings.CutPrefix(merge, gitx.BranchRef(""))
		v.unsure = v.unsure || !ok || len(merges) > 1
		r.name(ctx, v, up, false)
	}
}

// name reads the name of the branch a push goes to. own: it is also the
// branch that is pushed, so an alias leads the push to its own target.
func (r *pushRepo) name(ctx context.Context, v *verdict, name string, own bool) {
	if name == r.def || gitx.BranchRef(name) == r.def {
		v.refuse("area declares PR-only policy for " + session.Neutralise(r.slug) +
			" — direct push to " + session.Neutralise(r.def) + " is blocked; push a session branch and open a PR instead")
		return
	}
	if !branchNameRe.MatchString(name) || strings.Contains(name, "@{") || gitx.SameName(name, r.def) {
		v.unsure = true
		return
	}
	switch to := r.leadsTo(ctx, name); {
	case to == name && (!own || r.local[name]):
		v.branches = append(v.branches, name)
	case own && to == r.def:
		v.refuse("area declares PR-only policy for " + session.Neutralise(r.slug) +
			" — " + session.Neutralise(name) + " is an alias of " + session.Neutralise(r.def) + ", so this is a direct push to it; push a session branch and open a PR instead")
	default:
		v.unsure = true
	}
}

// pushesBranch reports whether the source of a target is the current commit
// or a branch of this clone.
func (r *pushRepo) pushesBranch(ctx context.Context, source string) bool {
	if source == headName || source == "@" {
		return r.current != ""
	}
	name, found := strings.CutPrefix(source, gitx.BranchRef(""))
	if !found {
		name = strings.TrimPrefix(source, "heads/")
	}
	return branchNameRe.MatchString(name) && r.leadsTo(ctx, name) != "" && r.local[name]
}

// mayBeTag reports whether the source of a target may be a tag. To a short
// name git then pushes a tag, unless origin has a branch of that name, and the
// clone's copy of that branch may be out of date.
func (r *pushRepo) mayBeTag(ctx context.Context, source string) bool {
	if source == "@" {
		source = headName
	}
	if source != headName && (strings.ContainsAny(source, "~^") || strings.Contains(source, "@{") || r.pushesBranch(ctx, source)) {
		return false
	}
	if is, ok := r.tags[source]; ok {
		return is
	}
	if strings.HasPrefix(source, "-") || !r.all.more(&r.all.asked.sources) {
		return true
	}
	// The ref that git finds by this name, after any link: "" for a commit.
	full, err := gitx.RunClean(ctx, r.dir, "rev-parse", "--verify", "--quiet", "--symbolic-full-name", source)
	r.tags[source] = err != nil || strings.Contains(full, "refs/tags/") || gitx.RefExists(ctx, r.dir, "refs/tags/"+source)
	return r.tags[source]
}

// atOrigin reports whether this clone has a copy of origin's branch name.
func (r *pushRepo) atOrigin(ctx context.Context, name string) bool {
	has, ok := r.origin[name]
	if !ok && branchNameRe.MatchString(name) && r.all.more(&r.all.asked.atOrigin) {
		has = gitx.RefExists(ctx, r.dir, gitx.OriginRef(name))
		r.origin[name] = has
	}
	return has
}

// leadsTo is the branch that a name in this clone leads to: itself for an
// ordinary branch or a name this clone doesn't know, another one for an
// alias, and "" when git may take the name for a tag, or for a name past
// maxPushNames. It also records in r.local whether the clone has the branch.
func (r *pushRepo) leadsTo(ctx context.Context, name string) string {
	if to, ok := r.aliases[name]; ok {
		return to
	}
	if !r.all.more(&r.all.asked.branches) {
		return ""
	}
	to := ""
	target, err := gitx.RefTarget(ctx, r.dir, gitx.BranchRef(name))
	if b, ok := strings.CutPrefix(target, gitx.BranchRef("")); err == nil && ok {
		to = b
	}
	if to == name && gitx.RefExists(ctx, r.dir, "refs/tags/"+name) {
		to = ""
	}
	r.local[name] = to == name && (name == r.current || gitx.RefExists(ctx, r.dir, gitx.BranchRef(name)))
	r.aliases[name] = to
	return to
}

func (r *pushRepo) broad(what string) string {
	return "area declares PR-only policy for " + session.Neutralise(r.slug) +
		" — broad pushes (" + what + ") would land changes on " + session.Neutralise(r.def) + ", which requires a PR"
}
