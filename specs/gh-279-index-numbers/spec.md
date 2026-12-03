# Spec — index rows are identified by slug; the `#` column goes (#279)

Implements the owner's decisions on the refreshed [analysis](analysis.md#open-decisions) (`4d0d7ba`), posted on
#279: **1a, 1b, 3 and 4 as proposed** (no new numbers in either index, ideas referred to by slug, no allocator;
`cg worktree land` auto-resolve not in this change; the session that edits an index with a conflicting note tells
the owner), and **decision 2 amended to the analysis's alternative: drop the `#` column, in two releases**:

- **Release 1:** `parseProjectIndex` finds its columns by header name (Project, Status, Areas, Folder), with tests
  for both table shapes and CRLF, coordinated with #270, which touches the same parser.
- **Release 2:** `cg init` no longer writes the `#` column in the project index and the idea backlog; an existing
  workspace drops it only after it runs release 1.

Each scenario is one behaviour and maps to at least one test or check; [plan.md](plan.md) names the PR and
milestone that delivers it. The [questions](#questions-for-the-owner) at the end are gaps the decisions don't
settle; each has a proposed answer for the owner's agreement and is not decided here, except Q5, which carries
the owner's amended answer. **Where a scenario depends
on a question, it is written with the proposed answer and marks the question.**

Written against `main` at `21ff738` (#335 merged; the brief named `b9ae9a7`, #331, one commit earlier: #335
changes only CI and `CONTRIBUTING.md`).

## Re-check against `main`

The analysis was refreshed against `d960fce`. On `21ff738`:

- **Parser, callers and templates unchanged.** `git log d960fce..21ff738` touches none of `cmd/match.go`,
  `cmd/status.go`, `cmd/share.go`, `cmd/init.go`, `internal/share/`, `internal/migrate/` or `templates/`. The
  parser is still `cmd/match.go:174-241`: it skips every row with fewer than 5 cells (`:203-205`), takes the first
  such row as the header (`:208-211`), detects the separator by `---` in cell 0 (`:214-219`) and reads name,
  status, areas and folder from cells 1–4 (`:223-226`). Callers: `cg match` (`cmd/match.go:63`), `cg status`
  (`cmd/status.go:87`, `projectsSummary`), `cg share` (`cmd/share.go:302` `indexedSlugs`, `:511`
  `indexedProject`). `internal/share` only adds the index path to its uncommitted-changes check
  (`internal/share/export.go:168-169`); it doesn't parse it. Nothing parses the idea backlog (`cg status` counts
  idea files, `cmd/status.go:52`).
- **Index templates** still `cmd/init.go:694-707` (two project tables with `| # | Project | Status | Areas |
  Folder |`) and `:721-731` (`| # | Idea | Status | Areas | Tags | One-liner |`), written only when missing
  (`:131-143`, `writeFileIfNotExists` `:669-681`). No other file in the repo writes an index (`templates/commands/cg-init.md`
  defers to `cg init`).
- **Tests that build an index** all use the `#` shape: `cmd/match_test.go:9`, `cmd/status_test.go:22-123`,
  `cmd/share_test.go:24`, `:96`, `:252`, `:391`, `internal/share/export_test.go:31`. They stay as they are and
  become the "today's shape" half of the coverage.
- **Text the rules attach to** unchanged: the `conventions` section of `templates/workspace/CLAUDE.md:306-318`
  (rank line `:312`), `templates/notes/project-structure.md:64` (add the project to the index),
  `templates/notes/idea-to-project-workflow.md:15` (add the idea to the backlog).
- **#270** (open, no PR, no agreed approach) asks that index readers warn when the project index parses to zero
  rows and that the required columns be documented, plus a content-check command. **#229** (open) asks shipped
  text not to add hard-coded index paths. Neither has moved; see [Q3](#q3).
- **CI since #335:** a PR that changes only Markdown outside `templates/` skips lint and tests. Both PRs here
  change Go or `templates/`, so CI runs in full.
- Nothing found that the analysis missed: `git grep` for `| # |`, `# column`, `renumber`, `TODO.md` and
  `BACKLOG.md` outside `specs/` finds only the places above, `README.md:197`, `docs/share.md:300`, `:325`
  (index path, not shape) and the notes listed in the analysis.

## Terms

- **Project index:** the file `.cg.json` `indexes.projects` names (default `projects/TODO.md`). **Idea backlog:**
  `indexes.ideas` (default `ideas/BACKLOG.md`).
- **Table:** a run of consecutive lines that start with `|` after trimming whitespace; any other line ends it (as
  today). A `## ` line sets the section of the tables after it (as today).
- **Header:** a table's first line. **Named header:** a header whose cells, trimmed and compared
  case-insensitively, include each of `Project`, `Status`, `Areas` and `Folder` ([Q1](#q1)).
- **Release 1 / R1:** the first cg release that contains PR 1 (see plan). **Release 2 / R2:** the first that
  contains PR 2. Their version numbers are known only when release-please cuts them; R1's appears in PR 2's text.
- **Marker:** the exact line `<!-- cg: index numbering kept deliberately -->` (decision 4).

## Scenarios — release 1

### Parser (decision 2, release 1)

- **S1** WHEN a table has a named header THEN each data row's name, status, areas and folder come from the cells
  under `Project`, `Status`, `Areas` and `Folder`, whatever their position; other columns (`#`, `Priority`, any
  other) are ignored. The folder still goes through `extractFolderSlug`, the section is still the last `## `
  heading.
- **S2** WHEN a table has a named header and no `#` column (`| Project | Status | Areas | Folder |`) THEN every
  data row is read. Today such a table reads as zero rows.
- **S3** WHEN a table has today's template header (`| # | Project | Status | Areas | Folder |`) THEN the result is
  the same as today's, row for row.
- **S4** WHEN a named header contains one of the four names more than once THEN the first occurrence is used.
- **S5** WHEN, under a named header, a data row has fewer cells than the rightmost of the four columns needs THEN
  that row is skipped (as today's rule skips short rows) and the rows after it are still read.
- **S6** WHEN a table's header is not named (any of the four names missing, or other names) THEN the table is read
  exactly as today: rows with fewer than 5 cells skipped, the first remaining row taken as its header, cells 1–4
  read by position ([Q1](#q1)). So every index that parses today parses the same, apart from tables whose header
  names the four columns at other positions than 1–4, or repeats one of the names before position 1–4 (S4), which
  now read the cells under the first such name instead of cells 1–4.
- **S7** WHEN, under a named header, a row's cell 0 contains `---` (with or without alignment colons, whatever
  its cell count) THEN it is the separator and is skipped; rows between the header and the separator are skipped as
  today (`cmd/match.go:214-219`) ([Q1](#q1)).
- **S8** WHEN the file has CRLF line endings THEN S1–S7 hold unchanged (both table shapes tested).
- **S9** WHEN one file has tables of both shapes (for example `## Active Projects` with `#`, `## Standing
  Commitments` without) THEN each table is read by its own header.
- **S10** WHEN the project index has no `#` column THEN `cg status` counts its projects (standing ones apart, as
  today), `cg match` matches them, and `cg share` finds a shared project's row (`indexedSlugs`,
  `indexedProject`).
- **S11** WHEN a table parses to no rows, or the file to no projects THEN nothing new is printed: no warning is
  added in this change ([Q3](#q3)).

### Rules for sessions (decisions 1a, 1b, 4; shipped in release 1, [Q4](#q4))

- **S12** The `conventions` section of `templates/workspace/CLAUDE.md` gains one bullet after the rank bullet
  (`:312`), with this text:

  > - **Index rows are identified by slug** (the project folder, the idea file), never by a row number: refer to
  >   items by slug or link; in the project index and the idea backlog, leave any `#` column empty in a new row and
  >   never renumber. If an index's own note asks for numbering or renumbering, follow it, and unless that index
  >   carries `<!-- cg: index numbering kept deliberately -->`, load
  >   [`notes/project-structure.md`](notes/project-structure.md) first: it says to tell the owner.

- **S13** `templates/notes/project-structure.md` gains a section `## Index Rows — Identity, Numbering, Conflicts`
  (after "Projects With No Finish Line", before "Creating a New Project") that says, for both indexes:
  1. An item is identified by its slug: the project's folder, the idea's file. Refer to it by slug or link, never
     by a row number. Rank in the project index is row order.
  2. An index may have a `#` column. Leave it empty in a new row. Never renumber: idea numbers that records cite
     must keep pointing at their idea, and project numbers are not the rank (row order is) and go stale once rows
     move. Existing project numbers may be cleared where nothing in the workspace's records cites them: a session
     clears them when the owner says so, never on its own, and never renumbers (decision 1a, [Q9](#q9)). Before
     clearing, it searches its checkout's tracked files (the index itself excluded) for citations of those numbers;
     it tells the owner what the search covered, and if it finds any, it shows the owner what it found and clears
     only if the owner, having seen it, still says so. For branches not yet landed it takes the owner's word
     ([Q10](#q10)).
  3. An index's own note (the text above its tables) wins until the owner changes it. A session about to add or
     move a row in an index whose note asks for numbering or renumbering follows the note and, unless the index
     carries the marker, tells the owner once in that session that the note conflicts with this rule; once the note
     is dropped or the marker added, the notice stops. A session never edits an index's note on its own; it
     proposes the change, and makes it when the owner says so (decision 4, [Q9](#q9)).
  4. When a rebase or merge conflicts on an index because both sides added rows, keep both rows (in the project
     index, in rank order). There is no number to fix up.
  5. The columns cg reads from the project index: `Project`, `Status`, `Areas` and `Folder`, by header name, in any
     order and any case; other columns are ignored. A table whose header doesn't name all four is read by position
     as `# | Project | Status | Areas | Folder`. Keep the four names in the header ([Q3](#q3)). A cg older than
     the one that brought this note reads every table by position: it reads a table without `#` as no projects and
     a table with reordered columns into the wrong fields. So don't drop the `#` column or reorder the four columns
     while any machine that reads the workspace runs an older cg (decision 2: an existing workspace drops the column
     only after it runs release 1).
- **S14** Step 4 of "Creating a New Project" (`project-structure.md:64`) and step 1 of the lifecycle in
  `templates/notes/idea-to-project-workflow.md:15` each point to that section in a few words (leave any `#` empty;
  identity by slug).
- **S15** New text names "the project index" and "the idea backlog", not their default paths (#229); existing
  path mentions in the touched lines stay.
- **S16** The marker string is the same, byte for byte, in S12 and S13.

## Scenarios — release 2

- **S17** WHEN `cg init` creates the project index THEN both of its tables have the header `| Project | Status |
  Areas | Folder |` (separator to match); headings, the standing-table note and everything else stay as today.
- **S18** WHEN `cg init` creates the idea backlog THEN its table has the header `| Idea | Status | Areas | Tags |
  One-liner |`; the rest stays as today.
- **S19** WHEN `cg init` runs in a workspace that already has either index THEN the file is left byte for byte
  unchanged (as today: written only when missing). Nothing in cg removes the column from an existing index: no
  `cg sync`, `cg migrate` or `cg init` change.
- **S20** WHEN a row is added to a freshly created project index THEN `cg status`, `cg match` and `cg share` read it
  (S10 on the R2 template itself).
- **S21** The section from S13 gains, in PR 2, with R1's version filled in, replacing item 5's "the one that
  brought this note" with R1's version ([Q5](#q5), [Q6](#q6)):
  - cg reads the project index by column name since R1, so the `#` column isn't needed; `cg init` from R2 creates
    both indexes without it.
  - In an index that still has it, a session drops it when the owner says so, once every cg that reads the
    workspace, on every machine, is R1 or newer: an older cg reads a project index without `#` as no projects at
    all. In the idea backlog, only where no record cites an idea number, or once those citations name the idea's
    slug. No session drops the column without the owner's word, and cg never drops it. Before dropping, the
    session checks what it can: that its own cg is R1 or newer, and, for the idea backlog, that none of its
    checkout's tracked files (the index itself excluded) cites an idea number without also naming the idea's
    slug. It tells the owner what the search covered. If a check fails, it shows the owner what it found and drops
    the column only if the owner, having seen it, still says so. For other machines, and for branches not yet
    landed, it takes the owner's word ([Q10](#q10)).
- **S22** S12's bullet and S13 item 2 already say "any `#` column", so they read right for indexes with and without
  it; PR 2 doesn't change them.

## Acceptance criteria

Release 1 (PR 1):

- **A1** Tests for S1–S10, each failing on today's parser where today's behaviour differs (S1 reordered columns,
  S2, S5 under a 4-column header, S8 for the 4-column shape, S9, S10); S3 and S6 pass before and after. A mutation
  check: forcing positional reading makes the S1/S2 tests fail; dropping the fallback makes the S6 test fail.
- **A2** Every existing test that builds an index passes unchanged (they are the `#`-shape coverage).
- **A3** S12–S16 present in `templates/`; `go test ./...` passes (template and sync tests included); no new hard-coded
  index path in new text (S15).
- **A4** `make check` green; CI green on Linux, macOS and Windows.
- **A5** The PR's "Impact on workspaces" says: on `cg sync`, workspaces with an unedited `conventions` section and
  unedited copies of the two notes get the rule; edited copies show as drifted; Claude stops numbering new rows and
  stops renumbering, except where an index's own note asks for it (then it follows the note and tells the owner
  once per session unless the marker is there). No index file changes. `cg match`, `cg status` and `cg share` also
  read a project index without `#`.

Release 2 (PR 2):

- **A6** Tests for S17–S20: the init test reads both created indexes' headers; one test adds a row to the created
  project index and runs it through `parseProjectIndex` and `projectsSummary`.
- **A7** S21 text present, naming R1's actual version; PR 2 merges only after R1 is published ([Q6](#q6)).
- **A8** `make check` and CI green as A4. "Impact on workspaces": none for existing workspaces apart from the note
  text on `cg sync`; new workspaces start without `#`.

## Change size

**L by CONTRIBUTING's sizes** (three milestones across two PRs and two releases; [Q8](#q8)). Each PR is small:

- **PR 1 (release 1), milestones M1 and M2.** About 40 lines in `parseProjectIndex` (a header-to-column map and the fallback), about
  150 lines of table tests, one `CLAUDE.md` template bullet, one note section of about 15 lines, two pointer
  phrases. One milestone each for the parser and the text.
- **PR 2 (release 2), milestone M3.** Two header lines in each index constant, one test, the S21 sentences in the
  note, and item 5's "the one that brought this note" replaced with R1's version.
- **`tasks.md`:** none; the plan lists the work per milestone ([Q8](#q8)).
- **Type:** both `feat:` (a 2.x minor each: release 1 changes what cg accepts and how Claude maintains the
  indexes; release 2 changes what `cg init` creates). No major: nothing that parses today stops parsing.

## Out of scope

- A zero-rows warning, a `cg doctor` content check (#270, [Q3](#q3)).
- An idea-number allocator (decision 1b: no). `cg worktree land` resolving pure parallel inserts (decision 3).
- Migrating or rewriting existing index files; header aliases (`Name`, `Slug`) or stripping Markdown emphasis from
  header cells; escaped pipes in cells.
- The "priority sections" wording in `templates/notes/selecting-next-project.md:15`, a separate mismatch.
- Making shipped text resolve custom index paths (#229).

## Questions for the owner

Each has a proposed answer and is not decided here, except Q5, which carries the owner's amended answer
(posted on #279).

- <a id="q1"></a>**Q1 — headers that don't name all four columns.** The decision says "finds columns by header
  name"; it doesn't say what happens to a table whose header lacks a name (for example `Name` instead of
  `Project`, or a user's own table with five columns), which today parses by position. *Proposed:* read it exactly
  as today (S6), so no index that parses today changes; match names trimmed and case-insensitively, no aliases, no
  Markdown stripping; first occurrence wins (S4). Header mode needs all four names: a header with three of them
  falls back, rather than reading a table with a missing column. Under a named header, a data row too short for
  the four columns is skipped, as today's short rows are (S5), and the separator is any row whose cell 0 contains
  `---`, whatever its cell count (S7).
- <a id="q2"></a>**Q2 — only the project index gets a parser.** Nothing in cg reads the idea backlog, so release 1
  has no code for it, and its `#` column could go in release 1 with no compatibility risk. *Proposed:* keep both
  indexes in release 2, as the decision says, so new workspaces change in one step and the notes say one thing.
- <a id="q3"></a>**Q3 — coordination with #270, and the zero-rows warning.** The analysis's alternative, which
  the amended decision 2 adopts, has the parser **warn** instead of returning zero rows when neither the header
  names nor the positions work; the amendment says only "coordinate with #270". #270 is open with no agreed approach
  and no PR; it asks for that warning (when project folders exist but the index parses to zero rows), documented
  required columns, and a content check. *Proposed:* **drop the warning from this change**; this
  change takes only what the header-aware parser defines: the four column names, documented in the note (S13
  item 5), and nothing else; no warning, no check (S11). #270 keeps the warning and `cg doctor`, builds on the
  header-aware parser, and its spec decides the warning's wording and where it prints. Once this agreement is
  posted, a comment on #270 says so and links it. If a #270 PR reaches the parser first, whichever merges second
  rebases onto the other; neither waits.
- <a id="q4"></a>**Q4 — which release carries the session rules.** The decisions put the parser in release 1 and
  the template change in release 2, but don't place the text rules (decisions 1a, 1b, 4, keep-both). *Proposed:*
  release 1 (S12–S16), worded for indexes with or without `#`, so sessions stop numbering as soon as possible;
  release 2 adds only what needs R1's version (S21).
- <a id="q5"></a>**Q5 — who drops the column in an existing workspace, and cited idea numbers.** "Drops it only
  after it runs release 1" doesn't say who drops it, or what happens to idea numbers that records cite (decision 1a
  kept them because records cite them). **Answered by the owner (amended):** a session drops it when the owner
  says so, once every cg that reads that workspace (on every machine) is R1 or newer; in the idea backlog only
  where no record cites an idea number. cg never drops it on its own (no migration, no `cg sync` change, S19), and
  no session drops it without the owner's word; the owner doesn't edit the indexes by hand. The note says this
  (S21), and for the idea backlog adds "or once those citations name the slug". No enforcement beyond the text.
- <a id="q6"></a>**Q6 — when release 2 goes.** *Proposed:* PR 2 opens after a published release contains PR 1, so
  R1's version is known for S21 and release-please can't put both PRs in one release; no further wait. A workspace
  `cg init` creates with R2 is read by R2 on that machine; another machine on an older cg is the window the note
  (S21) and the analysis's trade-off describe, narrowed by auto-update where it is on.
- <a id="q7"></a>**Q7 — PR split and closing the issue.** CONTRIBUTING asks every PR description for `Fixes #NNN`,
  which would close #279 when PR 1 merges, with release 2 still to do. *Proposed:* one PR per release: PR 1 from
  this branch (`feat: read the project index by column name; index rows are identified by slug`), its description
  saying `Part of #279 (release 1 of 2)` instead of `Fixes`; PR 2 from a new branch off `main` (`feat: cg init
  creates the indexes without the # column`) with `Fixes #279`. The issue stays open between them.
- <a id="q8"></a>**Q8 — the size.** CONTRIBUTING sizes an item S (a few lines), M (one milestone) or L (several
  milestones, or new behaviour across components); the agreement fixes it. *Proposed:* L for the item (M1, M2 in
  PR 1, M3 in PR 2), each PR small on its own; no `tasks.md`, since the plan already lists each
  milestone's files and tests.
- <a id="q10"></a>**Q10 — who checks the conditions when a session drops the column or clears numbers.** Before
  Q5's answer the owner made these edits, so the owner checked the conditions (every cg R1 or newer; no record
  citing an idea number; for project numbers, nothing citing them). Now a session makes them on the owner's word,
  and the text doesn't say whether that word is enough or the session checks first. A session can check its own cg
  version and search its checkout's files; it can't see other machines or work on branches not yet landed (a paused or
  concurrent session's). *Proposed:* the session checks what it can: its own cg version against R1, and its
  checkout's tracked files (the index itself excluded) for citations of the numbers concerned (for idea numbers, a citation that doesn't also name the idea's slug). It tells the owner what the
  search covered. If a check fails, it shows the owner what it found (a hit may be a false positive, such as an
  issue reference) and makes the edit only if the owner, having seen it, still says so; the owner's word decides.
  For other machines and unlanded branches it takes the owner's word. S13 item 2 and S21 are written that way.
- <a id="q9"></a>**Q9 — the other owner actions on an index, after Q5.** Q5's answer says the owner doesn't edit
  the indexes by hand, but S13 item 2 said "the owner may clear existing project numbers" (decision 1a) and item 3
  "the owner drops the note or adds the marker" (decision 4), which read as edits by the owner. *Proposed:* word
  both like Q5: the owner decides and a session makes the edit when the owner says so, never on its own; S13 items
  2 and 3 are written that way. Decisions 1a and 4 are otherwise unchanged.

## Review

**Review 1** — `spec.md` @ content hash `38c64eaf`, `plan.md` @ `bbf266d0` (commit `fd23fa5`, sources at `main` `21ff738`) · 2026-12-03
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules, decision fidelity)
- Tests: not applicable (spec)
- Findings: 0 blocker, 3 should-fix, 2 nit → fixed: the old-binary caveat now ships with the release-1 note (S13 item 5); Q3 says the adopted alternative had a zero-rows warning and proposes dropping it; size stated per CONTRIBUTING (L, Q8) with `tasks.md` addressed; the changelog claim removed from the plan; the short-row rule added to Q1. Owner's: none. Rejected: none. Dropped in validation: none
- Builder questions: 2 → answered by the fixes: the separator is any row with `---` in cell 0 whatever its cell count (S7, Q1); S6's exception names duplicated names too
- Verified true: parser lines and callers; init templates and write-if-missing; existing test fixtures use the `#` shape; text anchors; `cg sync` touches only unedited content; #270 undecided; CONTRIBUTING `Fixes`, `feat:` minor; decisions 1a, 1b, 2, 3, 4 each mapped; no private data
- Not verified: `git log d960fce..21ff738` and the repo-wide grep (author only); release-please changelog behaviour


**Review 2** — `spec.md` @ `ef45e9a0`, `plan.md` @ `8ecd0ecd` (commit `3713419`; delta from round 1) · 2026-12-03
- Reviewers: doc-reviewer (delta, all six lenses)
- Findings: 0 blocker, 1 should-fix, 1 nit → fixed: plan M3 and the PR 2 size line now include S21's replacement of item 5's phrase; per-PR M/S labels dropped (milestones named instead). Owner's: none. Rejected: none. Dropped in validation: none
- Builder questions: none
- Regression check: all round-1 findings and both builder questions resolved
- Verified true: separator check on cell 0 after `splitTableRow`; today's short-row skip precedes it; Q3's account of the analysis and the amendment; CONTRIBUTING sizes; no private data

**Review 3** — `spec.md` @ `06813024`, `plan.md` @ `1da0579c` (commit `9579b21`; delta from round 2) · 2026-12-03 — **clean**
- Reviewers: doc-reviewer (delta)
- Findings: none
- Regression check: both round-2 findings resolved
- After this round: only this record added

**Review 4** — `spec.md` @ `ce00432c`, `plan.md` @ `1da0579c` unchanged (commit `4ee1d6d`; delta from `0fb5d5a`: the owner's Q5 amendment, new Q9) · 2026-12-03
- Reviewers: doc-reviewer (delta, all lenses, decision fidelity)
- Findings: 0 blocker, 1 should-fix, 1 nit → fixed: who checks the conditions before a session drops the column or clears numbers raised as Q10 with a proposed answer, S13 item 2 and S21 marked; the intro names Q5's exception. Owner's: Q10. Rejected: none. Dropped in validation: none
- Verified true: Q5 matches the owner's answer point by point; Q9 is forced by it and changes only who makes the edit; no "by hand" wording left in spec or plan; no private data

**Review 5** — `spec.md` @ `10e41d27` (commit `809aac2`; delta from round 4) · 2026-12-03
- Reviewers: doc-reviewer (delta)
- Findings: 0 blocker, 2 should-fix → fixed: the idea-backlog check now passes citations that also name the slug (matching S21's condition); a failed check is shown to the owner, whose word after seeing it decides. Rejected: none. Dropped in validation: none
- Builder questions: 1 → answered: the search covers tracked files

**Review 6** — `spec.md` @ `67fc3c6d` (commit `725974e`; delta from round 5) · 2026-12-03
- Reviewers: doc-reviewer (delta)
- Findings: 0 blocker, 1 should-fix, 1 nit → fixed: the search covers the checkout only, the session says what it covered and takes the owner's word for unlanded branches; one term for the searched set. Rejected: none. Dropped in validation: none
- Builder questions: 2, minor (my call): the exact pattern of a citation is left to the note's wording, since the owner sees every hit

**Review 7** — `spec.md` @ `414524b1` (commit `2ee5daf`; delta from round 6) · 2026-12-03 — **clean**
- Reviewers: doc-reviewer (delta)
- Findings: 0 blocker, 0 should-fix, 2 nit → fixed after the round: the searched set named "its checkout's tracked files", leaving "records" for the condition; S13 item 2 gains S21's unlanded-branches clause
- After this round: those two wording nits and this record only
