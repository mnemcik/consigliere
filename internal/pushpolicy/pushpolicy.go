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
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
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
// areas disagree — fail closed). Ports lookup-push-policy.sh.
func Lookup(areasDir, slug string) string {
	if slug == "" {
		return Unknown
	}
	files, err := filepath.Glob(filepath.Join(areasDir, "*.md"))
	if err != nil {
		return Unknown
	}
	found := map[string]bool{}
	for _, f := range files {
		data, rerr := os.ReadFile(f) //nolint:gosec // area files under the workspace
		if rerr != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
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
		for k := range found {
			return k
		}
	}
	return Unknown // not declared, or conflicting declarations
}

var (
	gitPushRe = regexp.MustCompile(`(^|[\s;&|()])git\s+push(\s|$)`)
	cdRe      = regexp.MustCompile(`cd\s+([^\s&|;()]+)`)
	segSplit  = regexp.MustCompile(`\s*(\|\||&&|;|\|)\s*`)
	broadRe   = regexp.MustCompile(`(^|\s)(--?all|--?mirror)(\s|=|$)`)
	// landRe matches `cg worktree land`, with root flags (`--no-auto-update`)
	// between `cg` and `worktree` (L6).
	landRe = regexp.MustCompile(`(^|[\s;&|()])cg(\s+--?[A-Za-z][\w-]*(=\S*)?)*\s+worktree\s+land(\s|$)`)
	// strategyRe finds a --strategy value in either spelling.
	strategyRe = regexp.MustCompile(`(^|\s)--strategy(=|\s+)([^\s=]+)`)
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
	// allow must not let a direct-to-main land through (L1).
	// Quoted text (a commit message naming the command) is not a land (L6).
	if landRe.MatchString(shellx.MaskQuoted(in.Command)) {
		if d, ok := landGate(ctx, areasDir, in); ok {
			return d, true
		}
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
		return permission("allow", "area declares direct-push policy for "+slug), true
	case PR:
		return prGate(ctx, targetCwd, in.Command, slug), true
	default:
		return "", false
	}
}

// landGate decides a `cg worktree land` (L1–L4): a deny when the land's
// effective strategy is direct-to-main and the area files declare the target
// repo PR-only, else no output (L3). The target is the push gate's: the first
// `cd <dir>` (a relative one against the hook's cwd), else the hook's cwd.
func landGate(ctx context.Context, areasDir string, in GateInput) (string, bool) {
	target := resolveTargetCwd(in)
	if !filepath.IsAbs(target) && in.SessionCWD != "" {
		target = filepath.Join(in.SessionCWD, target)
	}
	remote, err := gitx.RemoteURL(ctx, target, "origin")
	if err != nil || remote == "" {
		return "", false
	}
	slug := slugFromRemote(remote)
	if Lookup(areasDir, slug) != PR {
		return "", false
	}
	strategy := landStrategyFlag(in.Command)
	if strategy == "" {
		r, err := worktree.ResolveRepo(ctx, target)
		if err != nil {
			return "", false
		}
		strategy = r.Strategy
	}
	if strategy != workspace.StrategyDirectToMain {
		return "", false
	}
	return permission("deny", "area declares PR-only policy for "+slug+
		" — `cg worktree land` here would land with direct-to-main, pushing straight to its default branch; "+
		"run `cg worktree land --strategy pr` (or without --strategy where pr is the default) to open a pull request instead"), true
}

// landStrategyFlag returns the --strategy value of the `cg worktree land` in
// command (`--strategy x` or `--strategy=x`; the last one when repeated), or
// "" when it has none.
func landStrategyFlag(command string) string {
	for _, seg := range shellx.Split(command, segSplit) {
		masked := shellx.MaskQuoted(seg)
		loc := landRe.FindStringIndex(masked)
		if loc == nil {
			continue
		}
		// The last --strategy outside quotes wins, as cobra reads repeated
		// flags; its value is read from the unmasked text.
		tail := " " + seg[loc[1]:]
		if ms := strategyRe.FindAllStringSubmatchIndex(" "+masked[loc[1]:], -1); len(ms) > 0 {
			m := ms[len(ms)-1]
			return strings.Trim(tail[m[6]:m[7]], `"'`)
		}
		return ""
	}
	return ""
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
		return permission("deny", "area declares PR-only policy for "+slug+
			" — broad pushes (--all/--mirror) would land changes on "+defaultBranch+", which requires a PR")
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
		return permission("deny", "area declares PR-only policy for "+slug+
			" — direct push to "+defaultBranch+" is blocked; push a session branch and open a PR instead")
	}
	return permission("allow", "area declares PR-only policy for "+slug+
		"; pushing feature branch "+target+" is allowed (PR enforcement happens at merge time on the host)")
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
