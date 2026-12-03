# Plan — #277

Size **L**, delivered as **two PRs** (Q13), each one milestone of review, each with an independent review before it
opens and after each substantive push. Both are `feat` (decision 11, as the owner decided). The one changed
default, `land` outside a workspace (W2), is documented today (`--strategy` help, `cmd/worktree.go:32`;
`docs/cg-subcommands.md`); the owner chose not to count it as breaking. Each PR description has the "Impact on
workspaces" section CONTRIBUTING asks for: PR 1 says the push-policy fix and the Bash half of the prompt reach
existing workspaces on upgrade, the `Write|Edit|NotebookEdit` entry needs adding by hand (E1, D4), and `land`
outside a workspace now opens a PR; PR 2 says `/wrap` changes on `cg sync` (drift where it was edited).

| PR | Branch | Title | Scenarios | Description says |
|---|---|---|---|---|
| 1 | `gh-277-external-repo-worktrees` | `feat: session worktrees and a write-time prompt for repositories outside the workspace` | W1–W8, L1–L6, G1–G8, S1–S2, E1, D1–D4 | `Part of #277` |
| 2 | `gh-277-external-repo-worktrees-record` | `feat: record, list and clean up session worktrees of external repositories` | R1–R6, V1–V3, C1–C2 | `Fixes #277` |

**Order and base.** PR 1 starts after the agreement, on this branch (the specs folder is committed with it). PR 2
starts from `main` once PR 1 has merged (it builds on `--repo` and the outside-workspace defaults); it could be
stacked on PR 1 earlier, but a stacked PR retargets and re-reviews when PR 1 changes, so it waits. If #334 merges
first, the branch rebases onto it (overlap: spec, "Overlap with #334"). After every rebase or
update from `main`: compare `git diff <base>...<head> | git patch-id --stable` before and after, list the files that
landed since and overlap the branch, and say both on the PR.

**Every milestone:** each new test fails before its change; guard tests (refusals and denies: W1 unset `origin/HEAD`,
W8, L1, G2, G7, Q4's refusals) also get a mutation check (remove the guard, see the test fail, restore). `make check`
passes. After changing a hook wrapper, a skill or `settings.json`'s template, `git fetch --tags && go generate ./cmd`
(`TestClaudeFileHistoryCoversEmbed`). The Windows rules of CONTRIBUTING apply: paths through `filepath`, stored with
`/`, compared after `EvalSymlinks`; no shelling out but `git` and `gh`; files closed before removal in tests. Both PRs
change platform-sensitive code (paths, locks), so CI runs on the pushed branch (`gh workflow run ci.yml --ref
<branch>`) before the PR opens.

## PR 1 — Part 1

### M1 — `cg worktree` outside a workspace; the push policy covers `land`

Scenarios W1–W8, L1–L6, U1, U2.

- `cmd/worktree.go`:
  - `worktreeRootConfig` takes the repository from `--repo` when given (W7), else the cwd, as today. It decides
    "outside a workspace" (Q1) and then sets the landing branch (W1: `origin/HEAD`, usage error when unset, Q2; W3:
    the main worktree's branch, Q3) and the default strategy `pr` with an `origin`, `local` without (W2, W3). Inside a
    workspace the code path is today's.
  - `create`: `--branch <name>` (W8, outside only; `git check-ref-format --branch`; not the landing branch);
    `--repo` on `create`, `remove`, `list`.
  - `land`: outside a workspace, the branch check accepts the branch of a linked worktree at `<repo>--<slug>` other
    than the landing branch (Q4). `remove`: outside a workspace, the branch is the one checked out at
    `<repo>--<slug>` when there is one (Q4). `list`: marks linked worktrees at `<repo>--<slug>` (Q4).
- `internal/worktree/`: `Options` and `LandOptions` gain what Q4 needs (the branch to remove; whether any branch of a
  `<repo>--<slug>` worktree may land); `ensureSessionBranch` and `Remove` use them. `gitx`: a `RemoteHead` that
  returns `origin/HEAD` or an error, without `DefaultBranch`'s fallback (which stays for its other callers).
- `internal/pushpolicy/`: `Gate` also matches `cg worktree land` (L6's regex: `cg`, optional root flags, `worktree`,
  `land`); resolves the target repo (L4) and the effective strategy (L2: the flag in both spellings, else the target
  repo's `.cg.json`, else the default by W2/W3 or today's); denies by L1, else no output (L3). It reuses
  `Lookup`, `slugFromRemote` and `permission`; the strategy default comes from one function shared with
  `worktreeRootConfig`, so the hook and `land` can't disagree.
- `cmd/pushpolicy.go`: the workspace for the policy tables is the hook `cwd`'s, else `$CLAUDE_PROJECT_DIR`'s (L5).
- Tests (throwaway repos with a bare `origin`, as `internal/worktree` tests do):
  - outside a workspace: create/land/remove/list with `origin/HEAD` on `master`; unset `origin/HEAD` refused with
    the hint; no `origin` on `master` lands locally onto `master`; detached main worktree refused (Q3); land
    defaults to `pr` (a fake `gh` on `PATH` records its arguments; no network); `--strategy direct-to-main` lands
    directly; `--strategy local` refused; `--branch feat/x` created, landed and removed; `--branch` refused inside a
    workspace and for the landing branch; `remove` of a `--branch` worktree refused with unlanded commits and with a
    dirty tree (Q4); `land` with `pr` and no `gh` on `PATH` (W4); path and branch prefix outside a workspace (W6);
    `--repo` from an unrelated cwd, the badge root unchanged (W7); a nested workspace counts as inside (Q1).
  - inside a workspace: the existing tests pass unchanged (U1).
  - push gate: `cg worktree land`, `cd <repo> && cg worktree land`, `--strategy direct-to-main` and
    `--strategy=direct-to-main`, `cg --no-auto-update worktree land`, against repos declared `pr`, `direct`, and
    undeclared; a target repo whose `.cg.json` sets `direct-to-main`; hook `cwd` outside a workspace with
    `CLAUDE_PROJECT_DIR` set and unset, for `cg worktree land` and for `git push` (L5, Q16); `CG_WORKSPACE` taking
    precedence (Q15); existing `git push` tests unchanged (U2).

### M2 — the repo-gate hook, the start-gate variant, the sync notice

Scenarios G1–G8, S1–S2, E1, U3, U4.

- `cmd/session.go`: hidden `cg session repo-gate` (G1). Input: `session_id`, `cwd`, `tool_name`,
  `tool_input.{file_path,notebook_path}`. Finds the session workspace and its badge root (Terms, Q15), resolves the
  target (G4), decides (G2, G3, G8), fails open (G7). `cmd/pushpolicy.go` and `internal/pushpolicy`: the same
  workspace lookup (L5, Q15), and for every Bash command, before the push and land decisions, the shared Bash check;
  its deny is the only output (G1, G4). `pushGateInput` gains `session_id` (G5 needs it; the push decision doesn't).
- `internal/session/repogate.go` (new): the Bash parsing (segments, git subcommand from Q6's list after git's
  global options, `-C`, `cd`), the "primary clone of an external repo" check (two `git rev-parse` calls, as
  `inMainWorktree`), the `<id>.repogate` state read and append under `withBadgeLock` (G5), and the deny JSON (the
  push gate's shape; the reason text in G2). Pruning: a third glob in `pruneStaleContexts` (G6).
- `internal/session/gate.go`: S1's warning variant when the cwd's common root is not the badge root's repo; S2's
  text unchanged.
- Templates: `templates/workspace/.claude/hooks/repo-gate.sh` (new, mode 0755, in `frameworkClaudeFiles`);
  `templates/workspace/.claude/settings.json` gains one PreToolUse group, matcher `Write|Edit|NotebookEdit` (G1).
- `cmd/sync.go`: E1's notice (Q7): after reconciling, list framework hook wrappers whose install path no command in
  `.claude/settings.json` references.
- Tests: Write, Edit, NotebookEdit and Bash targets in a primary clone, a linked worktree, the workspace's main
  worktree, a non-repo directory, a bare repo, another workspace (G8); a file whose directory doesn't exist yet;
  deny then allow for the same repo, and a second repo denied separately; `git -C rel/path add`, `cd x && git
  commit`, `cd rel && git -C sub add`, `cd ~/x && git add`, `git -C C:\repo add` and `cd C:/repo && git add` (path
  parsing; drive paths in a Windows-only test), `git stash list` and `git apply --check` (not watched), `git status`
  (not watched), `git push` (the push decision, not the prompt), the Bash check reached through
  `cg push-policy gate`; `git add -A && git commit -m x && git push` in a primary clone of a repo declared `direct`
  and on a feature branch of one declared `pr` denied by the repo-gate, not allowed (G1), then on retry given the
  push decision; a hook whose `cwd` is inside another workspace while `CG_WORKSPACE` or
  `CLAUDE_PROJECT_DIR` names the session's (G8, Q15); state under the badge root when the `cwd` is a session
  worktree of the workspace (G5); two concurrent calls for one repo deny once (the
  lock); malformed input, no session ID, unwritable state directory → no output (G7); inside `cg push-policy gate`,
  in the primary clone of an external repo with no `.repogate` entry yet, an unwritable state directory with
  `git add x && git push` to a `pr` repo's default branch gets the push deny and no repo-gate deny (G7); pruning of an old
  `.repogate` with and without its badge (G6); the gate variant and the unchanged text (S1, S2) with the default
  template and a template without the token; the sync notice for a wrapper `settings.json` doesn't call, and none
  when it does, in both the dry run and `--apply` (E1); the template `settings.json` parses and its new group has the
  expected matcher and timeout.

### M3 — docs, note, `/wrap`

Scenarios D1–D4.

- `docs/cg-subcommands.md` (D1), `templates/notes/area-rules.md` (D2), `templates/skills/wrap/SKILL.md` Phases 7–8
  (D3), `docs/workspace-sync.md` (D4).
- `go generate ./cmd` for the skill change.

## PR 2 — Part 2

### M4 — record, list, warn, clean up

Scenarios R1–R6, V1–V3, C1–C2, U3.

- `internal/session/context.go`: key `repoWorktrees` (Q8); `AddRepoWorktree(root, id, entry)` (replace by path) and
  `ClearRepoWorktreeAll(root, path)` (every session's file, as `ClearWorktreeAll`), under the badge lock; the array
  deleted when empty (R5). `Context` gains the field for readers; badge rendering ignores it (R6).
- `cmd/worktree.go`: after `create` in an external repo, record (R1–R4) and warn (V1, reading the badge root's state
  files with `cg active`'s windows, Q10); `remove` clears records (R5); `list --session` (V3).
- `cmd/active.go`, `internal/session/active.go`: `repo_worktrees` in `--json` only (V2).
- `templates/skills/wrap/SKILL.md` Phase 8: C1 and C2 (Q11, Q17–Q19), and C2's exception in Phase 8's confirmation
  and `--force` rules; `docs/cg-subcommands.md`: the state
  file section gains the key, `cg active --json` and `list --session`; `go generate ./cmd`.
- Tests: record from an external repo with `CLAUDE_CODE_SESSION_ID` and `CG_WORKSPACE`; with `--repo` from the
  workspace and no `CG_WORKSPACE`; no session ID / no workspace → note, no record, exit 0 (R3); a record write
  failure → warning, exit 0 (R4); the `worktree` key untouched (R2); reuse replaces the entry; remove clears it in
  every session's file and drops the empty array (R5); the badge and `cg active` default output with and without
  the key (R6); the warning for a live other session, none for a stale one or the caller (V1); `--json` with and
  without entries (V2); `list --session` empty and filled, from another cwd (V3).

## Cross-repo

None: no extension, registry or schema change. The squash-aware landed check in `cg worktree remove` is the
follow-up issue #339 (Q11), not part of either PR.

## Risks

- **Claude may stop instead of retrying after the deny** (assumption, med, from the analysis). The reason says
  retrying is allowed; a subagent or scripted run sees one refusal per repo. Observable in the first sessions after
  release; the fix would be wording, not mechanism.
- **A home directory that is a git repository** (dotfiles) makes the first write under it deny once per session.
  By design (it is a primary clone); the docs name it.
- **Existing workspaces won't get the write half of the prompt until they wire it** (correction 3, Q7). The
  push-policy fix and the Bash half reach them without wiring.
- **Overlap with #334** in `cmd/sync.go`, `cmd/init.go`, `docs/cg-subcommands.md` and `docs/workspace-sync.md`
  (spec, "Overlap with #334"): a rebase, not a behaviour clash.
- **Windows without Git Bash:** a shell-form PreToolUse hook that fails there can block the call when `onFailure`
  is unset (hooks reference). The existing push-policy hook already carries this for Bash; the repo-gate's
  `Write|Edit|NotebookEdit` entry extends it to file edits. The template keeps the shell form, as every other entry;
  the docs (D1) name the case and Git Bash as the requirement.
- **Hook latency:** the repo-gate adds up to two `git rev-parse` calls per write and per watched git command (in the
  push gate's process for Bash); the 5-second timeout fails open (G7). The push gate's timeout stays 5 seconds and now
  also covers the repo-gate's `rev-parse` calls and up to 1 second of lock wait (G5): if that budget runs out, the
  push decision is lost too and the call goes to the normal permission flow (unlikely; the push gate's own work is a
  few git calls).
