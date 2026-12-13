// Package pushpolicy implements the external-repo push-policy lookup and the
// PreToolUse gate promoted from lookup-push-policy.sh and
// external-repo-push-policy.sh. The lookup reads a repo's declared policy from
// the workspace's area files; the gate parses a `git push` command and emits a
// Claude Code permissionDecision. Splitting the pure lookup from the hook body
// is DEC-002 of the consigliere-cg-subcommands project.
package pushpolicy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/shellx"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// Policy values declared in area "External Repos" tables.
const (
	Direct  = "direct"
	PR      = "pr"
	Unknown = "unknown"
)

// Lookup returns the push policy declared for owner/repo across the area files
// in areasDir: "direct", "pr", or "unknown" (when the repo isn't declared, or
// areas disagree — fail closed). An area file cg refuses to read (a link, or
// another entry that isn't a regular file) may hold the other side of a
// disagreement, so with one present Lookup never returns "direct". Ports
// lookup-push-policy.sh.
func Lookup(areasDir, slug string) string {
	if slug == "" {
		return Unknown
	}
	found := map[string]bool{}
	contents, refused := areaContents(areasDir)
	for _, data := range contents {
		for _, line := range strings.Split(data, "\n") {
			if !strings.Contains(line, slug) {
				continue
			}
			for _, cell := range strings.Split(line, "|") {
				switch strings.TrimSpace(cell) {
				case Direct:
					found[Direct] = true
				case PR:
					found[PR] = true
				}
			}
		}
	}
	if len(found) == 1 {
		if found[Direct] && refused {
			return Unknown // a refused area file may declare it pr
		}
		for k := range found {
			return k
		}
	}
	return Unknown // not declared, or conflicting declarations
}

// landQuoted is one double- or single-quoted string with no command
// separator or line break in it, so a stray quote in an earlier word can't
// carry a match across into a later land. landLooseRe, with any quoted
// string, finds the lands landRe can't place (`--repo "a;b"`).
const landQuoted = `"[^"\n\r;&|]*"|'[^'\n\r;&|]*'`

// landQuotedLoose is one double- or single-quoted string.
const landQuotedLoose = `"[^"]*"|'[^']*'`

// landPattern is landRe's pattern with the flag group for quoted strings q.
// The flag group, before `worktree` and before `land`, is `-x`, `--name`,
// `--name=v`, `--name=` (an empty value, which cobra takes) or `--name v`,
// where v is plain characters and quoted strings in any order, which may
// hold blanks (`--strategy "$(…)"`, `--repo=x' y'`); a value spliced from
// nested quotes is not followed (L6).
func landPattern(q string) string {
	flags := `(\s+--?[A-Za-z][\w-]*(=(` + q + `|[^\s"'])*|\s+(` + q + `|[^\s"'-])(` + q + `|[^\s"'])*)?)*`
	return `(^|[\s;&|()'"/\\` + "`" + `])cg(\.exe)?` + flags + `\s+worktree` + flags + `\s+land(\s|$|[;&|)>'"` + "`" + `])`
}

var (
	gitPushRe = regexp.MustCompile(`(^|[\s;&|()])git\s+push(\s|$)`)
	cdRe      = regexp.MustCompile(`cd\s+([^\s&|;()]+)`)
	segSplit  = regexp.MustCompile(`\s*(\|\||&&|;|\|)\s*`)
	broadRe   = regexp.MustCompile(`(^|\s)(--?all|--?mirror)(\s|=|$)`)
	// landRe matches `cg worktree land`, with flags (`--no-auto-update`,
	// `--strategy x`: cobra passes them on to land) between `cg` and
	// `worktree` or between `worktree` and `land` (L6), also right after a quote
	// (`eval "cg …"`, `bash -c 'cg …'`), a backtick or a path (`./cg`,
	// `/usr/local/bin/cg`, `C:\tools\cg.exe`), and `cg.exe`; `land` may end at a separator, a
	// quote or a backtick (`(cg worktree land)`, `bash -c 'cg worktree land'`).
	landRe      = regexp.MustCompile(landPattern(landQuoted))
	landLooseRe = regexp.MustCompile(landPattern(landQuotedLoose))
	// flags that consume the following token as their value
	valueFlags = map[string]bool{
		"--repo": true, "--receive-pack": true, "--exec": true,
		"--push-option": true, "-o": true, "--signed": true,
		"--force-with-lease": true, "--force-if-includes": true,
	}
)

// GateInput is the PreToolUse hook payload the gate consumes.
type GateInput struct {
	ToolName     string
	Command      string
	ToolInputCWD string // tool_input.cwd
	SessionCWD   string // top-level hook cwd (used as a fallback target dir)
}

// Gate inspects a Bash `git push` command and returns a Claude Code
// permissionDecision JSON when the target repo has a declared policy, or
// emit=false to stay out of the way (non-push commands, undeclared repos).
// areasDir is the workspace's areas directory (where policies live); the push
// target repo is resolved from the command's cwd. Ports
// external-repo-push-policy.sh (the workspace-specific skip
// is dropped — an undeclared repo already returns Unknown → no-op).
func Gate(ctx context.Context, areasDir string, in GateInput) (string, bool) {
	if in.ToolName != "Bash" {
		return "", false
	}
	// A land deny wins over a push decision in the same command: a push
	// allow must not let a direct-to-main land through (L1). The raw text is
	// matched, quotes included (`bash -c '…'` runs what it quotes): a quoted
	// mention can deny, never hide a land.
	joined := shellx.JoinContinuations(in.Command)
	if landRe.MatchString(joined) {
		if d, ok := landGate(ctx, areasDir, in); ok {
			return d, true
		}
	}
	if d, ok := unplacedLandGate(areasDir, joined); ok {
		return d, true
	}
	if !gitPushRe.MatchString(in.Command) {
		return "", false
	}
	targetCwd := resolveTargetCwd(in)
	remote, err := gitx.RemoteURL(ctx, targetCwd, "origin")
	if err != nil || remote == "" {
		return "", false
	}
	slug := slugFromRemote(remote)

	switch Lookup(areasDir, slug) {
	case Direct:
		return permission("allow", "area declares direct-push policy for "+session.Neutralise(slug)), true
	case PR:
		return prGate(ctx, targetCwd, in.Command, slug), true
	default:
		return "", false
	}
}

// landGate decides a `cg worktree land` (L1–L4): a deny when a land's
// effective strategy is direct-to-main and the area files declare its target
// repo PR-only, else no output (L3). Each land is checked against the
// directories landTargets lists for it; `git push` keeps resolveTargetCwd.
func landGate(ctx context.Context, areasDir string, in GateInput) (string, bool) {
	joined := shellx.JoinContinuations(in.Command) // `cd \⏎ ext`
	// Fail closed, as quoting the gate can't follow must never let a
	// direct-to-main land through: direct-to-main anywhere in the command, a
	// --strategy value other than pr or local (`"$S"`), or a land without a
	// flag of its own where the repo's default is direct-to-main, is denied.
	plain := strings.ReplaceAll(joined, `\`, "")
	anyDirect := namesDirect(plain)
	// After the first land every value counts; before it only one the check
	// can't read (`echo --strategy "$S" | xargs cg worktree land`): another
	// command's own (`git rebase --strategy=ort`) is not the land's.
	after := plain
	if loc := landRe.FindStringIndex(plain); loc != nil {
		after = plain[loc[0]:]
	}
	for _, v := range allStrategyValues(after) {
		anyDirect = anyDirect || (v != workspace.StrategyPR && v != workspace.StrategyLocal)
	}
	// Each land's own lead counts: a later one may be fed too
	// (`land …; echo $'…' | xargs cg worktree land …`).
	for _, loc := range landRe.FindAllStringIndex(plain, -1) {
		anyDirect = anyDirect || unreadableStrategy(plain[:loc[0]]) || fedLand(landLead(plain, loc[0]))
	}
	strategies := landStrategies(joined)
	for n, loc := range landRe.FindAllStringIndex(joined, -1) {
		end := loc[0]
		if joined[end] != 'c' {
			end++ // keep the separator landRe consumed (`a && cd x⏎cg …`)
		}
		targets, capped := landTargets(joined[:end], in)
		if capped && (anyDirect || n < len(strategies) && (strategies[n] == workspace.StrategyDirectToMain || strategies[n] == "")) {
			return permission("deny", "this command changes directory in more ways than this check follows before a `cg worktree land` that may be direct-to-main, so it can't tell which repository the land pushes to; "+
				"run the land as a command of its own, from the repository it lands, or with `--strategy pr` or `local`, no other `--strategy` after it, none before it that holds a variable, and nothing in the command naming `direct-to-main`"), true
		}
		for _, target := range targets {
			if d, ok := landDeny(ctx, areasDir, target, anyDirect, n < len(strategies) && strategies[n] == ""); ok {
				return d, true
			}
		}
	}
	return "", false
}

// unplacedLandGate denies a land landLooseRe finds and landRe can't place
// (a quoted flag value holding a separator or line break, `--repo "a;b"`),
// so its target can't be read, when the area files declare any repository
// PR-only, unless the land reads plainly as `--strategy pr` or `local` with
// nothing in the command naming direct-to-main. command has its
// continuations joined.
func unplacedLandGate(areasDir, command string) (string, bool) {
	ends := map[int]bool{}
	for _, loc := range landRe.FindAllStringIndex(command, -1) {
		ends[loc[1]] = true
	}
	for _, loc := range landLooseRe.FindAllStringIndex(command, -1) {
		if ends[loc[1]] {
			continue
		}
		plain := strings.ReplaceAll(command, `\`, "")
		// The land's own command must say pr or local (`land && echo
		// --strategy pr` doesn't), cut with its quoted separators skipped;
		// that cut is a guess, so every --strategy from the land on counts
		// too, as in landGate.
		own := allStrategyValues(strings.ReplaceAll(ownCommandQuoted(command[loc[0]:], true), `\`, ""))
		vals := allStrategyValues(strings.ReplaceAll(command[loc[0]:], `\`, ""))
		explicit := len(own) > 0 && !namesDirect(plain)
		for _, v := range append(own, vals...) {
			explicit = explicit && (v == workspace.StrategyPR || v == workspace.StrategyLocal)
		}
		// Before the land only a value the check can't read counts, as in
		// landGate (`echo --strategy "$S" | xargs cg worktree land`).
		explicit = explicit && !unreadableStrategy(strings.ReplaceAll(command[:loc[0]], `\`, "")) &&
			!fedLand(strings.ReplaceAll(landLead(command, loc[0]), `\`, ""))
		if explicit || !anyPRDeclared(areasDir) {
			continue
		}
		return permission("deny", "this command runs `cg worktree land` with a quoted flag value holding ;, &, | or a line break, which this check can't follow, so it can't tell which repository the land pushes to; "+
			"run the land with plain flag values, or with `--strategy pr` or `local` and nothing in the command naming `direct-to-main`"), true
	}
	return "", false
}

// namesDirect reports whether command names direct-to-main, as written or
// once its words are dequoted (`di"rect-to-main"|xargs …`, a value split
// across quotes or with punctuation attached).
func namesDirect(command string) bool {
	return strings.Contains(command, workspace.StrategyDirectToMain) ||
		strings.Contains(strings.Join(shellx.Words(command), " "), workspace.StrategyDirectToMain)
}

// anyPRDeclared reports whether any area file in areasDir declares a
// repository's policy `pr`. An area file cg refuses to read, or a refused
// areas folder, may declare one, so it counts as a declaration (fail
// closed).
func anyPRDeclared(areasDir string) bool {
	contents, refused := areaContents(areasDir)
	if refused {
		return true
	}
	for _, data := range contents {
		for _, line := range strings.Split(data, "\n") {
			for _, cell := range strings.Split(line, "|") {
				if strings.TrimSpace(cell) == PR {
					return true
				}
			}
		}
	}
	return false
}

// areaContents returns the text of each *.md file in areasDir, in name
// order, as areas/*.md would list them, but only in an areas folder that is
// a real directory, never a link (nofollow.IsDir), and only from regular
// files opened without following a link or blocking on a FIFO
// (nofollow.OpenUnder). refused reports that something present was not
// read: the areas folder (a link or another non-directory, or a folder that
// can't be listed) or a *.md entry (a link, a FIFO, a directory, or a file
// that can't be read). A missing areas folder, an entry gone by the time it
// is read, or an editor's lock link (editorLock) is not refused. Any other
// link, dot-named or not, is refused, even one whose target exists, since
// what it points at may declare a repository pr. The callers fail closed on refused, since what
// wasn't read may declare a policy.
func areaContents(areasDir string) (contents []string, refused bool) {
	if !nofollow.IsDir(areasDir) {
		_, err := os.Lstat(areasDir)
		return nil, !errors.Is(err, fs.ErrNotExist)
	}
	entries, err := os.ReadDir(areasDir)
	if err != nil {
		return nil, true
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".md" {
			continue
		}
		data, err := readArea(areasDir, e.Name())
		switch {
		case err == nil:
			contents = append(contents, data)
		case errors.Is(err, fs.ErrNotExist):
		case errors.Is(err, nofollow.ErrNotRegular) && editorLock(areasDir, e.Name()):
		default:
			refused = true
		}
	}
	return contents, refused
}

// editorLock reports whether the entry name in areasDir is an editor's lock
// link, such as the `.#x.md` link Emacs keeps beside a file it is editing: a
// link named `.#…` whose target is a bare name (Emacs writes
// `user@host.pid:time`), with no path separator of this platform and no
// volume, that doesn't exist in areasDir. It is consulted only for an entry
// the open refused as not a regular file. It holds no area text, so it doesn't make the callers fail
// closed. The link is never followed: its target is read with Readlink and
// looked up only inside areasDir, so a target elsewhere (another folder, a
// network share or a mount) is never reached and makes it no lock.
func editorLock(areasDir, name string) bool {
	if !strings.HasPrefix(name, ".#") {
		return false
	}
	path := filepath.Join(areasDir, name)
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	target, err := os.Readlink(path)
	if err != nil || target == "" || target == "." || target == ".." ||
		strings.ContainsRune(target, '/') || strings.ContainsRune(target, filepath.Separator) ||
		filepath.VolumeName(target) != "" {
		return false
	}
	_, err = os.Lstat(filepath.Join(areasDir, target))
	return errors.Is(err, fs.ErrNotExist)
}

// readArea reads the area file name in areasDir through nofollow.OpenUnder.
func readArea(areasDir, name string) (string, error) {
	f, err := nofollow.OpenUnder(areasDir, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(f)
	return string(data), err
}

// createdWorktreeRepos maps a target inside a `<repo>--<slug>` worktree that
// doesn't exist yet (one the same command may create first, with cg or git)
// to the existing directories that may be `<repo>`: at the first missing
// directory on its path whose name holds `--`, each prefix before a `--`
// that exists (a slug may hold `--` itself: `app--api--docs` is checked as
// `app` and `app--api`). An existing target, or one with no such
// directory, is returned as is. It only adds denies: an unrelated `foo--old`
// is checked as `foo`.
func createdWorktreeRepos(target string) []string {
	for d := target; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil {
			return []string{target}
		}
		parent, base := filepath.Dir(d), filepath.Base(d)
		if _, err := os.Stat(parent); err == nil && strings.Contains(base, "--") {
			var repos []string
			for i := strings.Index(base, "--"); i >= 0; {
				if i > 0 {
					if fi, err := os.Stat(filepath.Join(parent, base[:i])); err == nil && fi.IsDir() {
						repos = append(repos, filepath.Join(parent, base[:i]))
					}
				}
				j := strings.Index(base[i+1:], "--") // overlapping ones too (`a---b`)
				if j < 0 {
					break
				}
				i += 1 + j
			}
			if len(repos) > 0 {
				return repos
			}
			return []string{target}
		}
		if parent == d {
			return []string{target}
		}
	}
}

// landDeny decides one land against one target directory: a deny when the
// area files declare its repo PR-only and the land is direct-to-main
// (direct), or has no --strategy of its own (noFlag) where the repo's
// default is direct-to-main. A target inside a `<repo>--<slug>` worktree that
// doesn't exist yet is checked as each `<repo>` it may belong to (see
// createdWorktreeRepos).
func landDeny(ctx context.Context, areasDir, target string, direct, noFlag bool) (string, bool) {
	for _, repo := range createdWorktreeRepos(target) {
		if d, ok := landDenyRepo(ctx, areasDir, repo, direct, noFlag); ok {
			return d, true
		}
	}
	return "", false
}

// landDenyRepo is landDeny for one existing directory.
func landDenyRepo(ctx context.Context, areasDir, target string, direct, noFlag bool) (string, bool) {
	remote, err := gitx.RemoteURL(ctx, target, "origin")
	if err != nil || remote == "" {
		return "", false
	}
	slug := slugFromRemote(remote)
	if Lookup(areasDir, slug) != PR {
		return "", false
	}
	deny := direct
	if !deny && noFlag {
		if r, err := worktree.ResolveRepo(ctx, target); err == nil {
			deny = r.Strategy == workspace.StrategyDirectToMain
		} // else cg can't read the repo either: that land fails
	}
	if !deny {
		return "", false
	}
	return permission("deny", "area declares PR-only policy for "+session.Neutralise(slug)+
		" — this command runs `cg worktree land` with direct-to-main, or names direct-to-main or a --strategy value this check can't read, and a direct-to-main land pushes straight to the default branch; "+
		"run `cg worktree land --strategy pr` (or without --strategy where pr is the default) to open a pull request instead, with no other mention of direct-to-main in the same command"), true
}

// landCdRe matches a `cd <dir>` (or `pushd <dir>`) that is a command of its
// own: at the start of the command or after ;, &&, ||, | or ( (L4, for
// `cg worktree land`), after &, a line break, which ends a command as ; does,
// or after `{`.
var landCdRe = regexp.MustCompile(`(?m)(^|[;&|(\n\r{])\s*(cd|pushd)([ \t]+|\r?$)`)

// anyCdRe matches every `cd` or `pushd` word, wherever it stands (`if cd x`,
// `echo do cd x`, `bash -c 'cd x'`).
var anyCdRe = regexp.MustCompile(`(?m)(^|[^\w./-])(cd|pushd)([ \t]+|\r?$)`)

// bareCdRe matches a `cd` or `pushd` with no argument right before a
// separator (`cd;`, `cd&&`), which landCdRe would otherwise not see.
var bareCdRe = regexp.MustCompile(`(^|[^\w./-])(cd|pushd)([;&|)}<>])`)

// landTargets lists the directories a land is checked against when before is
// the command text ahead of it; the land is denied if any of them is. The
// first is its target (L4): where the landCdRe `cd`s there lead, in order,
// each relative one against the directory the one before reached, else the
// hook's cwd; the last `cd` read against the hook's cwd, as the spec words
// it, is checked too. That walk is trusted only for a plain list (commands
// joined by &&, ; or line breaks, see looseLandText) whose every `cd` word is
// a landCdRe one, can be read, goes to a directory that exists, and runs for
// sure (not `a && cd x; land`). Otherwise it fails closed and checks every
// reading: the hook's cwd, every directory on the way, and every `cd` or
// `pushd` word's target, in text order, read against each directory found so
// far.
func landTargets(before string, in GateInput) (out []string, capped bool) {
	base := in.ToolInputCWD
	if base == "" {
		base = in.SessionCWD
	}
	if base == "" {
		base = "."
	}
	add := func(d string) {
		if d != "" && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	// A bare cd right before a separator (`cd;cd x`) goes home too.
	before = bareCdRe.ReplaceAllString(bareCdRe.ReplaceAllString(before, "$1$2 $3"), "$1$2 $3")
	own := landCdRe.FindAllStringIndex(before, -1)
	all := anyCdRe.FindAllStringIndex(before, -1)
	cur, seen := base, []string{base}
	unsure := looseLandText(before) || len(all) != len(own)
	lastSep := strings.LastIndexAny(before, ";\n\r") // found once: a long chain stays linear
	for _, l := range own {
		rest := before[l[1]:]
		if strings.HasSuffix(before[:l[0]+1], "&&") && lastSep >= l[1] {
			unsure = true // `a && cd x; land`: the cd may not run
			continue
		}
		t, ok := cdArgTarget(rest, cur)
		if !ok || pushdRotates(before[l[0]:l[1]], rest) {
			unsure = true
			continue
		}
		if fi, err := os.Stat(t); err != nil || !fi.IsDir() {
			unsure = true // the cd fails: the land runs where the shell was
			continue
		}
		cur = t
		seen = append(seen, t)
	}
	add(cur)
	if len(own) > 0 {
		t, _ := cdArgTarget(before[own[len(own)-1][1]:], base)
		add(t)
	}
	if unsure {
		// Every cd word, in text order, read against every directory found
		// so far, which then grows by its targets (`bash -c 'cd a && cd b'`).
		for _, d := range seen {
			add(d)
			if len(out) > maxLandReadings {
				return out[:maxLandReadings], true
			}
		}
		// Each cd word's arguments are parsed once; past maxLandReadings
		// the check stops, and the caller denies a direct-to-main land.
		known := map[string]bool{}
		for _, d := range out {
			known[d] = true
		}
		dirs := slices.Clone(out)
		if len(all) > maxLandReadings {
			return out, true
		}
		for _, l := range all {
			// Also read with quoted and escaped separators skipped (`cd
			// 2>"&" dir`, `cd R\&D`), with one level of quoting undone, as
			// inside `bash -c "cd \"dir\" && …"` or `bash -c 'cd "it'\''s"'`,
			// and with every backslash escaping the next character, as POSIX
			// shells read it (`cd x\}`; Words keeps a Windows path's), also
			// after undoing the quoting (`bash -c "cd a\\[1\\] && …"`).
			rest := before[l[1]:]
			var rs []cdArgs
			dq, sq := unescapeQuotes.Replace(rest), strings.ReplaceAll(rest, `'\''`, `'`)
			variants := []string{rest, dq, sq, posixEscapes(rest), posixEscapes(dq), posixEscapes(sq)}
			for k, v := range variants {
				if slices.Contains(variants[:k], v) {
					continue
				}
				rs = append(rs, parseCd(v), parseCdIn(ownCommandQuoted(v, true)))
			}
			var ts []string
			for _, d := range slices.Clone(dirs) {
				ts = ts[:0]
				for _, r := range rs {
					ts = append(ts, r.target(d))
				}
				for _, t := range ts {
					if t == "" || known[t] {
						continue
					}
					if len(dirs) >= maxLandReadings {
						return out, true
					}
					known[t] = true
					dirs = append(dirs, t)
					add(t)
				}
			}
		}
	}
	return out, false
}

// unescapeQuotes undoes one level of double quoting, for a cd inside a
// double-quoted `bash -c` or `eval` string: `\"`, `\'`, `\\`, `\$` and "\`".
var unescapeQuotes = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\'`, `'`, `\$`, `$`, "\\`", "`")

// posixEscapes rewrites each backslash-escaped character outside quotes as
// that character in single quotes (`x\}` as `x'}'`), so Words reads it as quoted
// whatever it is.
func posixEscapes(s string) string {
	var b strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			}
		case c == '\\' && i+1 < len(s) && quote == 0:
			_, n := utf8.DecodeRuneInString(s[i+1:]) // a whole character (`caf\é`)
			if s[i+1] == '\'' {
				b.WriteString(`"'"`)
			} else {
				b.WriteString("'" + s[i+1:i+1+n] + "'")
			}
			i += n
			continue
		case c == '\\' && i+1 < len(s): // inside double quotes: kept as it is
			b.WriteByte(c)
			i++
			c = s[i]
		case c == '"':
			quote ^= '"'
		case c == '\'' && quote == 0:
			quote = '\''
		}
		b.WriteByte(c)
	}
	return b.String()
}

// maxLandReadings caps the readings of a land's fail-closed check, so the
// hook stays fast; a land that reaches it is denied unless it says
// --strategy pr or local.
const maxLandReadings = 256

// pushdRotates reports whether the pushd whose matched text is match and
// whose text after it is rest doesn't simply go to a directory: a bare
// `pushd` or one with a flag or a stack index (`-n`, `-N`, `+N`).
func pushdRotates(match, rest string) bool {
	if !strings.Contains(match, "pushd") {
		return false
	}
	words := shellx.Words(ownCommand(rest))
	for _, w := range words {
		if strings.HasPrefix(w, "-") || strings.HasPrefix(w, "+") {
			return true // `pushd -n dir` stays, `pushd -N`/`+N` rotates
		}
	}
	return len(words) == 0
}

// looseLandText reports whether the text before a land is more than a plain
// list the cd walk can follow: it holds a quote, a backtick, a # comment, a
// pipe, a brace, a parenthesis (subshells, substitutions, functions), a
// redirection or a heredoc, a glob character, a popd, an & that ends a command, an escaped &
// or ; (`cd R\&D`, which ownCommand cuts), or a compound command's keyword.
func looseLandText(s string) bool {
	return strings.ContainsAny(s, "'\"`#|{}()<>*?[") || strings.Contains(s, "popd") ||
		strings.Contains(s, `\&`) || strings.Contains(s, `\;`) ||
		singleAmpRe.MatchString(s) || compoundRe.MatchString(s)
}

// compoundRe matches a shell keyword that opens or continues a compound
// command (`if …; then⏎cd x⏎fi`), in which a cd may not run.
var compoundRe = regexp.MustCompile(`(?m)(^|[\s;&|])(if|then|else|elif|fi|do|done|while|until|for|case|esac|select|function)(\s|;|$)`)

// singleAmpRe matches an & that ends a command (`cd x & …`, `a && b & …`),
// not one of && or a redirection (>&, &>).
var singleAmpRe = regexp.MustCompile(`(^|[^&>])&([^&>]|$)`)

// cdArgs is a cd's arguments, parsed once: its first argument that is not a
// flag or a redirection (a word with a `<` or `>` outside quotes is cut there,
// and skipped when only an fd number or `&` comes before it; dequoted, an
// unquoted trailing `)}'"` or backtick trimmed; a word of only unquoted `)`
// or `}` or backticks ends them, see parseCdIn), all its arguments, and
// whether more than one follows (bash refuses `cd x y`, zsh substitutes, bash
// 3.2 goes to x: such a cd is not read).
type cdArgs struct {
	first string
	args  []string
	extra bool
	// glob: an argument holds an unquoted glob or brace pattern character
	// (`*?[{(`), which makes it no plain literal path.
	glob bool
	// subst: a lone backtick before any argument opens a substitution
	// (`` cd ` pwd ` ``), which is no plain literal path.
	subst bool
}

// parseCd parses the text after `cd ` up to the end of its own command.
func parseCd(rest string) cdArgs {
	return parseCdIn(ownCommand(rest))
}

// parseCdIn parses a cd's own command text (the text after `cd `, already
// cut at its end).
func parseCdIn(cmd string) cdArgs {
	var a cdArgs
	// Only unquoted text counts as shell syntax: a quoted `<` or `>` is part
	// of the name (`cd "web>v2"`, even one the command creates first), a
	// quoted number is an argument (`cd "2">x`), and a quoted operator is a
	// redirection's target (`cd >">" dir`).
	words, masks := shellx.WordsMask(cmd)
	dashes := false
scan:
	for i := 0; i < len(words); i++ {
		w, q := words[i], masks[i]
		unquoted := func(from, to int, set string) bool { // w[from:to] all unquoted and in set
			for k := from; k < to; k++ {
				if q[k] || !strings.ContainsRune(set, rune(w[k])) {
					return false
				}
			}
			return true
		}
		j := -1
		for k := range len(w) {
			if (w[k] == '<' || w[k] == '>') && !q[k] {
				j = k
				break
			}
		}
		switch {
		case j < 0:
		case unquoted(0, j, "0123456789&"):
			// A redirection, whether or not `--` came first; a lone
			// operator's target is the next word (`> /dev/null`).
			if unquoted(j, len(w), "<>&") {
				i++
			}
			continue
		default:
			// `cd ext>/dev/null`, `cd ext&>x`; digits glued to a name are
			// the name's (`cd app2>x` goes to app2).
			if unquoted(j, len(w), "<>&") {
				i++ // `cd ext> /dev/null`
			}
			if w[j-1] == '&' && !q[j-1] {
				j--
			}
			w = w[:j]
		}
		switch {
		case w == "--" && !dashes:
			dashes = true // every word after it is an argument
		case dashes || w == "" || w == "-" || !strings.HasPrefix(w, "-"): // `cd -` isn't a bare cd
			// A word of only unquoted `)`, `}` and backticks ends the
			// enclosing command or substitution (`{ cd ../x }`, zsh's
			// `{ cd ../x } always { … }`, `` eval `echo cd ../x ` ``): it
			// and what follows are no arguments of the cd. Only a lone
			// backtick before any argument opens a substitution instead
			// (`` cd ` pwd ` ``): the cd is then not read.
			if w != "" && unquoted(0, len(w), ")}`") {
				a.subst = w == "`" && len(a.args) == 0
				break scan
			}
			// A closing `)`, `}` or backtick of the enclosing command, not
			// a quoted or escaped one of the name (`cd "../r (f)"`).
			w = shellx.TrimRightUnquoted(w, q, ")}'\"`")
			if !strings.ContainsAny(w, "$`") {
				for k := range len(w) {
					if !q[k] && strings.IndexByte("*?[{(", w[k]) >= 0 {
						a.glob = true
					}
				}
			}
			if len(a.args) == 0 {
				a.first = w
			}
			a.args = append(a.args, w) // a quoted empty one too: `cd x ""`
		}
	}
	a.extra = len(a.args) > 1
	return a
}

// target is the directory the cd goes to from base: its one argument, ~
// expanded, a relative one against base; a bare cd goes home. It is "" unless
// that argument is one plain literal path (L4, as the owner amended it): more
// than one argument, a variable, a substitution, or an unquoted glob or brace
// pattern (`cd ../ex*`, `cd "$(…)"`) is not read, and the land is then checked
// against the hook's cwd, as with no cd (`cd -` and `~user` read as
// directories that don't exist, see landTargets).
func (a cdArgs) target(base string) string {
	p := a.first
	if a.extra || a.glob || a.subst || strings.ContainsAny(p, "$`") {
		return ""
	}
	if p == "" || p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		p = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return p
}

// cdArgTarget is the directory `cd` goes to from base when rest is the text
// after `cd ` (cdArgs.target); ok is false when it can't be read.
func cdArgTarget(rest, base string) (string, bool) {
	t := parseCd(rest).target(base)
	return t, t != ""
}

// allStrategyValues returns every --strategy value in command, whichever
// command it belongs to, with the punctuation a subshell, a substitution or a
// redirection can leave on it trimmed.
func allStrategyValues(command string) []string {
	out := rawStrategyValues(command)
	for i, v := range out {
		if k := strings.IndexAny(v, ")}`<>|;&"); k >= 0 {
			out[i] = v[:k]
		}
	}
	return out
}

// unreadableStrategy reports whether a --strategy value in command holds
// what the shell expands (a `$`, a backtick, a brace or glob pattern), read
// before any trimming (a backtick substitution trims to nothing), or is
// direct-to-main once dequoted (`di"rect-to-main"`). Where command holds an
// expansion, every --strategy in it must also read plainly, as
// `--strategy=<word>` or `--strategy <word>` in the text as written, with as
// many in the text as in its dequoted words: otherwise one may take its value
// from elsewhere (`echo "--strategy"; echo $'…'`), so it is unreadable, as
// is any flag the shell builds by expansion, and any text that xargs or
// parallel may turn into the land's flags.
func unreadableStrategy(command string) bool {
	for _, v := range rawStrategyValues(command) {
		if strings.ContainsAny(v, "$`{}*?[") || v == workspace.StrategyDirectToMain {
			return true
		}
	}
	if !strings.ContainsAny(command, "$`{}*?[") {
		return false
	}
	inText := strings.Count(command, strategyFlag)
	inWords := 0
	for _, w := range shellx.Words(command) {
		inWords += strings.Count(w, strategyFlag)
		if strings.HasPrefix(w, "-") && strings.ContainsAny(w, "$`{") {
			return true // a flag the shell builds by expansion
		}
		for _, piece := range strings.FieldsFunc(w, func(r rune) bool { return strings.ContainsRune(";&|(){}<>", r) }) {
			if b := filepath.Base(piece); b == "xargs" || b == "parallel" {
				return true // the land's flags may come from the expanded text
			}
		}
	}
	return len(plainStrategyRe.FindAllStringIndex(command, -1)) != inText || inWords > inText
}

// landLead is the text of s before the land match starting at start, with
// the match's leading boundary byte (a separator, a blank, a quote or a path
// separator) kept, unless the match starts at `cg` itself.
func landLead(s string, start int) string {
	if start < len(s) && s[start] != 'c' {
		return s[:start+1]
	}
	return s[:start]
}

// fedLand reports whether the land that lead (landLead) comes before may get
// flags from the text before it, when that text holds an expansion: the land
// reads a pipe (`… | cg worktree land`), or another word runs it in its own
// command (`… | xargs cg worktree land`, however that word is spelled, `env
// cg …`, `bash -c 'cg …'`). A path glued to `cg` (`/usr/bin/cg`) is cg's.
func fedLand(lead string) bool {
	if !strings.ContainsAny(lead, "$`{}*?[") {
		return false
	}
	// Not braces (`${u:-xargs} cg`), not a `)` and not the `(` of `$(`, `<(`
	// or `>(`: a substitution between a runner and cg (`xargs $() cg`) is
	// part of the runner's command.
	masked := strings.NewReplacer("$(", "$_", "<(", "<_", ">(", ">_").Replace(lead)
	i := strings.LastIndexAny(masked, ";&|\n(")
	if i >= 0 && (lead[i] == '|' && (i == 0 || lead[i-1] != '|') || lead[i] == '&' && i > 0 && lead[i-1] == '|') {
		return true // `| cg`, `|& cg`, not `|| cg`
	}
	tail := lead[i+1:]
	if k := strings.LastIndexAny(tail, " \t"); k < len(tail)-1 {
		tail = tail[:k+1] // drop the word glued to cg: its path or a quote
	}
	return strings.TrimLeft(tail, "{ \t") != "" // a group's `{` runs nothing
}

// strategyFlag is land's --strategy flag.
const strategyFlag = "--strategy"

// plainStrategyRe matches a --strategy with a plain value of its own:
// `--strategy=<word>` or `--strategy <word>` (blanks only, no line break),
// the word ending at a blank, a separator, a closing bracket or the end.
var plainStrategyRe = regexp.MustCompile(`--strategy(=|[ \t]+)[a-z][a-z-]*([\s;&|)}]|$)`)

// rawStrategyValues returns every --strategy value in command as the words
// give it, untrimmed.
func rawStrategyValues(command string) []string {
	var out []string
	words := shellx.Words(command)
	for i, w := range words {
		v, ok := "", false
		switch {
		case w == strategyFlag:
			if i+1 < len(words) {
				v, ok = words[i+1], true
			} else {
				v, ok = "", true
			}
		case strings.HasPrefix(w, "--strategy="):
			v, ok = strings.TrimPrefix(w, "--strategy="), true
		}
		if ok {
			out = append(out, v)
		}
	}
	return out
}

// landStrategies returns, for each `cg worktree land` in command, its
// --strategy value (`--strategy x` or `--strategy=x`, dequoted as the shell
// passes them; the last one when repeated, as cobra reads it), or "" for a
// land without one. A land's words end at the next separator (ownCommand).
// command has its continuations joined.
func landStrategies(command string) []string {
	locs := landRe.FindAllStringIndex(command, -1)
	out := make([]string, 0, len(locs))
	for n, loc := range locs {
		end := len(command)
		if n+1 < len(locs) {
			end = locs[n+1][0]
		}
		// The land's words start at the character that ended `land` (a ;,
		// a newline, the > of a redirection), which landRe consumed.
		start := loc[1]
		if command[start-1] != 'd' {
			start--
		}
		// A root flag before `worktree` (`cg --strategy pr worktree land`)
		// reaches land too; the last one wins, as cobra reads them.
		strategy := ""
		prefix := command[loc[0]:start]
		if prefix[0] != 'c' { // the separator landRe consumed (`'`, `;`, `/`)
			prefix = prefix[1:]
		}
		words := shellx.Words(strings.ReplaceAll(prefix+" "+ownCommand(command[start:end]), `\`, ""))
		for i, w := range words {
			switch {
			case w == strategyFlag && i+1 < len(words):
				strategy = words[i+1]
			case strings.HasPrefix(w, "--strategy="):
				strategy = strings.TrimPrefix(w, "--strategy=")
			}
		}
		out = append(out, strategy)
	}
	return out
}

// ownCommand returns s up to the first command separator: ;, |, ||, &&, a
// newline, or an & that ends a command (not one in a redirection: >&, <&,
// &>), or up to a # comment, with the blanks before it dropped (`eval "cd x"
// && …` reads x). It ignores quotes: s may start inside one (after `bash -c
// 'cg worktree land`, or `eval 'cd x`), whose state the text can't tell, and
// a cut too early only drops words, which the callers read as failing
// closed. landTargets also reads a cd through ownCommandQuoted.
func ownCommand(s string) string {
	return strings.TrimRight(ownCommandQuoted(s, false), " \t")
}

// ownCommandQuoted is ownCommand that, when quotes is set, skips separators
// inside quotes (`cd 2>"&" dir`) or after a backslash outside single quotes
// (`cd R\&D`, `cd a\;b`), and, if a quote is still open at the end, cuts
// where it opened (`eval 'cd "a;b"' && …` reads `"a;b"`). It guesses the
// quote state at s's start, so its result may only add readings, never
// decide one.
func ownCommandQuoted(s string, quotes bool) string {
	var quote byte
	open := 0
	escaped := false // the byte before i was escaped
	for i := 0; i < len(s); i++ {
		prevEscaped := escaped
		escaped = false
		switch {
		case !quotes:
		case quote != 0:
			switch {
			case quote == '"' && s[i] == '\\' && i+1 < len(s):
				i++
			case s[i] == quote:
				quote = 0
			}
			continue
		case s[i] == '\\' && i+1 < len(s):
			i++
			escaped = true
			continue
		case s[i] == '"' || s[i] == '\'':
			quote, open = s[i], i
			continue
		}
		switch s[i] {
		case ';', '|', '\n', '\r':
			return s[:i]
		case '#':
			if i == 0 || (s[i-1] == ' ' || s[i-1] == '\t') && !prevEscaped {
				return s[:i]
			}
		case '&':
			// Not after an escaped `>` (`cd x\>&&…`).
			redirect := (i > 0 && (s[i-1] == '>' || s[i-1] == '<') && !prevEscaped) || (i+1 < len(s) && s[i+1] == '>')
			if !redirect {
				return s[:i]
			}
		}
	}
	if quote != 0 {
		return s[:open]
	}
	return s
}

func resolveTargetCwd(in GateInput) string {
	if m := cdRe.FindStringSubmatch(in.Command); m != nil {
		p := m[1]
		if strings.HasPrefix(p, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, p[2:])
			}
		}
		return p
	}
	if in.ToolInputCWD != "" {
		return in.ToolInputCWD
	}
	if in.SessionCWD != "" {
		return in.SessionCWD
	}
	return "."
}

// slugFromRemote reduces an origin URL to "owner/repo" (sans ".git").
func slugFromRemote(remote string) string {
	s := strings.TrimSuffix(strings.TrimSpace(remote), ".git")
	// Take the last two path/colon-separated components.
	s = strings.TrimRight(s, "/")
	sepIdx := strings.LastIndexAny(s, ":/")
	if sepIdx < 0 {
		return s
	}
	repo := s[sepIdx+1:]
	rest := s[:sepIdx]
	ownerIdx := strings.LastIndexAny(rest, ":/")
	owner := rest
	if ownerIdx >= 0 {
		owner = rest[ownerIdx+1:]
	}
	return owner + "/" + repo
}

// prGate builds the decision for a PR-only repo: deny broad pushes and direct
// pushes to the default branch; allow feature-branch pushes.
func prGate(ctx context.Context, targetCwd, command, slug string) string {
	defaultBranch := gitx.DefaultBranch(ctx, targetCwd)
	args := pushArgs(command)

	if broadRe.MatchString(" " + args + " ") {
		return permission("deny", "area declares PR-only policy for "+session.Neutralise(slug)+
			" — broad pushes (--all/--mirror) would land changes on "+session.Neutralise(defaultBranch)+", which requires a PR")
	}

	target := destRef(args)
	if target == "" {
		// No explicit refspec → push uses current HEAD.
		if b, err := gitx.SymbolicRefShort(ctx, targetCwd); err == nil {
			target = b
		}
	}
	target = strings.TrimPrefix(target, "refs/heads/")

	if target == defaultBranch {
		return permission("deny", "area declares PR-only policy for "+session.Neutralise(slug)+
			" — direct push to "+session.Neutralise(defaultBranch)+" is blocked; push a session branch and open a PR instead")
	}
	return permission("allow", "area declares PR-only policy for "+session.Neutralise(slug)+
		"; pushing feature branch "+session.Neutralise(target)+" is allowed (PR enforcement happens at merge time on the host)")
}

// pushArgs returns the arguments following "git push" in the command segment
// that contains it (tolerating leading `cd ... &&` and trailing chained cmds).
func pushArgs(command string) string {
	for _, seg := range segSplit.Split(command, -1) {
		loc := gitPushRe.FindStringIndex(seg)
		if loc == nil {
			continue
		}
		rest := seg[loc[1]:]
		return strings.TrimSpace(rest)
	}
	return ""
}

// destRef walks the push arguments and returns the destination ref of the first
// refspec (the part after ":" if present), skipping flags and the remote name.
func destRef(args string) string {
	var target string
	skipNext := false
	remoteSeen := false
	for _, tok := range strings.Fields(args) {
		if skipNext {
			skipNext = false
			continue
		}
		switch {
		case tok == "--":
			continue
		case valueFlags[tok]:
			skipNext = true
			continue
		case strings.HasPrefix(tok, "-"):
			continue
		}
		if !remoteSeen {
			remoteSeen = true // first non-flag token is the remote name
			continue
		}
		if i := strings.LastIndex(tok, ":"); i >= 0 {
			target = tok[i+1:]
		} else {
			target = tok
		}
	}
	return target
}

func permission(decision, reason string) string {
	b, _ := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       decision,
			"permissionDecisionReason": reason,
		},
	})
	return string(b)
}
