---
title: "Analysis — badge area and project values aren't checked on write or on read (#343)"
created: 2026-12-05
item: "https://github.com/mnemcik/consigliere/issues/343"
depth: full
change_size: M
verdict: needs clarification
decided: 2026-12-05
---

# Analysis — badge area and project values aren't checked on write or on read (#343)

- **Item:** https://github.com/mnemcik/consigliere/issues/343 (triaged Bug / Medium / M)
- **Evidence base:** `origin/main` at `93f8c21` (release 2.4.0); mnemcik/cg-extensions `main` at `1fe901a`
  (2026-12-04); a `cg` built from `93f8c21` for the reproduction below.
- **Status:** analysis only, nothing implemented. Decisions are the owner's.

## Question

`cg session set-context --area <a> --project <p>` stores both values in the session's badge file after only a
non-empty check, and every reader (`cg active` in all its modes, the status line) prints them as read. A value with
control characters reaches the terminal of whoever runs `cg active` or sees the status line; a misspelled or
invented name is accepted silently; and a badge written without `set-context` (another tool, an older cg, a hand
edit) meets no rule at all. It affects every user of the status line and of `cg active`, and the scripts and agents
that consume `cg active --slugs`.

This is a **how** item: the owner already ruled that the cause is to be fixed here, for both the default and the
`--all` output (https://github.com/mnemcik/consigliere/pull/341#issuecomment-7391274470).

## Current state (evidence)

### The write side

- `runSessionSetContext` trims the two values and refuses only empty ones (`cmd/session.go:490-500`), then writes
  them unchanged (`cmd/session.go:549`) through `session.WriteContext`, which copies them into the file's map
  (`internal/session/context.go:107-134`, `:123-124`). The flags are documented as "area slug" and "project slug"
  (`cmd/session.go:374-375`), and the badge format doc calls them slugs (`docs/cg-subcommands.md:465-466`), but nothing
  enforces it. The session ID next to them *is* checked against `[A-Za-z0-9_-]+`
  (`internal/session/context.go:94-100`).
- The confirmation line echoes both values raw (`cmd/session.go:556-557`).
- The project value also builds paths: the paused lookup stats `<checkout>/projects/<project>/resume.md` in every
  worktree (`internal/session/lifecycle.go:19-21`, `:110-125`), called from `HandOver` and `FindResume`
  (`cmd/session.go:558-569`), and `printResumeNotice` prints any file it finds with a `git rm -f` instruction for the
  agent (`cmd/session.go:595-629`).

### Other writers

- The badge is a plain JSON file under `.claude/session-context/` (`docs/cg-subcommands.md:437-444`); cg's other
  writers (`mark-dirty`, `pause`, `--worktree`) keep fields they don't own (`internal/session/context.go:102-106`,
  `docs/cg-subcommands.md:496`), so a value written by anything else survives every cg write until the next
  `set-context`.
- Earlier cg releases wrote the same two keys with no stricter check: `git log -L` on the check shows it was added in
  `cc8b04b` (2026-09-25) and has only ever tested for empty values; before that commit there was no check at all —
  *assumption (high)*: badges on disk today may hold any string, empty ones included.

### The readers

| Reader | What it does with `area` / `project` | Evidence |
|---|---|---|
| `cg active` (text) | prints both raw in a tab-separated line | `cmd/active.go:134-138` |
| `cg active --slugs` | prints each live project raw, one per line | `cmd/active.go:127-133` |
| `cg active --json` | JSON-encodes both (control characters escaped by `encoding/json`) | `cmd/active.go:103-125` |
| `cg active` (all modes) | builds `projects/<project>/resume.md` paths for the paused check | `internal/session/active.go:91-102` |
| status line | substitutes both raw into `badgeFormat`, inside its own colour escape | `internal/session/statusline.go:114-128` |
| status line | reads `projects/<project>/README.md` and `areas/<area>.md` for the colour | `internal/session/statusline.go:144-162` |
| `cg session end` (SessionEnd hook) | for a badge with the pause marker, builds `projects/<project>/resume.md` paths | `internal/session/end.go:28-37` |
| `holdsClaim`, `HandOver` | compare for emptiness or equality only (`HandOver`'s own paused check builds the path, above) | `cmd/session.go:829-835`, `internal/session/lifecycle.go:220-241` |

`cg active` and the session-start gate also print project names taken from directory names (`projects/*/resume.md`;
`internal/session/lifecycle.go:149-175`, `internal/session/active.go:136-145`, `internal/session/gate.go:187-197`), so
not every printed project name comes from a badge.

### Reproduction (cg built from `93f8c21`, a scratch workspace)

- `cg session set-context --session-id s1 --area $'x\e[31mRED' --project $'p\tq\nfake-line'` exits 0 and stores
  both values (the file holds `"x\u001b[31mRED"` and `"p\tq\nfake-line"`); the confirmation line itself emits the
  escape sequence and the newline.
- `cg active --all` prints `p\tq\nfake-line\tx\e[31mRED\t…`: the tab adds a column, the newline starts a second
  line, and the escape sequence reaches the terminal.
- `cg active --slugs` prints `p`, a tab, `q`, then `fake-line` on a line of its own: a consumer reading one slug per
  line (the framework's project-selection note skips projects listed there,
  `templates/notes/selecting-next-project.md:17`) sees a project named `fake-line`.
- `echo '{"session_id":"s1"}' | cg session statusline` prints the escape sequence and the newline inside the badge.
- `cg session set-context --session-id s2 --area a --project ../../x` exits 0 and `cg active --slugs` lists
  `../../x`; the paused lookup for it stats `<checkout>/projects/../../x/resume.md`, outside `projects/`.

### What values are in use

- The framework lets an item carry **one or more** areas (`templates/notes/area-rules.md:15`,
  `templates/workspace/CLAUDE.md:112`), and workspaces in use join several into one `--area` value with a comma
  (observed in a workspace in use: a badge whose `area` is two slugs joined by `,`). `--area` has no documented
  list form.
- cg's existing name rules: area slugs in `cg init` `^[a-z0-9]+(-[a-z0-9]+)*$` (`cmd/init.go:24-27`); worktree
  session slugs `^[a-z0-9][a-z0-9._-]*$` (`internal/worktree/worktree.go:22-27`); session IDs
  `^[A-Za-z0-9_-]+$`. cg doesn't check the names of project folders, so a folder with an upper-case letter or an
  underscore can exist — *assumption (med)*: the framework creates lower-case slugs, but nothing enforces it.
- Platform rules that matter for a name used as a path component (CONTRIBUTING.md, "Supported platforms"): macOS and
  Windows file systems are case-insensitive by default, so `projects/Api/` finds an `api` folder there and not on
  Linux; Windows drops a trailing `.` (`projects/foo./` is `projects/foo/`) and reserves device names (`con`, `prn`,
  `aux`, `nul`, `com1`–`com9`, `lpt1`–`lpt9`, with or without an extension). *Assumption (high)*, from the platforms'
  documented behaviour; not reproduced here.
- A project can exist only on an unlanded session branch: the framework's session-start rule says a project created
  in a session that was paused is not in the main checkout's index (`templates/workspace/CLAUDE.md:50`), and the gate's own text tells the agent to run `set-context` as soon as area and project are named,
  which can be before the project's folder exists (`internal/session/gate.go:36-39`).

### Existing solutions

- The session-overview extension (cg-extensions `session-overview/bin/cg-overview`, at `1fe901a`) reads
  `cg active --all --json` and replaces, in every printed value, C0, DEL, C1 and a list of invisible and bidi
  formatting characters with `?` (lines 26-38 and 130), per its spec's B11
  (`specs/gh-290-session-overview/spec.md:126-128`). cg itself has no such helper.

**Recon checked:** `cmd/session.go`, `cmd/active.go`, `internal/session/*.go` (every `ReadContext`,
`readContextMap`, `ActiveProjects` and `ResumeFile` call), `docs/cg-subcommands.md` ("Session badge file"),
`templates/` (every `set-context` mention, area rules), the #290 spec and the #341 reviews, the session-overview
extension on cg-extensions `main`, open consigliere issues and PRs (no open PR touches these files; #352, a status line
of cg's own, is open and would render the same values), and a run of `cg` built from `93f8c21`. External tools:
nothing looked for; the sanitising rule is a few lines and the extension already defines one.

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes, all three effects reproduce | Reproduction above; `cmd/session.go:490-500`, `cmd/active.go:134-138`, `internal/session/statusline.go:118` |
| Is the expected behaviour right? | Yes: the help and the format doc call both values slugs, and the session ID beside them is already checked | `cmd/session.go:374-375`, `docs/cg-subcommands.md:465-466`, `internal/session/context.go:94-100` |
| Is it still current? | Yes on `93f8c21`; #341 (merged) widened what `--all` prints but didn't touch this | `internal/session/active.go:83`, `:107-112` |
| Is it the right problem? | Partly: the issue names `set-context` as the cause, but checking only there leaves the issue's own third effect (badges written by anything else) and the directory-derived names; the values are also used as path components, not only printed | Readers table above |

**Verdict:** partly valid. The real problem: badge values have no name rule on write, readers print them to the
terminal without neutralising control characters, and readers use them as path components without a check.

## Options

### Recommended — a name rule on write, neutralised output and guarded paths on read

- **What:**
  1. **On write** (the rule lives in `session.WriteContext`, so every in-process writer of a claim is covered;
     `set-context` reports its error): each value must be a *name* — proposed: cg's worktree slug rule
     `^[a-z0-9][a-z0-9._-]*$` (`internal/worktree/worktree.go:24`), not ending in `.`, not a Windows device name, at
     most 64 characters (decision 1). `--area` may be a comma-separated list of names: spaces around each element are
     trimmed, each element is checked, and the value is stored joined with `,` (decision 2). Anything else is refused
     with an error naming the flag and the rule, and nothing is written: `WriteContext` checks before it creates the
     directory (`internal/session/context.go:111`). `set-context` trims and joins the list; `WriteContext` accepts only
     the joined form (`a,b`) and refuses `a, b`. Existence is **warned, never refused**: for
     the project and for each area element, when no checkout of the workspace has a directory entry spelled exactly
     `projects/<project>/` or `areas/<area>.md` (entries are listed and compared, not stat'ed, so the result is the
     same on case-insensitive file systems), a warning goes to stderr and the badge is written (exit 0).
  2. **On read, for output:** every value cg prints to a terminal from a badge or a directory name — `cg active`'s
     text and `--slugs` output, the status line, `set-context`'s and the gate's echoes — has control characters
     replaced with `?`, with one shared helper in `internal/session`. `--json` is unchanged: JSON escapes them and
     its consumers already neutralise on display (the extension's B11).
  3. **On read, for paths:** the guard sits where the paths are built — `ResumeFile`/`findResume` and
     `resolveColor` — so `cg active`, `HandOver`, `FindResume` and `cg session end` are all covered. The guard uses
     its own **path-safety test**, looser than the write rule and independent of decision 1: a value is path-safe
     when it is one path component on the running platform — non-empty, no `/`, not `.` or `..`, no control
     character, and on Windows also no `\` or `:` and not a device name (`con`, `aux`, `com1`, with or without an
     extension). Every folder name the platform can hold passes it (upper case, underscores, spaces included; `a:b`
     on Linux and macOS), so the guard changes nothing for real projects and areas. A project that isn't path-safe is treated as not paused (no path built); the status
     line looks up a value's colour only when it is path-safe (an unsafe project skips to the area's colour, then the
     hash colour; a comma-joined area keeps finding no `areas/a,b.md`, as today). The badge is still listed and
     rendered (neutralised), so no session's claim disappears; `--slugs` prints a hand-written unsafe project
     neutralised, since it is still a claim. Noted limit: on Windows a value ending in `.` or a space still resolves
     to the folder without it, which only ever names another folder inside `projects/` or `areas/`.
- **Trade-off:** checks in two places instead of one, but each answers a different question: the write rule keeps
  the common path clean and gives the caller an error they can act on; the read side covers the files the write rule
  never sees (other writers, old badges) without rewriting or hiding them.
- **Wrong choice when:** the owner wants badges to be strictly names of existing items (a refusal on
  existence) — then the warning becomes an error, which breaks claiming a project before its folder exists or on an
  unlanded branch in another worktree.
- **Rabbit holes:** Unicode beyond control characters (bidi overrides, zero-width characters) — the write rule is
  ASCII, so only other writers can bring them; whether cg copies the extension's full list is decision 4. A
  workspace-specific idea of where projects live (`indexes` in `.cg.json`) — the existence check uses the paths cg
  already reads (`projects/<slug>/`, `areas/<slug>.md`), not the index files (decision 3). Sanitising the user's own
  `badgeFormat` or `statuslineUpstream` output — those are configuration, not badge values; out of scope.

### Alternative — neutralise output only (smallest thing that works)

- **What:** only part 2 above: replace control characters wherever cg prints a badge or directory-derived value.
  No write rule, no existence warning, no path guard.
- **Trade-off:** a few lines and no behaviour change for any valid value, and it removes the terminal effect for
  every source at once. But misspelled names stay silent, `set-context` keeps accepting values that build paths
  outside `projects/` and `areas/`, and readers still build those paths.
- **Wrong choice when:** the misspelled-name effect in the issue matters, or a value can reach a path.
- **Rabbit holes:** none beyond the character set.
- **Wins instead if:** the owner wants the smallest fix now (change size S) and the name rule as a follow-up issue.

### Alternative — refuse invalid badges on read

- **What:** the write rule (part 1) plus readers that **skip** any badge whose values fail the rule, instead of
  neutralising them.
- **Trade-off:** one rule everywhere, nothing odd ever printed. But a skipped badge is a hidden claim: `cg active`
  and `--slugs` stop listing a session that is working, and the project-selection note would offer that project to
  a second session. Every badge already on disk with a comma-joined area would vanish from `cg active` unless the
  rule accepts lists.
- **Wrong choice when:** any badge in use fails the rule — which is the case today.
- **Rabbit holes:** a migration that rewrites old badges; a warning channel for readers that run as hooks.
- **Wins instead if:** the owner prefers silence over showing odd values, and accepts that a hand-edited badge
  stops counting as a claim.

### Not recommended — write rule only, or do nothing

- **Write rule only** leaves the issue's third effect (badges not written by `set-context`) and the directory-derived
  names untouched; it is part 1 of the recommendation, not a fix on its own.
- **Do nothing:** the badge directory is git-ignored (`docs/cg-subcommands.md:444`), so a hostile value needs local
  write access or a tool that writes badges. That limits the harm, but the owner has ruled to fix it (#341 decision
  above), and the `--slugs` line-splitting is a correctness bug for any consumer, hostile or not.

## Acceptance criteria

Proposed criteria for the recommended option; a spec written later takes them over. The rule (`^[a-z0-9][a-z0-9._-]*$`,
no trailing `.`, no Windows device name, 64 characters per name, list form for `--area`) and the character set are the
proposed answers to decisions 1, 2 and 4.

**Functional (what `set-context` accepts):**

- WHEN `set-context --area platform --project api-gateway` runs in a workspace that has both, THEN it exits 0, the
  badge holds both values, and nothing is printed to stderr.
- WHEN `--project` or an `--area` element holds a control character, a `/` or `\`, an inner space, an upper-case
  letter, starts with `.`, `_` or `-`, ends with `.`, is a Windows device name (`nul`, `com1`, `con.txt`), or is
  longer than 64 characters, THEN it exits non-zero on every platform, the error names the flag and the rule, and the
  badge file is unchanged (or not created).
- WHEN `--area 'a, b'` is given, THEN it is accepted and stored as `a,b`; WHEN one element fails the rule or is empty
  (`a,,b`, `a,`), THEN it is refused as above.
- WHEN `--project` names no directory entry spelled exactly `projects/<project>` in any checkout of the workspace (or
  an area element no `areas/<area>.md`), THEN the badge is written, exit 0, and one warning per missing name goes to
  stderr — the same on Linux, macOS and Windows, including when only a differently-cased entry exists.
- WHEN the project's folder exists only in another worktree of the workspace, THEN there is no warning.
- WHEN a claim is written through `session.WriteContext` by any caller with a non-name value, THEN it returns an
  error and writes nothing.

**Behavioural (what readers show):**

- WHEN a badge file (written by hand) holds an area or project with an escape sequence, a tab or a newline, THEN
  `cg active` (default and `--all`) prints one line for it with each such character replaced by `?`, the same six
  tab-separated fields as today, and the status line prints the badge on one line with `?` in their place.
- WHEN such a badge is live, THEN `cg active --slugs` prints its project on one line with `?` in place of each control
  character.
- WHEN such a badge is read, THEN `cg active --json` prints the stored value (JSON-escaped), unchanged from today.
- WHEN a badge's project isn't path-safe (for example `../x`), THEN `cg active` lists it, never as paused, no
  path is built from it (no file outside `projects/` is stat'ed or read, tested with such a file present), and the
  status line uses the area's colour, else the hash colour.
- WHEN a badge's project is path-safe but fails the write rule (for example `MyProject`, with
  `projects/MyProject/resume.md` present), THEN `cg active`, `cg session end` and the status line treat it exactly as
  today (paused, kept, coloured from its README).
- WHEN a badge whose project isn't path-safe carries the pause marker and is clean, THEN `cg session end` builds no
  path from it and releases it as for a project that isn't paused.
- WHEN, on Windows, a badge's area or project is a device name (`con`), THEN no path is built from it (the status line
  returns without opening `areas/con.md`).
- WHEN a `projects/<dir>/resume.md` exists whose directory name holds a control character, THEN `cg active` and the
  gate print that name with `?` in its place.

**Technical:**

- One exported name rule (write side), one path-safety test and one output helper (read side) in `internal/session`;
  the name rule used by `WriteContext`/`set-context`, the other two by `cg active`, the status line, the gate and the
  path builders; `--json` and the badge file format are unchanged; no badge is rewritten.
- If split (decision 7): the first PR (read side) must meet the Behavioural criteria and changes no accepted
  `set-context` input; the second PR (write side) must meet the Functional criteria.
- Tests for each criterion above, run on Linux, macOS and Windows in CI (the rule and the helper are pure string
  functions; the path guard has a test where the escaping path would exist).
- `set-context --help`, `docs/cg-subcommands.md` ("Session badge file") state the rule, the list form, the warning and
  the output replacement.

**For the bug:**

- **Current:** any non-empty string is stored; readers print it raw and build paths from it.
- **Expected:** `set-context` refuses non-names and warns on unknown names; readers never send a control character
  to the terminal and never build a path from a non-name.
- **Unchanged:** every badge whose values are names renders and lists exactly as today (text, `--slugs`, `--json`,
  status line, colours); comma-joined areas keep working; `--json` output; the badge file format; the pause hand-over
  and `cg session end` for valid badges; the status-line colour of a single-name area or project; `--worktree` and
  the session ID rule.

**Change size:** M: one milestone touching `set-context`, `cg active`, the status line and the gate, plus a shared
rule, a helper, docs and cross-platform tests; one review can cover it, or two small ones if split (decision 7).
Confirmed (triage estimate M).

## Hidden constraints

- **Reversibility:** the read side changes output, and paths only for values that aren't one path component, which
  no real folder name is; it is independent of decision 1. The proposed write rule (decision 1) starts strict: loosening
  it later (allowing upper case) needs no migration and breaks nobody, while tightening a loose rule after release
  would refuse values that work by then. The cost of starting strict is the compatibility break below.
- **Failure mid-operation:** validation runs before any write; the existing order (validate, then claim, then
  worktree record) keeps a refused value from changing the file (`cmd/session.go:507-549`).
- **Compatibility:** badges on disk are never rewritten or hidden; a session that today calls `set-context` with a
  value outside the rule (an upper-case project folder, a value with spaces) gets an error on its next claim, and a
  workspace whose project folders are not lower-case can't claim them until renamed — decisions 1 and 6. The release
  notes come from the PR title and any `BREAKING CHANGE` footer (release-please; CONTRIBUTING.md:216 forbids editing
  `CHANGELOG.md` by hand). A major release is never installed by the auto-updater: users get a notice they can
  snooze or dismiss (`docs/auto-update.md:76-88`), so anything shipped only in a major release doesn't reach them by
  default — which is why decision 7 proposes shipping the read side separately.
- **Security:** the output helper is the actual terminal protection; the write rule is defence in depth. The path
  guard keeps a badge from making cg stat or read files outside `projects/` and `areas/`.
- **Performance:** the existence check lists `projects/` and `areas/` once per checkout in `set-context` only;
  readers add a string scan per value. When `git worktree list` times out (400 ms, `internal/session/lifecycle.go:27`)
  only the caller's checkout is checked, so a project that exists only in another worktree can draw a false warning:
  acceptable for a warning, noted as a limit.
- **Dependencies:** #352 (a status line of cg's own) would render the same values; whichever lands second uses the
  helper. The session-overview extension needs no change.
- **Operations / who else is affected:** agents that follow the gate text call `set-context` at session start; an
  error there blocks their badge until they pass a valid value, which is why existence only warns.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | What is a valid name? | cg's worktree slug rule `^[a-z0-9][a-z0-9._-]*$`, not ending in `.`, not a Windows device name, at most 64 characters, for project and each area element: one rule cg already uses, the same result on every platform, and no case mismatch for `--slugs` consumers. Cost: a workspace with upper-case project folders can't claim them, which makes the write rule a breaking change and its release a major one (decision 6). (Looser: also allow upper case — then the existence check must compare spellings exactly, and two spellings of one project can both be claimed on macOS and Windows.) | decided: as recommended |
| 2 | May `--area` carry several areas, and how? | Yes: comma-separated; spaces around elements trimmed; stored joined with `,`; each element checked against decision 1 (64 characters each) and for existence; the status line keeps skipping the colour lookup for a list. Documented in the help and the badge format doc. | decided: as recommended |
| 3 | What does "exists" mean, and what happens when a name doesn't exist? | A directory entry spelled exactly `projects/<project>` or `areas/<area>.md` in any checkout of the workspace (the paths cg already reads), not a row in the index files; a missing one is a stderr warning, never a refusal. | decided: as recommended |
| 4 | Which characters does the output helper replace? | The same set as the session-overview extension's B11 (C0, DEL, C1, plus the invisible and bidi formatting characters it lists), so cg and the extension agree. (Smaller: C0, DEL and C1 only.) | decided: as recommended |
| 5 | How is a value from an existing badge handled on read? | Listed and rendered with `?` replacements, never hidden or rewritten; used as a path component only when path-safe (the looser read-side test, not decision 1's rule), so existing projects of any spelling keep working. | decided: as recommended |
| 6 | Is the write rule a breaking change for the release notes? | Tied to decision 1. With the lower-case rule: yes — a `BREAKING CHANGE` footer, because a workspace with an upper-case or otherwise non-matching project folder that claims it today can't after the upgrade until the folder is renamed (a major release under release-please). With the looser rule (upper case allowed): no `!` and no footer, since only undocumented values (spaces, separators, control characters) are refused; the PR description names the rule and the list form. | decided: as recommended |
| 7 | One PR for all three parts, or split? | Split, two PRs under this issue: first parts 2 and 3 (output helper and path guard) as a `fix:` — a patch release, which the auto-updater installs for `install.sh`-managed binaries with auto-update on (`docs/auto-update.md:62-69`; Homebrew and other installs upgrade by hand either way) and which changes nothing for any accepted input; then part 1 (the write rule and existence warning), breaking or not per decision 6, released whenever the owner chooses. One PR is right only with the looser rule of decision 1 (no major release); together the two PRs are still one M milestone. | decided: as recommended |
| 8 | Publish: commit and push this `analysis.md` on `gh-343-badge-values`. | Yes. | decided: as recommended |

## Review

**Review 1** — `specs/gh-343-badge-values/analysis.md` @ content hash `4767e3a` (uncommitted; base `93f8c21`) · 2026-12-05
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules, acceptance criteria)
- Tests: not applicable (analysis); the reproduction was run by the author with `cg` built from `93f8c21`
- Findings: 0 blocker, 4 should-fix, 4 nit → fixed: `cg session end` missing from the readers and the path guard (guard moved to where paths are built, criterion added); case-insensitive and Windows name behaviour (decision 1 now the lower-case worktree slug rule without a trailing `.` or device names, exact-spelling existence check); the "output only" alternative credited the recommendation with a `--slugs` benefit it doesn't have (removed, `--slugs` behaviour stated); `--area` list details (trimming, per-element limit and existence, colour lookup) in decision 2 and criteria; nits: selection-note citation `:17`, release notes via PR title/footer not `CHANGELOG.md`, the empty check's history (`cc8b04b`), extension lines 26-38; owner's: none; rejected: none; dropped in validation: none
- Builder questions: 6 → answered in the text now: guard location (part 3), rule in `WriteContext` (part 1), list details (decision 2), case and Windows names (decision 1), colour fallback per value (part 3), worktree-list timeout (hidden constraints, a noted limit)
- Verified true: every other `file:line` citation; #290 spec B11 and the extension's replacement; the owner's #341 decision
- Not verified: the issue body (the reviewer's snapshot held the comments only); the reproduction's output (reviewer can't run commands); #352's contents

**Review 2** (delta) — same file @ content hash `2c860be` (uncommitted; base `93f8c21`) · 2026-12-05
- Reviewers: doc-reviewer (same lenses, delta scope plus regression check of round 1)
- Findings: 0 blocker, 2 should-fix, 1 nit → fixed: Reversibility still said "start permissive" against decision 1's strict rule (rewritten); decision 6 ignored the break for non-lower-case project folders (now tied to decision 1); nit: where list trimming happens and that `WriteContext` checks before `MkdirAll` (stated in part 1); owner's: none; rejected: none; dropped in validation: none
- Builder questions: 1 → answered in the text (trimming in `set-context`, `WriteContext` takes the joined form only)
- Verified true: all round-1 findings and builder questions resolved; the new citations; the issue body matches the Question; the round-1 record is accurate
- Not verified: Windows trailing-`.`/device-name and case behaviour (assumptions in the text); the reproduction's output; #352's contents

**Review 3** (delta) — same file @ content hash `58ac938` (uncommitted; base `93f8c21`) · 2026-12-05
- Reviewers: doc-reviewer (same lenses, delta scope plus regression check of round 2)
- Findings: 0 blocker, 1 should-fix, 0 nit → fixed: the major release decision 6 implies isn't auto-installed (`docs/auto-update.md:76-88`), so with one PR the terminal protection would reach default-update users only on a manual upgrade (Compatibility, decision 1's cost and decision 7 now say so; decision 7 proposes splitting the read side into a patch release); owner's: none; rejected: none; dropped in validation: none
- Builder questions: none beyond the finding
- Verified true: round-2 findings resolved; `context.go:111`; release-please bump rules (CONTRIBUTING.md:228-229); the Review 2 record
- Not verified: `docs/auto-update.md` read from the branch checkout (same as `93f8c21`, the branch has no other change)

**Review 4** (delta) — same file @ content hash `544ec6f` (uncommitted; base `93f8c21`) · 2026-12-05
- Reviewers: doc-reviewer (same lenses, delta scope plus regression check of round 3)
- Findings: 0 blocker, 2 should-fix, 1 nit → fixed: the read-side path guard used decision 1's rule, so a split first PR would have changed paused handling for path-safe but non-lower-case projects (the guard now has its own path-safety test, criteria added, Reversibility and decision 5 corrected); "to every user" overstated the auto-updater (now `install.sh`-managed binaries only); nit: criteria per PR when split (Technical); owner's: none; rejected: none; dropped in validation: none
- Builder questions: 2 → answered in the text (the guard's test; what each PR carries)
- Verified true: round-3 finding resolved; `docs/auto-update.md:76-88`; CONTRIBUTING.md:228-229; the Review 3 record
- Not verified: the call path from `cg session end` to the guard was inferred by the reviewer, and checked by the author (`internal/session/end.go:32-33` → `pausedIn` → `findResume`)

**Review 5** (delta) — same file @ content hash `ace7967` (uncommitted; base `93f8c21`) · 2026-12-05
- Reviewers: doc-reviewer (same lenses, delta scope plus regression check of round 4)
- Findings: 0 blocker, 2 should-fix, 1 nit → fixed: a criterion's "such a badge" pointed at the new path-safe example and contradicted it (reworded); the path-safety test let Windows device names through to `resolveColor` (now excluded on Windows, criterion added); nit: `\` and `:` are valid folder characters on Linux and macOS (now excluded on Windows only); owner's: none; rejected: none; dropped in validation: none
- Builder questions: 1 → answered (device names rejected on Windows only, where they can't be folder names)
- Verified true: round-4 findings resolved; `docs/auto-update.md:55-69`; the path builders' locations; the Review 4 record
- Not verified: which Windows releases still treat `con.md` with a directory prefix as a device (reviewer's memory; the text excludes device names either way)

**Review 6** (delta) — same file @ content hash `d667bd6` (uncommitted; base `93f8c21`) · 2026-12-05 · **clean**
- Reviewers: doc-reviewer (builder check, claim check, hidden constraints, acceptance criteria; delta scope plus regression check of round 5)
- Findings: 0 blocker, 0 should-fix, 1 nit → kept as a noted limit: on Windows a hand-written value ending in `.` aliases the folder without it (already stated in part 3, like case aliasing; stays inside `projects/`/`areas/`); owner's: none; rejected: none
- Builder questions: none
- Verified true: round-5 findings resolved; `resolveColor` is the status line's only path builder (`internal/session/statusline.go:146,151`); `docs/auto-update.md:55-69`; the Review 5 record
- Not verified: Windows device-name handling in a middle path component (the text excludes device names in every position)

## Verdict

**needs clarification**: the analysis is reviewed (six rounds, the last one clean) and the recommendation stands, but
decisions 1–8 are the owner's, and decisions 1, 6 and 7 depend on each other (the strict name rule makes the write
rule a breaking change, which is why the read side is proposed as a separate patch release). Validity: partly valid
(see Validity). Change size: M, confirmed.

## Q→A log

- 2026-12-05, the owner on the issue (https://github.com/mnemcik/consigliere/issues/343#issuecomment-7445268579):
  decisions 1–8 as proposed (option A), decision 1 lower case only, so the write rule is a breaking change released
  as decision 6 says, in two PRs as decision 7 says. The spec is [spec.md](spec.md), the delivery [plan.md](plan.md).
