# Spec — badge area and project values: a name rule on write, neutralised output and guarded paths on read (#343)

Implements the owner's agreement on the analysis
([issue comment](https://github.com/mnemcik/consigliere/issues/343#issuecomment-7445268579)): decisions 1–8 of
[analysis.md](analysis.md#open-decisions) as proposed (option A), decision 1 lower case only, so the write rule is a
breaking change (decision 6), delivered in two PRs (decision 7). Each scenario below is one behaviour and maps to at
least one test; [plan.md](plan.md) says how it is delivered. Q1–Q5 at the end are gaps the decisions don't settle,
each with a proposed answer for the owner's agreement; nothing that depends on a question is decided until the owner
answers it.

Written against `main` at `77090ab` (#359 merged after the analysis's base `93f8c21`). The code references of the
analysis still hold for `cmd/session.go`, `internal/session/lifecycle.go`, `end.go`, `gate.go` and `statusline.go`;
#359 adds two places that print badge values (below).

## Changes since the analysis

1. **`cg worktree create` prints another session's project.** Its warning about another live session holding a
   worktree of the same repository names that session's badge project (`cmd/worktree.go:259-265`). It is a place
   where cg prints a badge value to a terminal, so the output helper covers it (O6).
2. **`repoWorktrees` in the badge.** #359 records `{repo, path, branch}` per external worktree in the badge
   (`internal/session/context.go:52-59`); `cg worktree list --session` prints them as a table
   (`cmd/worktree.go:615-621`) and the warning above prints the paths. These are not area or project values, so the
   agreement doesn't name them: Q2.
3. `cg active --json` gained `repo_worktrees` (`cmd/active.go:115-116`); `--json` stays unchanged here (O4).

## Terms

- **Name** (the write rule, decision 1): a string that matches `^[a-z0-9][a-z0-9._-]*$`, does not end in `.`, is
  at most 64 bytes long, and is not a **device name**.
- **Device name:** case-insensitively, `con`, `prn`, `aux`, `nul`, `com1`–`com9`, `com¹`, `com²`, `com³`,
  `lpt1`–`lpt9`, `lpt¹`, `lpt²`, `lpt³`, compared with the part of the value before its first `.`, trailing spaces
  removed, so `nul.txt`, `con.tar.gz`, `con ` and `con .md` all count: the list
  of Windows reserved names (https://learn.microsoft.com/en-us/windows/win32/fileio/naming-a-file, "Naming
  conventions", read 2026-12-06; page metadata updated 2025-04-11). The page lists the names and the extension
  form; removing trailing spaces is Win32 path normalisation, which the page doesn't state (it says not to end a
  name with a space or a period), so the test is stricter than the page, which is safe for a guard. The name rule
  can only meet the ASCII ones; the path-safety test checks all of them.
- **Area list** (decision 2): the `area` value as one or more names joined by `,` with nothing else between them
  (`platform`, `platform,billing`).
- **Path-safe** (decision 5, part 3 of the recommendation): a value that is one path component on the running
  platform: non-empty, no `/`, not `.` or `..`, no control character (C0, DEL or C1 code point; not the rest of
  O1's set, so a real folder whose name holds an invisible or bidi character keeps working); on Windows also no `\`
  and no `:`, and not a device name. Upper case, underscores, spaces and other characters a folder name can hold
  pass. Noted limit (analysis, part 3): on Windows a value ending in `.` or a space resolves to the folder without
  it, which only ever names another folder inside `projects/` or `areas/`.
- **Neutralise** (decision 4): replace each character of O1's set with `?`.
- **Workspace checkouts:** `session.Checkouts(wsRoot)`, the workspace as checked out in each worktree of its
  repository, the caller's own first, as `FindResume` uses today (`internal/session/lifecycle.go:43`).

## Part A — read side (PR 1)

### Output (decisions 4, 5)

- **O1** One exported function in `internal/session` neutralises a string: it replaces C0 (U+0000–U+001F), DEL
  (U+007F), C1 (U+0080–U+009F), and the invisible and formatting characters of the session-overview extension's B11
  list (`INVISIBLE` in `session-overview/bin/cg-overview` at cg-extensions `1fe901a`: U+00AD, U+034F, U+061C,
  U+115F, U+1160, U+17B4, U+17B5, U+180E, U+200B, U+200E, U+200F, U+2028–U+202E, U+2060–U+206F, U+3164, U+FEFF,
  U+FFA0, U+FFF0–U+FFFB, U+13430–U+1343F, U+1BCA0–U+1BCA3, U+1D173–U+1D17A, U+E0000–U+E00FF, U+E01F0–U+E0FFF) with
  `?`, one `?` per character. ZWJ, ZWNJ and the variation selectors are kept, as in the extension. Invalid UTF-8:
  Q1. A string with none of them is returned unchanged.
- **O2** WHEN a badge's area or project holds a character of O1's set THEN `cg active` (default and `--all`) prints
  one line for that badge, with six tab-separated fields as today, each such character replaced with `?`.
- **O3** WHEN such a badge is live THEN `cg active --slugs` prints its project on one line, neutralised. Two
  projects that differ only in replaced characters print as two lines (the check for duplicates compares the stored
  values, as today).
- **O4** `cg active --json` prints the stored values as today (JSON-escaped), unchanged.
- **O5** WHEN the status line renders a badge THEN the area and project are neutralised before they are put into
  `badgeFormat`; the badge prints on one line. The user's `badgeFormat` and `statuslineUpstream` output are not
  changed (configuration, not badge values).
- **O6** `set-context`'s confirmation line (`Session badge set: [<area>/<project>] …`), its paused-project notice
  (`Project <project> is paused …`) and `cg worktree create`'s warning about another live session (`(project
  <project>)`) print the values neutralised.
- **O7** WHEN a `projects/<dir>/resume.md` exists whose directory name holds a character of O1's set THEN `cg
  active` (its paused entry, text and `--slugs`) and the session-start gate's paused notice print the name
  neutralised; how the gate prints the path that contains it: Q3.
- **O8** Values without any character of O1's set print exactly as today everywhere above.

### Paths (decision 5)

- **P1** `ResumeFile`'s callers build a path from a project only when it is path-safe: `findResume` returns no
  resume for a project that isn't, without calling `os.Stat`. So `cg active`, `IsPaused`, `HandOver`, `FindResume`
  and `cg session end` treat such a project as not paused. (`ResumeFile` itself stays a pure join; the guard is in
  `findResume`, where every lookup goes through.)
- **P2** WHEN a badge's project isn't path-safe (`../x`, `a/b`, `..`) THEN `cg active` lists the badge (live or
  stale by its window, never paused) and no file outside `projects/` is stat'ed or read; tested with such a file
  present at the escaped location.
- **P3** WHEN a badge whose project isn't path-safe carries the pause marker and is clean THEN `cg session end`
  builds no path from it and releases it, as for a project that isn't paused.
- **P4** The status line reads `projects/<project>/README.md` only for a path-safe project, and
  `areas/<area>.md` only for a path-safe area (a comma-joined area is path-safe and keeps finding no file, as
  today); otherwise it goes to the next colour source (project, then area, then the hash colour of the stored
  value).
- **P5** WHEN a badge's project is path-safe but not a name (`MyProject`, with `projects/MyProject/resume.md` and a
  `**Color:**` in `projects/MyProject/README.md`) THEN `cg active`, `cg session end`, `set-context`'s hand-over and
  the status line treat it exactly as today (paused, kept, coloured from its README).
- **P6** WHEN, on Windows, a badge's area or project is a device name (`con`, `NUL.txt`, `con `, `con .md`) THEN no path is built from
  it (the status line doesn't open `areas/con.md`); on Linux and macOS such a value is path-safe.
- **P7** No badge is rewritten, hidden or deleted because of its values; pruning and `release` are unchanged.

## Part B — write side (PR 2)

### The name rule (decisions 1, 2, 6)

- **N1** `session.WriteContext` refuses a claim whose project isn't a name, or whose area isn't an area list,
  before it creates the directory or takes the lock; nothing is written. The error names the field and the rule.
  It accepts the joined form only (`a,b`; `a, b` is refused).
- **N2** `set-context` trims leading and trailing white space (`strings.TrimSpace`, as today) from `--project` and
  from each `,`-separated element of `--area`, joins the elements with `,`, checks the rule itself right after the
  existing flag checks (before the workspace lookup and the `--worktree` check, so a rule error names the flag and
  wins over later errors), and passes them to `WriteContext`, which checks again (N1). WHEN `--area 'a, b'` THEN the badge holds `a,b`.
- **N3** WHEN `--project` or an `--area` element holds a control character, `/`, `\`, an inner space, an upper-case
  letter, starts with `.`, `_` or `-`, ends with `.`, is a device name (`nul`, `com1`, `con.txt`), or is longer than
  64 bytes, or an element is empty (`a,,b`, `a,`, `,a`) THEN `set-context` exits non-zero on every platform, the
  error names the flag (`--project` or `--area`), the offending value neutralised, and the rule, and the badge file
  is unchanged (or not created); a `--worktree` given with it is not recorded either (today's order: validate, then
  claim, then worktree).
- **N4** WHEN `set-context --area platform --project api-gateway` runs in a workspace that has both THEN it exits 0,
  the badge holds both values and nothing is printed to stderr (the existing hand-over and resume notice
  unchanged).
- **N5** The session ID rule, `--worktree` alone, `pause`, `release`, `mark-dirty` and the other writers that keep
  fields they don't own are unchanged.

### Existence (decision 3)

- **X1** After the rule passes, `set-context` checks each name: the project exists when a directory entry spelled
  exactly `<project>` is in `projects/` of any workspace checkout and is a directory (following a link); an area
  element exists when an entry spelled exactly `<area>.md` is in `areas/` of any workspace checkout and is a file
  (following a link). Entries are listed and compared byte for byte, not stat'ed by name, so a differently cased
  entry doesn't count on case-insensitive file systems.
- **X2** WHEN a name doesn't exist THEN `set-context` prints one warning per missing name to stderr
  (`warning: no project folder projects/<project> in any checkout of the workspace` / `warning: no area file
  areas/<area>.md …`), writes the badge and exits 0; the same on Linux, macOS and Windows, including when only a
  differently cased entry exists.
- **X3** WHEN the project's folder exists only in another worktree of the workspace THEN there is no warning. When
  listing the worktrees times out (400 ms, `resumeLookupTimeout`), only the caller's checkout is checked, so a false
  warning can follow (documented limit).
- **X4** A missing or unreadable `projects/` or `areas/` directory in a checkout counts as "no entry there"; it is
  never an error. `WriteContext` does no existence check (callers other than `set-context` get the rule only).

## Docs (both PRs, each for its part)

- **D1** `docs/cg-subcommands.md`, "Session badge file": PR 1 says readers neutralise the values on output (not
  in `--json`) and build paths only from path-safe values; PR 2 states the name rule, the area list form, the
  existence warning, and that badges written before stay readable.
- **D2** `set-context --help` (PR 2): the rule, the list form for `--area`, the warning; the flag help says "area
  slug(s), comma-separated" and "project slug". The `cg active` help (PR 1) says text output replaces control
  characters with `?`.
- **D3** Doc-sync within the agreement (PR 2): the gate's set-context block (`internal/session/gate.go:36-39`) shows
  `--area <area-slug>[,<area-slug>…]`; template text that shows `set-context` with one area stays valid and is not
  changed.

## Technical

- **T1** One exported name rule (`ValidName`, and `ValidAreaList` for the joined form), one path-safety test and
  O1's helper, in `internal/session`, each a pure string function with table tests run on all three platforms;
  the path-safety test takes the platform as a parameter internally (the exported form passes `isWindows`), so the
  Windows and the other rules are both tested on every runner.
- **T2** `--json` output and the badge file format are unchanged; no badge is rewritten.
- **T3** PR 1 meets O1–O8 and P1–P7 and changes nothing for any value `set-context` accepts today that has no
  character of O1's set and is path-safe; PR 2 meets N1–N5 and X1–X4.
- **T4** Tests for every scenario; guard tests (P1–P3, P6, N1, N3) also get a mutation check (remove the guard, see
  the test fail, restore). Existing tests that claim non-name values (upper case, spaces) are changed in PR 2 to
  names, or kept as P5 read-side fixtures written to the file directly.

## For the bug

- **Current:** any non-empty string is stored; readers print it raw and build paths from it.
- **Expected:** `set-context` refuses non-names and warns on unknown names; readers never send a character of O1's
  set to the terminal and never build a path from a value that isn't path-safe.
- **Unchanged:** every badge whose values are names renders and lists exactly as today (text, `--slugs`, `--json`,
  status line, colours); comma-joined areas; the badge file format; the pause hand-over and `cg session end` for
  valid badges; `--worktree` and the session ID rule.

## Questions for the owner

Each has a proposed answer; agreeing the spec agrees them unless the owner says otherwise.

- **Q1 Invalid UTF-8.** A badge written by another tool can hold bytes that aren't UTF-8; a lone `0x9B` is the
  8-bit CSI that some terminals act on. **Proposed:** O1 replaces each invalid byte with `?` too (Go's range over a
  string yields U+FFFD for it, so the helper replaces that case explicitly; a real U+FFFD in valid text is kept).
- **Q2 `repoWorktrees` values.** `cg worktree list --session` and `cg worktree create`'s warning print `repo`,
  `path` and `branch` from the badge raw; the agreement covers area and project only. **Proposed:** neutralise them
  too in PR 1 (same helper, the same file, two call sites), listed in the PR description; `--json` unchanged. The
  alternative is a follow-up issue.
- **Q3 The gate's paused notice prints a path.** It prints `<project>: <path to resume.md>`; the path contains the
  directory name. **Proposed:** neutralise the whole line (name and path); for such a folder the printed path then
  doesn't name the file exactly, which is acceptable because the folder can't be claimed under PR 2's rule anyway.
  The same for `set-context`'s resume notice, which only ever prints paths of path-safe projects (P1).
- **Q4 Length unit.** **Proposed:** 64 bytes (the rule is ASCII, so bytes and characters agree), per name, so an
  area list of several names can be longer than 64.
- **Q5 PR 2's title and release.** **Proposed:** `fix!: cg session set-context accepts only names for --area and
  --project` with a `BREAKING CHANGE:` footer naming who is affected (a workspace whose project or area names aren't
  lower-case slugs can't claim them until renamed). Once PR 2 is on `main`, release-please makes the next release
  major, so "released when the owner chooses" (decision 6) means PR 2 **merges** when the owner chooses: when it is
  otherwise ready, the maintainer side does not merge it on its own authority: it asks the owner on the PR (with
  the `needs-owner` label the intake uses for questions to the owner) and merges only after the owner says go. PR 1 is
  `fix: neutralise badge values on output and build paths only from path-safe ones`.

## Review

**Review 1** — `spec.md` @ content hash `6019455`, `plan.md` @ `c8199cb` (uncommitted; base `e82a38e`) · 2026-12-06
- Reviewers: doc-reviewer (builder check, claim check, faithfulness to the agreement, criteria, hidden constraints, governing rules)
- Findings: 0 blocker, 3 should-fix, 3 nit → fixed: path-safety used all of O1's set instead of control characters only (decision 5); the Windows device test missed trailing spaces (`con `, `con .md`); N2's trimming now `strings.TrimSpace` as today; nits: plan table split of T1/T3 per PR, why PR 1 says `Part of #343`, PR 2's merge timing and D3 in its Impact on workspaces; owner's: none; rejected: none; dropped in validation: none
- Builder questions: 5 → answered in the text (1–3 by the fixes; where `set-context` checks the rule, N2, my call; PR 2's merge timing, Q5)
- Verified true: O1's list matches the extension's `INVISIBLE` byte for byte; the device-name list; every cited `file:line`; `findResume` is the only builder of `ResumeFile` paths from a project; `resolveColor` the status line's only path builder; no private data
- Not verified: Windows behaviour (documented, not reproduced); test callers of `WriteContext` (sized in the plan, T4)

**Review 2** (delta) — `spec.md` @ `8e4136a`, `plan.md` @ `8396fd7` (uncommitted; base `e82a38e`) · 2026-12-06 · **clean**
- Reviewers: doc-reviewer (same lenses, delta scope plus regression check of round 1)
- Findings: 0 blocker, 0 should-fix, 2 nit → fixed: the trailing-space rule is labelled as path normalisation the cited page doesn't state; Q5 says in plain words that PR 2 isn't merged without the owner's go; owner's: none; rejected: none
- Verified true: all round-1 findings resolved; `set-context`'s current order (`cmd/session.go:487-553`); CONTRIBUTING's `Fixes #NNN` and bump rules
- Not verified: Windows 11's handling of reserved names with extensions (the stricter rule is safe either way)
