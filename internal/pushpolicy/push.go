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
	"github.com/mnemcik/consigliere/internal/shellx"
)

// The rule for `git push`: a repository declared `pr` gets an allow only when
// the whole command can be read (readCommands), everything in it is known
// (planPush), and every target of every push is clearly a branch other than
// the default one (pushRepo.judge). A push to the default branch is denied,
// also when the rest can't be read (loosePush). Anything else gets no answer,
// so the normal permission flow decides.

var (
	// pushRe finds a `git push` anywhere in a command's text, in quotes too.
	pushRe = regexp.MustCompile("(^|[\\s;&|()\"'`{}])git\\s+push([\\s;&|()<>\"'`{}]|$)")
	// folderRe finds the other ways than `cd` to name a folder for git.
	folderRe = regexp.MustCompile(`(^|[^\w./-])(pushd|popd|chdir)([^\w./-]|$)|--git-dir|--work-tree|--chdir|\bGIT_DIR=|\bGIT_WORK_TREE=`)
	// cdWordRe finds a `cd`, and one without a folder.
	cdWordRe = regexp.MustCompile(`(?:^|[^\w./-])cd(?:[^\w./-]|$)`)
	cdHomeRe = regexp.MustCompile(`(?m)(?:^|[^\w./-])cd[ \t]*(?:[;&|)}` + "`" + `]|$)`)
	// folderFlagRe finds a -C, folderToolRe who may take it as a folder, and
	// ownFlagRe the git commands with a -C of their own.
	folderFlagRe = regexp.MustCompile(`\s-[A-Za-z]*C`)
	folderToolRe = regexp.MustCompile(`\b(?:git|env)\b`)
	ownFlagRe    = regexp.MustCompile(`\s(?:am|apply|blame|branch|commit|diff|grep|log|show|switch)\s`)
	// branchNameRe is a plain branch name: nothing git reads as an expression
	// or a pattern.
	branchNameRe = regexp.MustCompile(`^[\pL\pN_][\pL\pN_./#%+=,@-]*$`)
	// newBranchRe finds a command that may lead to another branch, and
	// restoreRe the arguments with which it only restores files.
	newBranchRe  = regexp.MustCompile(`(?m)(?:^|[;&|({])[ \t]*git[ \t]+(?:switch|checkout|symbolic-ref)[ \t]([^;&|\n]*)`)
	restoreRe    = regexp.MustCompile(`(?:^|\s)(?:--|\.)(?:\s|$)`)
	shortFlagsRe = regexp.MustCompile(`^-[ufvqnd46]+$`)
)

// maxPushReadings caps how many pairs of a push and a folder loosePush looks
// at, so the hook stays fast.
const maxPushReadings = 64

// maxPushRepos and maxPushNames cap how many folders and branch names git is
// asked about: each takes a few git processes, and a hook that takes too long
// decides nothing. A name past the cap is still compared with the default
// branch, and in a folder past it that is taken to be main; neither gets an
// allow.
const (
	maxPushRepos = 8
	maxPushNames = 16
)

// pushGate decides the pushes in a command that pushRe matches.
func pushGate(ctx context.Context, areasDir string, in GateInput) (string, bool) {
	repos := &pushRepos{areasDir: areasDir, byDir: map[string]*pushRepo{}}
	dir, pushes, ok := planPush(in)
	if !ok {
		return loosePush(ctx, repos, in)
	}
	if len(pushes) == 0 {
		return "", false // `git commit -m "… git push …"`
	}
	repo := repos.at(ctx, dir)
	switch repo.policy {
	case Direct:
		return allowDirect(repo.slug), true
	case PR:
	default:
		return "", false
	}
	var branches []string
	sure := true
	for _, args := range pushes {
		v := repo.judge(ctx, args)
		if v.deny != "" {
			return permission("deny", v.deny), true
		}
		sure = sure && !v.unsure
		for _, b := range v.branches {
			if !slices.Contains(branches, b) {
				branches = append(branches, b)
			}
		}
	}
	if !sure || len(branches) == 0 {
		return "", false
	}
	return permission("allow", "area declares PR-only policy for "+session.Neutralise(repo.slug)+
		"; pushing feature branch "+session.Neutralise(strings.Join(branches, ", "))+" is allowed (PR enforcement happens at merge time on the host)"), true
}

func allowDirect(slug string) string {
	return permission("allow", "area declares direct-push policy for "+session.Neutralise(slug))
}

// loosePush decides a command planPush can't read. It denies when any
// `git push` in the text goes to the default branch of a PR-only repository.
// It allows only for a repository declared direct, when the command names one
// folder at most.
func loosePush(ctx context.Context, repos *pushRepos, in GateInput) (string, bool) {
	text := shellx.JoinContinuations(in.Command)
	folders := cdFolders(text, hookCwd(in))
	readings := 0
	for _, l := range pushRe.FindAllStringIndex(text, maxPushReadings) {
		end := l[1]
		if text[end-1] != 'h' {
			end-- // the byte that ended `push`
		}
		// Right beside a quote, `git push` alone is more likely a mention.
		quoted := strings.ContainsAny(text[l[0]:l[0]+1]+text[end:l[1]], "\"'`")
		// A folder that isn't there may be one the command makes first, on a
		// branch of its own.
		missing := leadsToMissing(text, folders, l[0])
		moves := missing || movesBranch(text[:l[0]])
		for _, dir := range pushFolders(folders, l[0], hookCwd(in)) {
			readings++
			if readings > maxPushReadings {
				return "", false
			}
			repo := repos.at(ctx, dir)
			if repo.policy != PR {
				continue
			}
			repo.moves = moves
			for _, args := range looseArgs(text[end:]) {
				if v := repo.judge(ctx, args); v.deny != "" && (!v.plain || !quoted && !missing) {
					return permission("deny", v.deny), true
				}
			}
		}
	}
	if !gitPushRe.MatchString(in.Command) || !oneFolder(text, len(folders)) {
		return "", false
	}
	if repo := repos.at(ctx, resolveTargetCwd(in)); repo.policy == Direct {
		return allowDirect(repo.slug), true
	}
	return "", false
}

// oneFolder reports whether text names one folder at most, when cds counts the
// `cd` words in it as written. The text is read without its quotes and
// backslashes, so whatever they hide counts. A `cd` that only shows there, or
// one without a folder (it goes home), counts as another folder.
func oneFolder(text string, cds int) bool {
	plain := quoteChars.Replace(text)
	if words := len(cdWordRe.FindAllStringIndex(plain, 2)); cds > 1 || words > cds ||
		cdHomeRe.MatchString(plain) || folderRe.MatchString(plain) {
		return false
	}
	for _, l := range folderFlagRe.FindAllStringIndex(plain, -1) {
		own := plain[strings.LastIndexAny(plain[:l[0]], ";&|\n")+1 : l[0]+1]
		if tools := folderToolRe.FindAllStringIndex(own, -1); len(tools) > 0 && !ownFlagRe.MatchString(own[tools[len(tools)-1][1]:]) {
			return false
		}
	}
	return true
}

var quoteChars = strings.NewReplacer(`"`, "", `'`, "", `\`, "")

// cdFolder is a `cd` or `pushd` in a command's text: where it stands, and the
// folder it leads to, "" when that can't be read.
type cdFolder struct {
	at, end int // the bytes of the word and the blanks after it
	dir     string
	missing bool // the folder doesn't exist, so the shell stays where it was
}

func cdFolders(text, base string) []cdFolder {
	found := anyCdRe.FindAllStringIndex(text, maxPushReadings)
	out := make([]cdFolder, 0, len(found))
	for _, l := range found {
		dir, ok := cdArgTarget(text[l[1]:], base)
		f := cdFolder{at: l[0], end: l[1], dir: dir}
		if a := parseCd(text[l[1]:]); unknownRoot(shellPath(a.first)) {
			f.dir, ok = "", false
		}
		if ok {
			if isDir(dir) && enters(shellPath(parseCd(text[l[1]:]).first), base) {
				base = dir
			} else {
				f.missing = true
			}
		}
		out = append(out, f)
	}
	return out
}

// leadsToMissing reports whether the last `cd` before position at goes to a
// folder that isn't there, and the push at that position runs only if that
// `cd` worked: only `&&` stands between them.
func leadsToMissing(text string, folders []cdFolder, at int) bool {
	for _, f := range slices.Backward(folders) {
		if f.at < at {
			between := strings.ReplaceAll(text[f.end:max(at, f.end)], "&&", "")
			return f.missing && !strings.ContainsAny(between, ";\n|&(){}`")
		}
	}
	return false
}

// movesBranch reports whether text may lead to another branch.
func movesBranch(text string) bool {
	return slices.ContainsFunc(newBranchRe.FindAllStringSubmatch(text, -1), func(m []string) bool { return !restoreRe.MatchString(m[1]) })
}

// pushFolders returns the folders a push at position at may run in: where
// each `cd` before it leads, else base. The command's first `cd` counts
// wherever it stands.
func pushFolders(folders []cdFolder, at int, base string) []string {
	var dirs []string
	moved := false
	for i, f := range folders {
		before := f.at < at
		moved = moved || before && !f.missing
		if f.dir != "" && !f.missing && (i == 0 || before) && !slices.Contains(dirs, f.dir) {
			dirs = append(dirs, f.dir)
		}
	}
	if !moved && !slices.Contains(dirs, base) {
		dirs = append(dirs, base)
	}
	return dirs
}

// looseArgs returns the readings of a push's arguments when rest is the text
// after `git push` and its quoting can't be told: cut at the first separator,
// or at the first one outside quotes, each with its quotes removed and with
// its quotes and brackets taken as blanks.
func looseArgs(rest string) [][]string {
	var out [][]string
	for _, own := range []string{ownCommand(rest), ownCommandQuoted(rest, true)} {
		for _, reading := range []string{own, looseBlanks.Replace(own)} {
			out = append(out, dropRedirections(shellx.WordsMask(reading)))
		}
	}
	return out
}

var looseBlanks = strings.NewReplacer(`"`, " ", `'`, " ", "`", " ", "(", " ", ")", " ", "{", " ", "}", " ")

// dropRedirections returns words without the redirections their masks (from
// shellx.WordsMask) show.
func dropRedirections(words []string, masks [][]bool) []string {
	var out []string
	for i := 0; i < len(words); i++ {
		w, at := words[i], -1
		for k := range len(w) {
			if (w[k] == '<' || w[k] == '>') && !masks[i][k] {
				at = k
				break
			}
		}
		if at < 0 {
			out = append(out, shellx.TrimRightUnquoted(w, masks[i], ")}`"))
			continue
		}
		if strings.Trim(w[at:], "<>&") == "" {
			i++ // the target is the next word
		}
		if name := strings.TrimRight(w[:at], "&"); strings.Trim(name, "0123456789") != "" {
			out = append(out, name)
		}
	}
	return out
}

// planPush reads the whole command: the folder it runs in and the arguments
// of each `git push`. ok is false when a part of it can't be read, or isn't
// one of the commands that may stand beside a push:
//   - one `cd <folder>` at the start, to a folder that exists
//   - `git add` and `git commit`
//   - `echo` with plain text or `$?`
//   - `| tail`, `| head` or `| cat` with only a line count
func planPush(in GateInput) (dir string, pushes [][]string, ok bool) {
	dir = hookCwd(in)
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
			if i == 0 && len(args) == 1 && !args[0].status && (len(cmds) == 1 || cmds[1].after != "|" && cmds[1].after != "||") {
				dir, known = existingFolder(args[0], dir)
			}
		case name == "echo":
			known = !slices.ContainsFunc(args, func(w shellWord) bool { return w.home })
		case name == "git" && len(args) > 0 && !slices.ContainsFunc(args, shellWord.special):
			switch args[0].text {
			case "add", "commit":
				known = true
			case "push":
				known = true
				pushes = append(pushes, wordTexts(args[1:]))
			}
		}
		if !known {
			return "", nil, false
		}
	}
	return dir, pushes, true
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

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// existingFolder is the folder `cd w` goes to from base, if there is one.
func existingFolder(w shellWord, base string) (string, bool) {
	p := shellPath(w.text)
	if !w.home && !enters(p, base) {
		return "", false
	}
	switch {
	case p == "" || strings.HasPrefix(p, "-") || unknownRoot(p):
		return "", false
	case w.home:
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		p = strings.TrimPrefix(p, "~/")
		if !enters(p, home) {
			return "", false
		}
		p = filepath.Join(home, p)
	case !filepath.IsAbs(p):
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p) // `..` as the shell reads it: by name, not through a link
	return p, isDir(p)
}

// enters reports whether the shell gets past every `..` in p on its way from
// base: it refuses `missing/..`, which cleaning the path would drop.
func enters(p, base string) bool {
	if filepath.IsAbs(p) {
		vol := filepath.VolumeName(p)
		base, p = vol+string(filepath.Separator), p[len(vol):]
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." && !isDir(base) {
			return false
		}
		base = filepath.Join(base, part)
	}
	return true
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

// safeRedirectRe matches the redirections that write no file.
var safeRedirectRe = regexp.MustCompile(`^([12]?>(&[12]|>?[ \t]*/dev/null)|&>>?[ \t]*/dev/null)([\s;&|]|$)`)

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
		r.add(c)
		r.pos++
		r.add('?')
		r.word.status = true
	case c == '~' && !r.inWord && r.next() == '/':
		r.add(c)
		r.word.home = true
	case c == '=' && !r.inWord:
		return false // zsh reads `=name` as a path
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
	starts := "12>&"
	if r.inWord {
		// Right after a word (`feat>/dev/null`), unless it is a number, which
		// belongs to the redirection.
		starts = ">&"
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
	areasDir string
	byDir    map[string]*pushRepo
}

func (rs *pushRepos) at(ctx context.Context, dir string) *pushRepo {
	if r, ok := rs.byDir[dir]; ok {
		return r
	}
	r := &pushRepo{dir: dir, policy: Unknown, aliases: map[string]string{}, local: map[string]bool{}, origin: map[string]bool{}}
	rs.byDir[dir] = r
	remote, err := gitx.RemoteURL(ctx, dir, originRemote)
	if err != nil || remote == "" {
		return r
	}
	r.slug = slugFromRemote(remote)
	r.policy = Lookup(rs.areasDir, r.slug)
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
	dir, slug, policy string
	def               string // the default branch
	current           string // the current branch, "" when HEAD is detached
	config            map[string][]string
	// unsure: no push from here gets an allow: the clone doesn't know its
	// default branch, or its settings can send a push elsewhere too.
	unsure bool
	// moves: the command may go to another branch before the push being read,
	// so `HEAD` isn't known.
	moves   bool
	aliases map[string]string // see leadsTo
	local   map[string]bool   // see leadsTo
	origin  map[string]bool   // see atOrigin
}

func (r *pushRepo) load(ctx context.Context) {
	def, err := gitx.RemoteHead(ctx, r.dir)
	if err != nil {
		def, r.unsure = gitx.DefaultBranch(ctx, r.dir), true
	}
	r.def = def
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
	// An origin that isn't in the settings comes from a file of older gits,
	// which can hold a push mapping too.
	if len(r.config["remote.origin.url"]) == 0 || len(r.config["remote.origin.push"]) > 0 || r.on("push.followtags") || r.pushesSubmodules(ctx) {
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

// pushesSubmodules reports whether a push from here also pushes submodules.
func (r *pushRepo) pushesSubmodules(ctx context.Context) bool {
	mode := r.get("push.recursesubmodules")
	if !r.on("submodule.recurse") && slices.Contains([]string{"", "no", "false", "check"}, mode) {
		return false
	}
	top := gitx.ShowToplevel(ctx, r.dir)
	if top == "" {
		return true
	}
	if _, err := os.Lstat(filepath.Join(top, ".gitmodules")); !os.IsNotExist(err) {
		return true
	}
	// Its file may be gone from the working tree only.
	staged, err := gitx.Run(ctx, top, "ls-files", "--", ".gitmodules")
	if err != nil || staged != "" {
		return true
	}
	// Without fetching what a partial clone lacks: an error means unsure.
	committed, err := gitx.RunEnv(ctx, top, []string{"GIT_NO_LAZY_FETCH=1"}, "ls-tree", "--name-only", headName, "--", ".gitmodules")
	return err != nil || committed != ""
}

// verdict is what one push does.
type verdict struct {
	deny     string   // the reason, when it goes to the default branch
	unsure   bool     // a part of it isn't clear
	plain    bool     // it names no target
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
		v.plain = true
		if len(words) == 1 && remote != originRemote && !strings.ContainsAny(remote, ":/\\") && len(r.config["remote."+remote+".url"]) == 0 {
			v.unsure = true // no remote: a mention in a text, or git refuses it
			return v
		}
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
	case own && (name == headName || name == "@") && r.current != "" && !r.moves:
		r.name(ctx, v, r.current, true)
	case name == headName || name == "@" || at < 0 && name == "tag":
		v.unsure = true
	default:
		short, found := strings.CutPrefix(name, gitx.BranchRef(""))
		if !found {
			short = strings.TrimPrefix(name, "heads/")
			// By a short name that isn't known to be a branch at origin, git
			// may delete or move a tag there. A new one becomes what its source
			// is: a branch or a tag.
			v.unsure = v.unsure || !own && (how.deletes || how.forces || at == 0 || !r.pushesBranch(ctx, ref[:at])) && !r.atOrigin(ctx, short)
			for _, other := range []string{"refs/", "tags/", "remotes/"} {
				v.unsure = v.unsure || strings.HasPrefix(short, other)
			}
		}
		if own {
			r.branch(ctx, v, short)
		} else {
			r.name(ctx, v, short, false)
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
	if name == r.def {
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

// atOrigin reports whether this clone has a copy of origin's branch name.
func (r *pushRepo) atOrigin(ctx context.Context, name string) bool {
	has, ok := r.origin[name]
	if !ok && len(r.origin) < maxPushNames && branchNameRe.MatchString(name) {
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
	if len(r.aliases) >= maxPushNames {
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
