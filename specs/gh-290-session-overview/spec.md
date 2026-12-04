# Spec — one view of which sessions are working, waiting on the user, or done (#290)

Implements the owner's decisions on [analysis.md](analysis.md#open-decisions) (posted on the issue:
https://github.com/mnemcik/consigliere/issues/290#issuecomment-7343444450): decisions 1–3 and 5–7 as proposed;
decision 4: a missing view, not a notification that didn't arrive, so no notification fix. Decision 1's check is
done and confirms the data source (https://github.com/mnemcik/consigliere/issues/290#issuecomment-7384555395).

Size **M** overall: a small core change in this repo (**S**) and a new extension in mnemcik/cg-extensions (**M**),
plus its registry entry. How it is built and in which order: [plan.md](plan.md). Each criterion below is one
observable result and says how it is shown. Q1–Q10 at the end are gaps the decisions don't settle; each has a
proposed answer for the owner's agreement.

Written against `main` at `21ff738` (cg 2.0.0 is the latest release) and mnemcik/cg-extensions `main` at `c13c4f9`.
Claude Code facts: version 2.1.335, `claude agents --help`, https://code.claude.com/docs/en/agent-view,
https://code.claude.com/docs/en/hooks, https://code.claude.com/docs/en/cli-reference (read 2026-12-03).

## Terms

- **Badge:** a session's state file `.claude/session-context/<session-id>.json` under the workspace's badge root
  (`internal/session/context.go`): `area`, `project`, `dirty`, the pause marker, `worktree`.
- **Window:** a badge is within its window when its file was written within `session.activeWindowMin` (clean) or
  `session.dirtyWindowMin` (dirty) of `.cg.json`, as `cg active` uses today (`internal/session/active.go`).
- **Agent session:** one element of the JSON array `claude agents --json --all` prints. Fields used: `sessionId`,
  `kind` (`interactive` / `background`), `status` (`busy` / `waiting` / `idle`, while the process is alive),
  `waitingFor` (only while `status` is `waiting`), `state` (background sessions: `working` / `blocked` / `done` /
  `failed` / `stopped`), `cwd`, and for the row label only `name` and the background short `id`. The documented
  presence rules hold: `sessionId` and `name` only "when set", `id` and `state` for background sessions only. These
  extend the analysis's rabbit-hole list (`sessionId`, `status`, `waitingFor`, `cwd`) by the fields grouping and
  labels need; nothing else is read.
- **The workspace:** the workspace that serves the command, `CG_EXTENSION_WORKSPACE` (docs/extensions.md, "What the
  binary is told"); when that is unset (run through the `$PATH` fallback), the top of the current directory's git
  work tree when it holds a `.cg.json`, else `CG_WORKSPACE` when it is an absolute path to a directory holding a
  `.cg.json`; else the script exits 1 with `cg overview: not in a Consigliere workspace`. The script settles this
  root first and runs both calls from it (B3), so badges and checkouts always come from the same workspace.
- **Workspace checkouts:** the workspace's main checkout and its linked worktrees, as `git worktree list` in the
  workspace prints them.
- **At or under:** a path equals a directory or lies inside it, compared on whole path components after resolving
  symlinks on both sides (`/w/x` is under `/w`; `/w-other` is not).

## Part A — core: `cg active --all` (this repo, decision 5)

- **A1** `cg active` gains a flag `--all` (Q2). With it, every badge in the badge root is listed, including badges
  without a project, the caller's own badge (no session is excluded; `--session-id` has no effect), and badges
  outside their window. Badges that can't be read are skipped, as today. Paused projects without a badge are
  listed as today: only a `live` or `paused` badge counts as covering its project, so a `stale` badge on a paused
  project doesn't hide the project's paused entry.
- **A2** With `--all`, each badge entry's `state` is `paused` under today's rule (the badge carries the pause marker
  and its project has a `resume.md`), else `live` when within its window, else `stale`. A badge without a project
  follows the same window rule (dirty → dirty window). Today's `live` / `paused` rules are unchanged.
- **A3** Every `--json` record, with or without `--all`, gains two keys (Q2): `mtime_rfc3339`, the badge file's (or
  `resume.md`'s) modification time in RFC 3339 with the local offset and seconds (`2026-12-03T17:12:42+01:00`),
  and `worktree`, the badge's `worktree` value as `ReadContext` returns it (OS path form) or `""`. The six existing keys keep their names, order and formats
  (`mtime` stays `2006-01-02 15:04`). A paused entry without a badge has `session_id` and `worktree` `""`.
- **A4** Without `--all`, the default text output, `--slugs` and the set of `--json` records are unchanged: same
  entries, same order, same six values (decision 5: default output unchanged).
- **A5** `--all` with `--slugs` is refused with `--all and --slugs are mutually exclusive`, exit non-zero, nothing
  printed on stdout (`--slugs` means live projects only). `--all` with the default text output prints the same six
  tab-separated columns, an empty project or area as an empty field.
- **A6** Sorting stays project, then state, then session ID; badges without a project (empty project) sort first.
- **A7** The root is resolved as today (`sessionCommandRoots`), so `cg active --all` run with the current directory
  in the workspace, or with `CG_WORKSPACE` naming it or one of its worktrees, reads the badges at the main checkout.
- **A8** Help text (`cg active --help`), `docs/cg-subcommands.md` (the `cg active` row and section) and
  `templates/notes/selecting-next-project.md` (its `cg active` table) say what `--all` lists, the `stale` state and
  the two new keys. Nothing else in the framework changes; `--slugs`, which agents use to skip busy projects, keeps
  its meaning.
- **A9** Works on Linux, macOS and Windows (CI runs the tests on all three).

## Part B — the extension (mnemcik/cg-extensions, decisions 1–3, 7)

### Shape

- **B1** A new extension in its own directory of mnemcik/cg-extensions, name **`session-overview`**, version
  `0.1.0`, manifest `2`, one command **`cg overview`** served by `bin/cg-overview`, a bash script that uses `jq`
  (Q1). It declares `"requires": { "cg": "<the cg release that ships part A>" }` (Q3). It contributes nothing else:
  no hooks, no CLAUDE.md section, no notes; it writes no file.
- **B2** Usage: `cg overview [--everywhere] [--stale] [--watch [SECONDS]]`. Any other argument prints the usage on
  stderr and exits 2. `--help` prints the usage and exits 0.

### Data

- **B3** It runs `cg active --all --json` with the current directory set to the workspace and `CG_WORKSPACE`
  removed from its environment, so cg reads that workspace's badges whatever the caller's `CG_WORKSPACE` says
  (A7), lists the workspace checkouts with `git -C <workspace> worktree list --porcelain`, and runs
  `claude agents --json --all` with the caller's environment. Both run once per draw.
  The script's own git calls (the work-tree top in Terms, the worktree list) run with `GIT_DIR`, `GIT_WORK_TREE`
  and `GIT_COMMON_DIR` unset, as cg clears them for itself.
- **B4** Agent sessions join badges on `sessionId` = `session_id`. An agent session without `sessionId` joins no
  badge; it is kept only by its `cwd` (B5).
- **B5** **Which sessions** (decision 2): an agent session is kept when it joins a badge, or when its `cwd` is at
  or under one of the workspace checkouts. With `--everywhere`, every agent session is kept. Badges are always this
  workspace's. When agent sessions were left out, the last line says how many and names `--everywhere`.

### Groups (who acts next)

- **B6** Each kept agent session goes in exactly one group. For a background session (`kind` `background`) `state`
  decides; for an interactive one, `status` decides:

  | Group | Background `state` | Interactive `status` |
  |---|---|---|
  | **Waiting on you** | `blocked` | `waiting` |
  | **Turn ended** | `done` | `idle` |
  | **Working** | `working` | `busy` |
  | **Ended** | `failed`, `stopped` | (none) |

  An interactive session without a `status` or with a value outside `busy` / `waiting` / `idle`, or a background one
  without a known `state`, goes in **Working** with the detail `status unknown` (Q8).
- **B7** **Claim only:** a badge with state `live` that joins no agent session (the session is gone, isn't a Claude
  Code session, or runs under another config folder, Q6). With `--stale`, badges with state `stale` that join no
  agent session are listed here too, marked `stale`. A `stale` badge that joins an agent session is shown in that
  session's group like any other: the agent's status wins over the badge's age.
- **B8** **Paused:** every `paused` entry of `cg active --all`. When a paused badge also joins an agent session,
  that session is shown in its own group too, marked `paused` (Q7).
- **B9** Groups print in the order of B6–B8 (Waiting on you, Turn ended, Working, Ended, Claim only, Paused); an
  empty group is not printed. When nothing at all is listed, it prints `No sessions.`

### Rows

- **B10** One line per row: the session's `name`, else the first 8 characters of `sessionId`, else the background
  `id`, else the last component of `cwd` (a badge-only row: the first 8 characters of its session ID; a paused entry
  without a badge: its project); the project and area from the `cg active` entry (`no project` when there is no entry
  or the entry has none; for a paused entry without a badge, the area is left out when it is empty), the badge's
  `worktree` when set, else the agent's `cwd`, and the detail: `waitingFor` in **Waiting on you** (none when the agent
  gives none), the entry's age from `mtime_rfc3339` in **Claim only** and **Paused**, `background` for background
  sessions, `stale` / `paused` / `this session` marks where they apply. `this session` marks the row whose session ID
  is the caller's (`CG_SESSION_ID`, else `CLAUDE_CODE_SESSION_ID`).
- **B11** Paths under the user's home directory print with `~`. Nothing is printed that the two sources don't give.
  Control characters in any printed value (`name`, `cwd`, `waitingFor`, badge fields) are replaced with `?`, so
  no source can send terminal escape sequences.

### Stale, not zero

- **B12** When the agent status can't be read (`claude` not on `PATH`, the call fails or times out after 10 s, or
  its output isn't a JSON array), the first line is `agent status unavailable: <reason>`, and the badges that
  **Claim only** would list (`live`, and `stale` with `--stale`) are listed in one group **Agent status unknown**
  with their project, worktree, state and age instead. `paused` entries print in **Paused** only, as usual. Exit 0.
- **B13** When `cg active --all --json` fails, it exits 1. When cg's stderr contains `unknown flag: --all` (cobra's
  text; checked with cg 2.0.0, which prints `Error: unknown flag: --all`; an older cg
  run through the `$PATH` fallback, where dispatch's `requires.cg` check doesn't apply), it prints
  `cg overview needs cg <version> or later (cg active --all)` on stderr; on any other failure (not in a
  workspace, an unreadable `.cg.json`) it passes cg's own stderr through.

### Watch

- **B14** `--watch [SECONDS]` redraws the whole list every SECONDS (default 5). The next argument is taken as
  SECONDS only when it is all digits (`--watch --stale` uses the default); a number outside 2–3600 exits 2. It
  starts each draw with a clear screen and runs until interrupted; Ctrl-C exits 0 without a stack of partial output.
- **B15** In watch mode a row in **Waiting on you** shows `waiting <duration>` counted from the first draw in which
  that session was waiting; the count restarts when it leaves the group. The "first seen waiting" record is keyed
  on the session's `sessionId`, else its background `id`; a session with neither shows no waiting duration. A
  one-shot run shows no waiting duration (the agent gives no start time for it).
- **B16** A draw that fails (B12, B13) shows its message and the next draw tries again; watch mode doesn't exit on it.

### Documentation and platforms

- **B17** `README.md` (in the repo's extension README shape: problem, mechanism, contributions, usage, requirements,
  tests), `CHANGELOG.md`, and a row in the repo's README table. Requirements: macOS or Linux, not Windows until
  consigliere#239 is fixed (decision 7); `bash`, `jq`, `git`; Claude Code with `claude agents --json` (checked with
  2.1.335); cg at the `requires.cg` version. The README also says what the overview can't see (Q5, Q6, Q9).
- **B18** The script runs on bash 3.2 (macOS's `/bin/bash`, used by the repo's macOS CI jobs): no associative
  arrays, no `timeout` command (B12's limit is a background job and `kill`). `tests/run.sh` runs `cg-overview` against fake `claude` and `cg` executables on `PATH` that print fixture
  JSON, and a CI job in `.github/workflows/validate.yml` runs it, like the other extensions' test jobs.

## Part C — registry (mnemcik/cg-extensions-registry)

- **C1** An entry `session-overview` for the new extension in `index.json`, added after the extension merges, at
  that commit, validated by the registry's CI.

## Acceptance criteria

Core (shown by Go tests in this repo, run by `make check` and CI on Linux, macOS, Windows):

1. With badges for: a project within its window, a project outside it, no project within its window, no project
   outside it, the caller's session, a paused project's marked badge, and one paused project without a badge,
   `cg active --all --json` lists all seven with states `live`, `stale`, `live`, `stale`, `live`, `paused`, `paused`
   (A1, A2). A `stale` badge without the pause marker on a project that has a `resume.md` and no other badge is
   listed as `stale` and the project still has its `paused` entry (A1).
2. The same badges without `--all` give exactly today's records and order, each with the two added keys; the text
   output and `--slugs` are byte-for-byte today's (A3, A4). Today's `cg active` tests pass unchanged apart from the
   added keys.
3. `mtime_rfc3339` parses as RFC 3339 and equals the file's modification time to the second; `worktree` equals the
   badge's value, `""` when absent (A3).
4. `cg active --all --slugs` exits non-zero with the refusal on stderr and nothing on stdout (A5).
5. A dirty badge without a project outside the clean window but within the dirty one is `live` (A2).
6. `--all` run from a linked worktree, and with `CG_WORKSPACE` naming one, lists the main checkout's badges (A7).
7. `cg active --help`, `docs/cg-subcommands.md` and `templates/notes/selecting-next-project.md` describe `--all`,
   `stale` and the new keys (A8; checked in review).

Extension (shown by `tests/run.sh` with fixtures, in cg-extensions CI):

8. Fixture with one interactive session per `status` (`waiting` with each documented `waitingFor`, `idle`, `busy`)
   and one background session per `state` lists each in the group of B6, in the order of B9 (B6, B9).
9. A background session with `state: working` and `status: idle` is in **Working**; one with `state: blocked` and no
   `status` is in **Waiting on you** without a reason; an interactive session with a `status` outside `busy` /
   `waiting` / `idle` is in **Working** with `status unknown` (B6).
10. A badge with no agent session is in **Claim only** when `live`, absent when `stale`, present and marked `stale`
    with `--stale`; a `stale` badge joined to a `busy` session is in **Working** (B7).
11. A paused entry is in **Paused**; a paused badge joined to an `idle` session also shows in **Turn ended** marked
    `paused` (B8); a paused entry without a badge is labelled with its project, and its empty area is left out (B10).
12. An agent session whose `cwd` is a workspace linked worktree, or a subdirectory of the main checkout, is kept; one
    in a sibling directory whose name starts with the workspace's (`<root>-other`), or another repo, is left out and
    counted in the last line; with `--everywhere` it is listed (B5). A background session without `sessionId` or
    `name` is labelled by its `id` and joins no badge (B4, B10).
13. With `claude` missing, failing, or printing non-JSON, the first line is `agent status unavailable: …`, badges
    are in **Agent status unknown**, exit 0 (B12). With the fake cg printing `Error: unknown flag: --all` followed by usage lines on stderr, exit 1 with
    the B13 message; with it failing otherwise, exit 1 with its own stderr.
14. `--watch 2` with a fixture that turns a session from `busy` to `waiting` shows `waiting 0s`-style durations that
    grow on later draws and restart when it leaves the group (B14, B15); `--watch 1` exits 2; `--watch --stale`
    uses the default interval; a waiting session with neither `sessionId` nor `id` shows no waiting duration on any
    draw (B15). A `name` holding an escape sequence prints with `?` in its place (B11).
15. The caller's session row is marked `this session` (B10); unknown arguments exit 2 (B2). Run with no
    `CG_EXTENSION_WORKSPACE`, from inside workspace X while `CG_WORKSPACE` names workspace W, the fake cg is called
    from X without `CG_WORKSPACE` and `git worktree list` runs in X; from a directory in no workspace with no
    usable `CG_WORKSPACE`, exit 1 with the Terms message; from a directory in no workspace with `CG_WORKSPACE`
    naming W, both run in W (Terms, B3).
16. The manifest validates against the registry schema in cg-extensions CI, declares exactly one command
    `overview` and `requires.cg` (B1).

Live (shown once, by the implementing session, on a private tmux socket as in decision 1's check, recorded on the
PR): a scratch session with an open permission dialog appears in **Waiting on you** with `permission prompt`, and in
**Turn ended** once answered and finished.

## Out of scope

- "Ready for review" (open PRs, CI, review threads): joins later from `pr-workflow` (decision 2).
- A "who acts next" field for todos: its own issue (decision 2; plan step 0).
- Notifications or any push mechanism (decision 4).
- Hook-recorded state in the badge (the runner-up; decision 1's check made it unnecessary).
- Changing `cg active`'s liveness rules or default output (#232 stays open); sessions that never claim a project
  in cg itself (#204).
- A TUI, a `--json` output of the overview, or mapping a directory to a project for sessions without a badge.
- Windows (decision 7) and agents other than Claude Code.
- Moving the command into #266's extension: done there if that extension is built (decision 3).

## Questions for the owner (gaps, each with a proposed answer)

- **Q1 — Name.** The extension is `session-overview` and its command `cg overview`. `overview` is a vendor-neutral
  subject namespace (docs/extensions.md, "Naming"), not a built-in, unused by any extension, so a later adapter for
  another agent or the `pr-workflow` join can add to the same screen. `cg sessions` was weighed and rejected: one
  letter from the built-in `cg session`. **Proposed: as written.**
- **Q2 — Core flag and keys.** The flag is `--all` (A1), and the two keys are added to every `--json` record, not
  only with `--all` (A3): additive keys don't break a reader that picks fields by name, and one record shape is
  simpler. `mtime` keeps its format. This reads decision 5's "default output unchanged" as the text output,
  `--slugs` and the set of records; if it is meant to cover the JSON shape too, the keys appear only with `--all`.
  **Proposed: as written.**
- **Q3 — `requires.cg` and order.** Part A ships in the next cg release after its PR merges (a `feat`, so
  expected `2.1.0`; release-please decides). The extension's PR opens only after that release exists and sets
  `requires.cg` to it; its tests don't need the release (fakes). **Proposed: as written; the release follows the
  usual release flow, on the owner's go.**
- **Q4 — User-opened dialogs.** The check showed a dialog the user opened (`/model`) as `waiting` / `dialog open`.
  It is listed in **Waiting on you** with its reason, like any other dialog: the user is the one who closes it.
  **Proposed: accept; no special case.**
- **Q5 — Background shells.** The check showed `busy` after the turn ended while a background shell kept running,
  so such a session is in **Working** until the shell finishes. **Proposed: accept as Claude Code's meaning of
  `busy`; the README says so.**
- **Q6 — Config folders.** `claude agents` lists only the sessions of the caller's Claude Code config folder
  (`CLAUDE_CONFIG_DIR`; checked: a different folder listed none). Sessions started with another folder (the `tmux`
  extension passes each terminal's own) show as **Claim only** when they have a badge, and not at all otherwise.
  **Proposed: accept; the README says to run `cg overview` with the same `CLAUDE_CONFIG_DIR` as the sessions; no
  merging across folders.**
- **Q7 — Paused badge with a live session.** B8: listed in **Paused** and, marked `paused`, in the session's own
  group. **Proposed: as written.**
- **Q8 — Unknown status values.** A value outside the documented sets, or a missing `status` on an interactive
  session, goes in **Working** with `status unknown`, never in **Turn ended** (it must not look idle). **Proposed:
  as written; no minimum Claude Code version check, since the minimum version with these fields isn't documented.**
- **Q9 — Trust prompt.** A session stopped at Claude Code's folder trust prompt isn't listed by `claude agents` at
  all (check), and has no badge yet, so the overview can't show it. **Proposed: accept; the README says so.
  Sessions in a workspace already trusted don't get the prompt.**
- **Q10 — The cg-extensions item folder.** cg-extensions' Author rules want the item's folder
  (`specs/<tracker>-<id>-<slug>/`) committed with the change and an agreement naming it. The extension PR carries
  `specs/consigliere-290-session-overview/` with byte-identical copies of this folder's `analysis.md`, `spec.md`
  and `plan.md` (same blob SHAs, so the agreement on #290 names them both), and the PR description links the
  agreement comment. The agreement on #290 names this repo's spec commit and both folders. Any later edit to
  `spec.md` or `plan.md` (including a new `## Review` entry) means re-copying and a new agreement.
  **Proposed: as written; the agreement on #290 covers all three PRs.**

## Review

**Review 1** — `spec.md` @ 4874c70, `plan.md` @ 8dac6f6 (commit bf140c4) · 2026-12-03
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules, fidelity
  to decisions, testability, public repo)
- Findings: 0 blocker, 5 should-fix, 3 nit → fixed: `sessionId` / `name` only when set (B4, B10, Terms); a `stale`
  badge must not hide a paused project (A1, criterion 1); bash 3.2 and no `timeout` on the macOS CI runners (B18,
  plan); B13 blamed an old cg for every failure; cg-extensions' item-folder rule (Q10, plan). Nits fixed: Q2 names
  its reading of "default output unchanged"; field list vs the analysis's rabbit holes; control characters (B11).
  Owner's: none beyond Q2, Q10. Rejected: none. Dropped in validation: none
- Builder questions: 5 answered (B12's badge set; the `$PATH`-fallback workspace; `--watch` parsing; unreadable
  badges; `worktree` path form), 0 owner's
- Verified true: `cg active` keys, formats, filters and sort; session ID order; badge `worktree`; manifest,
  `requires.cg`, naming and built-in rules; `$PATH` fallback env; cg-extensions CI checks; agent-view fields and
  values; decisions 1–7 traced; no private details
- Not verified: the registry schema; Claude Code behaviour beyond the check comment

**Review 2** — `spec.md` @ a6938a6, `plan.md` @ 80cd48b (commit 256ca7a), delta from round 1 · 2026-12-03
- Reviewers: doc-reviewer (same lenses, delta scope, regression check of round 1)
- Findings: 0 blocker, 1 should-fix, 2 nit → fixed: B13's old-cg text named (`unknown flag: --all`, checked
  against cg 2.0.0) and the criterion-13 fake prints it; nits: the `$PATH`-fallback workspace (Terms); Q10 says
  what the agreement names and that a later edit needs re-copying. Owner's: none. Rejected: none. Dropped: none
- Regression check: all round-1 findings and nits resolved; builder questions answered
- Verified true: macOS CI bash 3.2; cg-extensions item-folder rule; agent-view presence rules; the copies' links are
  relative within the folder

**Review 3** — `spec.md` @ 43c4362 (commit a2bfc19), delta from round 2 · 2026-12-03
- Reviewers: doc-reviewer (delta scope, regression check of round 2)
- Findings: 0 blocker, 1 should-fix, 1 nit → fixed: in the `$PATH` fallback cg's own root rule could read another
  workspace's badges than the checkouts git lists, and Terms contradicted B3 (now one root settled by the script,
  cg run there without `CG_WORKSPACE`, criterion 15); nit: the criterion-13 fake prints usage lines after the error.
  Owner's: none. Rejected: none. Dropped: none
- Regression check: round-2 B13 text and Q10 resolved

**Review 4** — `spec.md` @ 7df6c45, `plan.md` @ 3b05667 (commit c354d79), delta from round 3 · 2026-12-03 — **clean**
- Reviewers: doc-reviewer (delta scope, regression check of round 3)
- Findings: 0 blocker, 0 should-fix, 2 nit → fixed after the round (text only, no re-review): the script's git
  calls unset `GIT_DIR` / `GIT_WORK_TREE` / `GIT_COMMON_DIR` (B3); criterion 15 covers `CG_WORKSPACE` used from
  outside any workspace
- Regression check: round-3 findings resolved
- Verified true: cg run from the settled root without `CG_WORKSPACE` reads that workspace's badges, also from a
  linked worktree (`sessionCommandsRoot`, `rootsOf`); a `$PATH` fallback program gets no `CG_EXTENSION_WORKSPACE`
- Not verified: `gitx.CommonRootClean` itself; a `.cg.json` of another tool (the script checks presence only)
