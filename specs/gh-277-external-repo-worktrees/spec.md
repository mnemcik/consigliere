# Spec — session worktrees for repositories outside the workspace (#277)

Implements the owner's decisions on the refreshed analysis
([issue comment](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7343404944)): decisions 1–12 and 14 of
[analysis.md](analysis.md#open-decisions) as proposed, 13 settled by #303. Both parts; `deny` the first primary-clone
write per repo per session; core; released as `feat`. Each scenario below is one behaviour and maps to at least one
test; [plan.md](plan.md) says how it is delivered (two PRs, Q13). Q1–Q19 at the end are gaps the decisions don't
settle, or places where `main` differs from what the analysis says; each has a proposed answer for the owner's
agreement. Nothing in the scenarios that depends on a question is decided until the owner answers it.

Written against `main` at `21ff738`. `cmd/`, `internal/`, `templates/` and `docs/` are unchanged since the analysis's
base `d960fce`, so its code references still hold; four facts differ from the analysis (below).

## Corrections to the analysis

Re-checked against `main` and the hooks reference (https://code.claude.com/docs/en/hooks, read 2026-12-03; the page
shows no date or version of its own):

1. **`if` does match compound commands.** The analysis says an `if` rule such as `Bash(git *)` won't match
   `cd x && git add`. The reference says each subcommand of a compound command is checked (`npm test && git push`
   matches `Bash(git *)`), and that a hook whose input Claude Code can't split runs regardless of the pattern. So
   `if: "Bash(git *)"` could narrow a separate Bash entry (Q7's alternative) without missing `cd … && git …`; cg still decides
   which git commands count (G4).
2. **Bash input has no `cwd`.** The reference lists `command`, `description`, `timeout` and `run_in_background` for
   Bash; the top-level `cwd` is the only one. The analysis's "else `tool_input.cwd`" step is dropped for the new
   prompt. The push-policy gate's existing read of it is harmless and stays.
3. **`settings.json` is user-owned.** The analysis says every workspace gets the new hook entry on `cg sync`. It
   doesn't: `cg init` writes `.claude/settings.json` once and never again (`cmd/init.go:234-244`), and `cg sync`
   installs a new hook wrapper without wiring it (`docs/workspace-sync.md`, "Hooks need wiring"). New workspaces get
   the entries from the template; existing ones need them added (Q7). The push-policy fix (L1–L5) needs no new
   wiring: it runs in the existing Bash hook.
4. **NotebookEdit's input fields aren't in the reference.** The prompt reads `tool_input.notebook_path`, as
   `cg session mark-dirty` already does (`cmd/session.go:94-100`) (assumption, high).

Hook facts the spec relies on (same reading): PreToolUse input carries top-level `session_id` and `cwd`;
`Write`/`Edit` carry `tool_input.file_path`; output `hookSpecificOutput.permissionDecision: "deny"` prevents the call
and shows `permissionDecisionReason` to Claude; exit 0 with no output leaves the call to the normal permission flow;
a timed-out or failing (non-2) hook doesn't block; when several PreToolUse hooks decide, `deny` wins; command hooks
get `CLAUDE_PROJECT_DIR` in their environment; a matcher of letters and `|` is a list of exact tool names; `if` holds
one permission rule (`Bash(git *)`) on a handler; the default command-hook timeout is 600 seconds, set per handler in
seconds. Two more facts bear on failing open (G7): a hook that fails or times out lets the call through unless the
handler sets `"onFailure": "block"` (Claude Code v2.1.295 or later), which the template never sets; and on Windows
without Git Bash a failing shell-form PreToolUse hook with `onFailure` unset can block the call, as the existing
push-policy hook already can (plan, Risks). The Write and Edit field lists come from the reference's tool-input
tables; `if` has no minimum-version note there.

## Terms

- **Workspace repo:** the git repository of the session's workspace. For the hooks below (L1–L6, G1–G8) the
  **session's workspace** is `CG_WORKSPACE` as `sessionRepoRoot` reads it (`cmd/external.go:495-505`), else the
  workspace of `$CLAUDE_PROJECT_DIR`, else the workspace of the hook's `cwd` (Q15). Its **badge root** is its common
  root (`rootsOf`, `cmd/session.go:785-798`), where badges, locks and pruning already live. Commands that aren't
  hooks use the session repo root as today (`CG_WORKSPACE`, else the cwd's workspace).
- **External repo:** a git repository other than the workspace repo (different common root).
- **Outside a workspace:** a repository with no Consigliere workspace of its own (Q1). Inside a workspace,
  `cg worktree` behaves as today.
- **Primary clone:** an external repo's main worktree (its toplevel equals its common root), as opposed to a linked
  worktree. Bare repositories have none and are never treated as one.
- **Session worktree of an external repo:** a linked worktree at `<repo>--<slug>` made by `cg worktree create`.
- **Deny once:** the first watched call per external repo per session is refused with a reason; later ones in that
  repo pass (decision 2).

## Part 1 — worktrees outside a workspace, the push policy, the prompt

### Defaults outside a workspace (decision 5)

- **W1** WHEN `cg worktree create|land|remove|list` run outside a workspace in a repo with an `origin` THEN the
  landing branch is the remote's default branch, read from `refs/remotes/origin/HEAD` (`gitx.DefaultBranch` without
  its fallback to `main`); when that ref is unset, the command fails with a usage error naming the fix (Q2).
- **W2** WHEN `cg worktree land` runs outside a workspace in a repo with an `origin` and no `--strategy` THEN it lands
  with `pr`: pushes the session branch and opens a pull request with `gh` against the landing branch, as the `pr`
  strategy does today. `--strategy direct-to-main` lands directly (subject to L1); `--strategy local` is refused as
  today (no switching into `local`).
- **W3** WHEN the repo has no `origin` THEN the strategy is `local` (unchanged) and the landing branch is the branch
  checked out in the repo's main worktree (Q3).
- **W4** WHEN `pr` is the strategy and `gh` is not on `PATH` THEN `land` fails as today (usage error naming `gh`);
  the docs say to push the branch by hand on a host `gh` doesn't serve (decision 5).
- **W5** WHEN the commands run inside a workspace THEN their defaults, `.cg.json` settings and output are unchanged.
- **W6** Worktree path (`<repo>--<slug>`) and branch prefix (`session/`) are unchanged outside a workspace.

### Command surface (decisions 4, 6)

- **W7** WHEN `cg worktree create|remove|list` get `--repo <path>` THEN they act on the repository containing
  `<path>` (its common root), from any cwd (Q5). They don't change directory: the session repo root and its badge
  root (`sessionBadgeRoot`, R1, R5) still come from `CG_WORKSPACE` or the real cwd. A `<path>` outside any git
  repository is a usage error. `land` takes no `--repo`: it runs from inside the worktree it lands.
- **W8** WHEN `cg worktree create <slug> --branch <name>` runs outside a workspace THEN the worktree at
  `<repo>--<slug>` is on `<name>` instead of `session/<slug>`, created off the landing branch as today; `<name>` must
  pass `git check-ref-format --branch` and differ from the landing branch, else a usage error. Inside a workspace
  `--branch` is a usage error. `land`, `remove` and `list` handle such a worktree as Q4 says.

### The push policy covers `cg worktree land` (decisions 5, 12)

- **L1** WHEN the PreToolUse Bash hook sees a command containing `cg worktree land` whose effective strategy is
  `direct-to-main`, and the area files declare the target repo `pr` THEN it denies the call with a reason naming the
  repo, its policy, and `cg worktree land` without `--strategy` (or `--strategy pr`) as the fix.
- **L2** The effective strategy is what `land` would use in the target repo: `--strategy x` or `--strategy=x` in the
  command, else the target repo's `.cg.json` `worktree.landingStrategy`, else the default for that repo (W2/W3
  outside a workspace; today's inside one). *Amended by the owner* ([#353 comment](https://github.com/mnemcik/consigliere/pull/353#issuecomment-7421673137)): a `--strategy` value
  before the land is judged for shell-expansion characters, as a script would be.
- **L3** WHEN the effective strategy is `pr` or `local`, or the repo is declared `direct`, or not declared THEN the
  hook emits nothing for the land and the call goes through the normal permission flow.
- **L4** The target repo is found with the push gate's existing rule (`resolveTargetCwd`,
  `internal/pushpolicy/pushpolicy.go:116-132`): the first `cd <dir>` in the command (`~/` expanded; a relative dir
  resolves against the hook's `cwd`), else the hook's `cwd`. That rule is unchanged for `git push`. A land run from inside `<repo>--<slug>` resolves
  the repo by its `origin` URL, as the push gate does from a linked worktree.
  *Amended by the owner* ([#277 comment](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7406992470)):
  for `cg worktree land` only, the target is the last `cd <dir>` before the land, matched as a command of its own (at
  the start of the command or after `;`, `&&`, `||`, `|` or `(`), else the hook's `cwd`; the rule for `git push`
  stays as above. *Amended by the owner*
  ([#277 comment](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7414836616)): that `cd <dir>`
  target is read only when `<dir>` is one plain literal path (a single argument with no `$`, backtick, glob or brace
  characters, after removing plain quotes); for any other `cd` target the hook's `cwd` is used, as when there is no
  `cd`. *Amended by the owner*
  ([#353 comment](https://github.com/mnemcik/consigliere/pull/353#issuecomment-7421341092)): when a command isn't a
  plain list, a land is checked against up to 256 possible readings of it, and denied (L1) if any reading reaches a
  repository declared `pr`; a land with more readings is denied unless it plainly says `--strategy pr` or `local`
  (no other `--strategy` after the land, none before it holding a variable, nothing naming `direct-to-main`).
- **L5** The policy tables are read from the session's workspace (Terms); only when none is found does the hook
  stay silent. Today the hook reads only the hook `cwd`'s workspace and returns silently outside one
  (`cmd/pushpolicy.go:69-74`). For `git push` this is a change (Q16): a push run with the hook's `cwd` outside the
  workspace then gets the push gate's existing decisions, including its `allow` for a repo declared `direct` and for
  a feature branch of a repo declared `pr` (`internal/pushpolicy/pushpolicy.go:107,177`), where today it gets the
  normal permission flow.
- **L6** Matching is best effort, as for `git push`: `cg worktree land` with root flags between `cg` and `worktree`
  (`cg --no-auto-update worktree land`) matches; aliases and scripts don't. The `git push` decisions are unchanged.
  *Amended by the owner* ([#353 comment](https://github.com/mnemcik/consigliere/pull/353#issuecomment-7421341092)):
  quoted forms match too, and the land check fails closed on them. *Amended by the owner*
  ([#353 comment](https://github.com/mnemcik/consigliere/pull/353#issuecomment-7421673137)): a land the strict pattern can't place is denied wherever any repository is declared `pr`,
  unless it reads plainly as `--strategy pr` or `local`.

### The prompt at write time (decisions 2, 3, 12)

- **G1** A new hidden command `cg session repo-gate` runs as a PreToolUse hook through a new wrapper
  `.claude/hooks/repo-gate.sh` (same shape as the other wrappers: no-op without `cg`), registered in the workspace
  template's `settings.json` with matcher `Write|Edit|NotebookEdit` and a 5-second timeout. The Bash half of the
  prompt runs inside the existing `cg push-policy gate` (Q7), sharing the code of `cg session repo-gate`, and runs
  **before** the push and land decisions: when it denies (G2), that deny is the hook's only output, so a push gate
  `allow` can't let `git add -A && git commit && git push` through to a primary clone unprompted; otherwise the
  push and land decisions run as today. No new Bash entry.
- **G2** WHEN a watched call's target is inside the primary clone of an external repo AND the session has not been
  told about that repo THEN the hook denies the call. The reason names the repo's path, says that another session
  may share this checkout's index, gives `cg worktree create --repo <repo> <slug>` (then work in the printed path),
  and says that retrying the same call is allowed if working in the primary clone is intended. The repo is recorded
  as told before the deny is printed.
- **G3** WHEN the session has already been told about that repo, OR the target is in a linked worktree, OR in the
  workspace repo (its main worktree included: that is the start gate's job), OR in no git repository, OR in a bare
  repository THEN the hook emits nothing.
- **G4** The watched calls: `Write`, `Edit` and `NotebookEdit` (target: the directory of `tool_input.file_path`, or
  `notebook_path`; the nearest existing ancestor when the file or its directory doesn't exist yet); and Bash commands
  with a git subcommand that changes the index, the branch or the working tree (Q6), in any segment of the command.
  The Bash target is the `-C <dir>` of that git invocation, else the last `cd <dir>` before it, else the hook's
  `cwd`. A relative `cd` or `-C` resolves against the directory in effect before it (the hook's `cwd`, then each
  earlier `cd` in order); `~/` is expanded; Windows drive paths (`C:\…`, `C:/…`) are absolute. Best effort, as the
  push gate: unparsable forms are not watched. *Amended by the owner*
  ([#353 comment](https://github.com/mnemcik/consigliere/pull/353#issuecomment-7421341092)): a command read in loose
  mode (quotes, substitutions, heredocs or comments) fails closed, so some forms this item calls unparsable are
  reported. *Amended by the owner* ([#353 comment](https://github.com/mnemcik/consigliere/pull/353#issuecomment-7421673137)): `git apply --numstat` and `--summary` count as read-only
  next to Q6's `--check` and `--stat`.
- **G5** "Told" state is per session, in `<id>.repogate` under the badge root's `.claude/session-context/`
  (outside the `*.json` and `*.lock` globs badge readers and pruning use), one repo common root per line with `/`
  separators. The hook creates that directory if missing, then reads and appends under the session's badge lock, so
  parallel calls to one repo deny once; best effort, because the lock runs unlocked after its 1-second wait
  (`internal/session/lock.go:21-40`), when two denies for one repo are possible. Paths compare after `EvalSymlinks`, case-insensitively where `sameRecord` does.
- **G6** Pruning removes a `*.repogate` file with the lock files' rule: older than `pruneDays` and its badge gone.
- **G7** The hook fails open: malformed input, no `session_id`, no session workspace found, a git or file error, or
  a state file that can't be written all mean no output and exit 0, never a deny (a deny without state would repeat
  on every call). Inside `cg push-policy gate` (G1), failing open means no repo-gate output only: the push and land
  decisions still run.
- **G8** WHEN the external repo is itself another Consigliere workspace THEN it counts as external (Q14).

### The start gate names the external repo (decision 14)

- **S1** WHEN the start gate runs with its `cwd` in the main worktree of an external repo THEN `{{worktree_warning}}`
  is a variant that names that repo and gives `cg worktree create --repo <repo> <slug>`. The badge file it names
  stays in the session's workspace (unchanged since #303).
- **S2** WHEN the `cwd` is the workspace's own main worktree THEN the warning is today's text, byte for byte. A gate
  template without `{{worktree_warning}}` shows neither (unchanged).

### Existing workspaces

- **E1** WHEN `cg sync` installs or updates a framework hook wrapper that `.claude/settings.json` doesn't reference
  THEN it prints one line per such wrapper naming it and the docs section with the entry to add (Q7). `cg sync` still
  never edits `settings.json`.

### Docs and `/wrap` (Part 1, decision 9)

- **D1** `docs/cg-subcommands.md` describes `cg worktree` outside a workspace: W1–W8, L1–L6, the `pr` default and its
  `gh` requirement (push by hand elsewhere), submodules and LFS not set up in the new worktree, and that a sibling
  `<repo>--<slug>` may sit outside the agent's allowed working directories (edits there can prompt). It describes
  `cg session repo-gate` (G1–G8) and the gate variant (S1).
- **D2** `templates/notes/area-rules.md`, "External Repo → Area Lookup": one trigger-only paragraph: before writing
  in an external repo, create a session worktree there with `cg worktree create --repo <repo> <slug>` and work in it;
  land with `cg worktree land` (opens a PR by default).
- **D3** `templates/skills/wrap/SKILL.md`, Phase 8 (end mode): for each external repo this session worked in, list
  its session worktrees (`cg worktree list --repo <repo>`) and offer to remove this session's with an unforced
  `cg worktree remove --repo <repo> <slug>`; a refusal (unlanded commits, an open PR, a dirty tree) is reported and
  the worktree kept (decision 9; PR 2 adds C2's removal without asking, Q11, Q18). Phase 7's "fall back to the
  repo's default: branch-and-PR" points to `cg worktree land`'s `pr` default.
- **D4** `docs/workspace-sync.md`, "Hooks need wiring": the repo-gate entry to add (E1's target).

## Part 2 — record, show, clean up (decisions 7–10)

- **R1** WHEN `cg worktree create` makes or reuses a worktree of an external repo AND a session ID is known
  (`CG_SESSION_ID`, else `CLAUDE_CODE_SESSION_ID`) AND the session repo root is found (`CG_WORKSPACE`, else the
  cwd's workspace, which `--repo` from the workspace makes available) THEN it adds `{repo, path, branch}` to the
  `repoWorktrees` array (Q8) of the session's state file under that root's badge root, replacing an entry with the
  same path. Paths are recorded as `recordPath` spells them, with `/`.
- **R2** The `worktree` key is never written for an external repo (unchanged since #303), and `repoWorktrees` never
  holds a worktree of the workspace repo.
- **R3** WHEN no session ID or no session repo root is found THEN the worktree is still created, and cg prints one
  note on stderr that it isn't recorded (decision 8). No `--workspace` flag.
- **R4** WHEN recording fails THEN cg prints a warning and exits 0 with the path, as `recordSessionWorktree` does.
- **R5** WHEN `cg worktree remove` removes a worktree THEN every session's `repoWorktrees` entry with that path is
  removed, in the badge roots `remove` already clears (`uniqueRoots(root, sessionBadgeRoot)`); an array left empty
  is deleted.
- **R6** A state file with only `repoWorktrees` (or with it beside other keys) renders the badge and lists in
  `cg active` exactly as without it.
- **V1** WHEN `cg worktree create` runs in an external repo AND another live session of the same workspace records
  a worktree of that repo THEN it prints one warning line per such session on stderr (session ID, its project if
  any, the worktree path) and goes on (decision 10). Live: the badge's mtime within the active or dirty window, as
  `cg active` judges it (Q10); the caller's own session is skipped.
- **V2** `cg active --json` adds `repo_worktrees` (array of `{repo, path, branch}`) to a record whose state file has
  entries, and omits it otherwise. The default and `--slugs` output are unchanged. Sessions without a project stay
  unlisted, as today (Q10).
- **V3** `cg worktree list --session` prints the current session's recorded external worktrees, one per line with
  the columns `REPO`, `BRANCH`, `PATH`, from any cwd, and nothing (exit 0) when there are none or no session is
  known (Q9).
- **C1** `/wrap` Phase 8 (end mode) takes the external worktrees from `cg worktree list --session`, adds any from
  D3's listing that aren't recorded, removes without asking those C2 covers, and offers the unforced removal of
  each of the others (decision 9 as amended by Q11). It runs before Phase 9's `cg session release`, which deletes the
  state file and with it the record (Q12).
- **C2** WHEN `/wrap` Phase 8 (end mode) comes to an external worktree recorded for this session (V3; Q19) AND its
  tree is clean (`git status --porcelain --untracked-files=all` in it prints nothing, as cg's own dirty check runs
  it) AND its PR is verified `MERGED` (Q17) THEN `/wrap` removes it without asking: `cg worktree remove --repo
  <repo> <slug>`, and only when that refuses for unlanded commits (exit 2, the message names "unlanded commits"; the
  squash-merge case, and a rebase merge alike), the same command with `--force`, after checking the tree is still
  clean the same way. The unforced command checks unlanded commits before the tree, so in that case it is no
  dirty-tree guard and the `/wrap` check is the only one. Any other refusal is reported and the worktree kept. In
  every other case `/wrap` asks the user, as C1 says: it offers the unforced removal only, never `--force` (Q11).
  Phase 8's rules that every destructive action is confirmed, that `--force` is never used without asking, and that
  `--force` never replaces the proof of an unforced exit 0 are rescoped to say "except C2's case", where the
  `/wrap` check above is the proof. *Amended by the owner*
  ([#277 comment](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7457754385)): the clean check, both
  before the removal and before `--force`, is `git status --porcelain --ignored --untracked-files=all` (exits 0 and
  prints nothing): a `!!` line, an ignored file, makes the tree not clean, so `/wrap` asks as C1 says; and the
  command is `cg worktree remove --repo <repo> -- <slug>`, with `--` before the slug. Keeping ignored files instead
  of asking is a later change (#360), which amends C2 again: see
  [gh-360 spec](../gh-360-keep-ignored-files/spec.md).

## Unchanged

- **U1** Inside a workspace, `cg worktree` create/land/remove/list, the `worktree` record and `CG_SESSION_WORKTREE`
  behave as today.
- **U2** The push gate's `git push` decisions for given tables, and its target rule, are unchanged; which tables it
  reads changes (L5, Q15, Q16): from outside a workspace, and for a `cwd` inside a workspace other than the
  session's. A command the repo-gate denies (G1) gets that deny instead of the push decision.
- **U3** The start gate for the workspace's own checkout, the badge, `cg active`'s default output and `--slugs`.
- **U4** No change to `cg start` or the session-start and session-end hooks' inputs.

## Overlap with #334

#334 (`cg start` seat setting, branch `gh-334-cg-local-seat`, no PR open on 2026-12-03) changes `cmd/start.go`, adds
`cmd/start_local.go`, `cmd/init_gitignore.go` and `internal/workspace/local*.go`, and edits `cmd/init.go` (the
`.gitignore` step), `cmd/sync.go` (a `.gitignore` step at the end of `runSync`), `docs/cg-subcommands.md` (a
`.cg.local.json` section), `docs/workspace-sync.md` (a "Machine-local settings" section), `README.md` and
`templates/workspace/.gitignore`. #334 touches no session hook; this spec doesn't touch `cg start`. Shared files:
`cmd/sync.go` and `cmd/sync_files_test.go` (E1 adds its notice at the end of `runSync`, next to #334's step, and its
tests: a textual conflict likely, no behaviour clash; E1 runs in both the dry-run and `--apply` paths), `cmd/init.go` (PR 1 adds a line to
`frameworkClaudeFiles`, a different hunk), `docs/cg-subcommands.md` and `docs/workspace-sync.md` (different
sections), and the `internal/workspace` package (this spec only reads it, Q1). Whichever merges second rebases.

## Questions for the owner (gaps and drift, each with a proposed answer)

- **Q1 — what "outside a workspace" means.** The decisions say "a repository with no `.cg.json`"; `cg worktree`
  reads `.cg.json` only at the repo's common root, so a workspace nested below its git toplevel would count as
  outside and switch to the new defaults. **Proposed:** outside = no `.cg.json` at the common root and no workspace
  found walking up from the cwd (or `--repo` path) within that repository. *Alternative:* only the common root is
  checked, as for today's config read.
- **Q2 — `origin/HEAD` unset** (common after `git init` plus `git remote add`). `gitx.DefaultBranch` then falls back
  to `main`, which may not exist. **Proposed:** outside a workspace, an unset `origin/HEAD` is a usage error naming
  `git remote set-head origin --auto`; cg writes nothing to the user's repo. *Alternative:* ask the remote
  (`git ls-remote --symref origin HEAD`) on every command that needs it (`list` then needs the network).
- **Q3 — landing branch with no `origin`.** Today the literal `main`, which a repo on `master` lacks.
  **Proposed:** the branch checked out in the repo's main worktree when the command runs; a detached main worktree is
  a usage error. *Alternative:* keep `main`.
- **Q4 — `--branch` and the other commands.** `land` refuses any branch without the `session/` prefix
  (`ensureSessionBranch`) and `remove` derives the branch as prefix + slug, so a `--branch` worktree could be neither
  landed nor removed. **Proposed:** outside a workspace, `land` accepts the branch of a linked worktree whose path is
  `<repo>--<slug>`, unless it is the landing branch; `remove <slug>` removes the worktree at `<repo>--<slug>` and the
  branch checked out there, with the same unlanded and dirty refusals; `list` marks a linked worktree at
  `<repo>--<slug>` as a session worktree whatever its branch. *Alternative:* the branch must still start with
  `session/` (`--branch` only replaces the slug part).
- **Q5 — `--repo`.** Decision 4 says "optionally `--repo <path>`". **Proposed:** include it on `create`, `remove`
  and `list`: the deny reason (G2), the start gate (S1) and `/wrap` (D3, C1) can then give one command that works
  from the workspace, which is where the agent usually is. *Alternative:* no flag; the reasons say to `cd` first.
- **Q6 — which git subcommands the prompt watches** ("change the index or branch", decision 3). **Proposed:** `add`,
  `rm`, `mv`, `restore`, `reset`, `commit`, `switch`, `checkout`, `stash`, `rebase`, `merge`, `cherry-pick`,
  `revert`, `pull`, `am`, `apply`, `clean`. Not `push` (the push gate's), not read-only ones or read-only forms of
  these (`stash list`, `stash show`, `apply --check`, `apply --stat`), not `branch` (it changes no checkout's index or
  working tree). *Alternative:* the
  analysis's shorter list (`add`, `commit`, `switch`/`checkout`, `stash`, `rebase`, `merge`, `reset`).
- **Q7 — wiring in existing workspaces** (correction 3). **Proposed:** the Bash half of the prompt runs in the
  existing `cg push-policy gate`, which every workspace already wires to Bash (G1), so existing workspaces get it on
  upgrade with no wiring and each Bash call still starts one cg process; only the `Write|Edit|NotebookEdit` entry
  needs wiring, announced by E1, a general `cg sync` notice for any framework hook wrapper `settings.json` doesn't
  reference, plus the entry in the docs (D4). E1 repeats on every sync while a wrapper stays unwired, also when that
  is deliberate. *Alternatives:* a separate Bash entry for `repo-gate.sh` with `"if": "Bash(git *)"` (needs wiring
  too); docs and the release notes only, no E1.
- **Q8 — the record's key and shape** (decision 7, "name to agree"). **Proposed:** `repoWorktrees`, an array of
  `{"repo": <external repo's common root>, "path": <worktree>, "branch": <branch>}`.
- **Q9 — how `/wrap` reads its own record.** `cg active` always excludes the caller's session, and nothing else
  prints a session's state file. **Proposed:** `cg worktree list --session` (V3). *Alternative:* a flag on
  `cg active` that includes the caller.
- **Q10 — who counts for the warning and the listing** (decision 10). **Proposed:** the `create` warning reads the
  state files of the session repo root's badge root (sessions of the same workspace; others are invisible), with
  `cg active`'s liveness windows, and counts sessions without a project; `cg active --json` keeps listing only
  sessions with a project. *Alternative:* the warning counts only sessions `cg active` lists.
- **Q11 — squash-merged PRs.** After the default `pr` land, a squash merge leaves the branch's commits off the
  landing branch, so an unforced `remove` refuses for good (also true for `pr` workspaces today). **Proposed (the
  owner's amended answer, 2026-12-03):** in scope only in `/wrap`: `/wrap` removes, without asking, an external
  worktree whose tree is clean and whose PR is verified `MERGED` on GitHub, using `--force` only for the squash-merge
  case (C2); in every other case it asks the user (C1, D3). A squash-aware landed check in `cg worktree remove` is
  the follow-up issue #339. This goes beyond decision 9 ("remove only what an unforced `cg worktree remove`
  accepts"), so agreeing it amends decision 9. *Earlier proposal:* `/wrap` offers `--force` for such a worktree and
  runs it only on the user's confirmation. *Alternative:* report and keep, nothing more, as decision 9 says.
- **Q12 — the record when the state file goes.** `cg session release` and the SessionEnd release delete the whole
  state file, so worktrees not cleaned before that are no longer recorded. **Proposed:** unchanged (as for the
  `worktree` key); `/wrap` cleans up before it releases (C1), and D3's listing still finds unrecorded ones in repos
  the session worked in. *Alternative:* keep a state file that still records external worktrees at release.
- **Q13 — one PR or two** (decision 1 left it to the spec). **Proposed:** two. PR 1 is Part 1 (W, L, G, S, E, D):
  it closes the push-policy bypass and adds the prompt, works alone, and touches the worktree commands, the push
  gate and the hooks. PR 2 is Part 2 (R, V, C): session state, `cg active` and `/wrap`, built on PR 1's `--repo` and
  defaults. Each is about one milestone of review. *Alternative:* one PR with both parts.
- **Q14 — another Consigliere workspace as the target.** **Proposed:** it counts as an external repo for the prompt
  (G8) and the record; its own `.cg.json` still sets its worktree defaults (Q1). *Alternative:* the prompt skips
  repos that are workspaces.
- **Q15 — which workspace a hook uses** (the analysis's lookup was the hook `cwd`, else `$CLAUDE_PROJECT_DIR`). With
  the `cwd` first, a session whose `cwd` is inside another workspace takes that one as its own, so G8 never fires
  and L5 reads the wrong policy tables. **Proposed:** `CG_WORKSPACE`, else `$CLAUDE_PROJECT_DIR`'s workspace, else
  the `cwd`'s (Terms), for the repo-gate and the push gate alike; the push gate then reads a workspace's main
  checkout's area files when the `cwd` is one of its session worktrees (same tables once landed). *Alternative:* the
  `cwd` first, and G8 dropped. Either way the change reaches sessions inside a workspace too: a session whose `cwd`
  is inside another workspace B while its own is A today gets B's tables for `git push` and would get A's, so a
  repo declared only in B (or only in A) moves between a decision and silence.
- **Q16 — L5 for `git push`.** Decision 5 is about `land`; reading the policy tables from the session's workspace
  also changes what a `git push` gets when the hook's `cwd` is outside a workspace (L5). **Proposed:** apply it to
  `git push` too: the same bypass (an agent whose `cwd` is in the external repo pushes to its default branch without
  the policy) closes, and the auto-`allow`s it brings are the decisions the area files already make for that repo.
  *Alternative:* only `cg worktree land` reads the session's workspace; `git push` outside one stays silent.

- **Q17 — what "verified `MERGED`" checks** (forced by Q11: removing without asking, with `--force`, discards any
  commit the check misses). **Proposed:** in the worktree, `gh pr view <branch> --json state,headRefOid` reports
  `state` `MERGED` and a `headRefOid` equal to the tip of the branch `cg worktree remove` deletes
  (`git rev-parse refs/heads/<branch>`), and the worktree has that branch checked out (`git symbolic-ref HEAD`), so
  no commit made after the merge is lost. Anything else counts as not verified and `/wrap` asks: `gh` missing or not
  authenticated, no PR for the branch, `OPEN` or `CLOSED`, a different head, or any error. *Alternative:* the state
  alone, as the earlier Q11 text had it.
- **Q18 — which PR carries Q11** (forced by Q11: the removal without asking is new behaviour of `/wrap`).
  **Proposed:** PR 2, in C1 and C2, where the plan already put Q11's offer; until PR 2 merges, D3 offers every
  removal and asks. *Alternative:* PR 1, in D3, for the worktrees D3's listing finds.
- **Q19 — which worktrees C2 covers** (forced by Q11: C1 also takes worktrees from D3's listing that no session
  recorded, and such a worktree may be another live session's, which `cg worktree remove` doesn't detect).
  **Proposed:** C2 covers only the worktrees recorded for this session (`cg worktree list --session`); for one found
  only by D3's listing, `/wrap` asks, as C1 says. *Alternative:* every worktree C1 takes, recorded or not.

## Size

**L**: several milestones across the worktree commands, the push gate, a new hook, session state, `cg active`,
templates and docs, delivered as two PRs (Q13; [plan.md](plan.md)).
