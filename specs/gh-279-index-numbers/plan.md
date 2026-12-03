# Plan — #279

Two PRs into `main`, one per release ([spec Q7](spec.md#q7)). An independent review after each milestone and a
final round over each whole PR. `make check` passes at every milestone commit. Every new test that covers a
behaviour change fails on today's parser before its change.

Windows: the change is text parsing and template text; no paths, modes, locks or processes are added (CONTRIBUTING
"Supported platforms"). CRLF is covered by tests (S8) that build their input with explicit `\r\n`, not by the
checkout's line endings.

## PR 1 — release 1 (branch `gh-279-index-numbers`)

Title: `feat: read the project index by column name; index rows are identified by slug`. Description: purpose,
approach, "Impact on workspaces" as spec A5, the calls made within the agreement, `Part of #279 (release 1 of 2)`
([Q7](spec.md#q7)), how it was tested.

### M1 — header-aware parser

Scenarios: S1–S11.

- `cmd/match.go` `parseProjectIndex`: per table, decide the mode from the table's first line.
  - New helper `projectColumns(cells []string) (idx [4]int, ok bool)`: trimmed, `strings.EqualFold` against
    `Project`, `Status`, `Areas`, `Folder`; first occurrence wins; `ok` only when all four are found (S4, Q1).
  - Named header: remember the indices and the minimum cell count (`max(idx)+1`); skip rows until the separator
    (cell 0 contains `---`, as today, checked before any cell-count check, S7); read data rows by index, skipping rows shorter than the minimum (S5).
  - Otherwise: today's code path for that table, unchanged (rows `< 5` cells skipped, first remaining row is the
    header, cells 1–4) (S6).
  - State resets at every non-table line, as today, so each table picks its own mode (S9). The `## ` section
    tracking is untouched.
  - Update the two comments that describe the row pattern (`:184-185`, `:222`).
- Tests in `cmd/match_test.go` (table-driven, one `t.Run` per case, input written with `os.WriteFile` from string
  literals):
  - today's template shape, both tables, LF and CRLF (S3, S8);
  - four columns without `#`, both tables, LF and CRLF (S2, S8);
  - reordered columns with extra ones before, between and after (`| Folder | Priority | Project | Areas | Status |`)
    (S1);
  - lower- and upper-case header names (S1);
  - duplicate `Status` column (S4);
  - short data row under a named header, rows after it still read (S5);
  - unnamed five-column header read by position; unnamed four-column table yields nothing; header with three of
    the four names falls back (S6, Q1);
  - alignment separator `|:---|---:|`, and a separator with fewer cells than a six-column named header (S7);
  - one file with a `#` table and a four-column `## Standing Commitments` table: rows and sections (S9);
  - empty file and a file with no table yield no projects and no error (S11).
- `cmd/status_test.go`: `projectsSummary` on a four-column two-table index counts total, active and standing (S10).
- `cmd/match_test.go`: `runMatch` (or the command)  on a four-column index prints `MATCH` for an exact name
  (S10).
- `cmd/share_test.go`: `indexedProject` and `indexedSlugs` find a project in a four-column index (S10).
- Mutation checks (not committed): read cells 1–4 unconditionally → the S1/S2/S9 tests fail; remove the fallback →
  the S6 test fails; drop the short-row check → the S5 test fails or panics.

### M2 — rules for sessions

Scenarios: S12–S16.

- `templates/workspace/CLAUDE.md`: the S12 bullet after `:312`, inside the `conventions` section.
- `templates/notes/project-structure.md`: the S13 section between "Projects With No Finish Line" and "Creating a New
  Project"; step 4 pointer (S14).
- `templates/notes/idea-to-project-workflow.md`: step 1 pointer (S14).
- Check: `git grep -F '<!-- cg: index numbering kept deliberately -->' templates/` finds exactly the two places
  (S16); no new `projects/TODO.md` or `ideas/BACKLOG.md` in the added lines (S15, `git diff -U0 | grep '^+'`).
- `go test ./...` (embed, sync and template tests). No `go generate`: notes and `CLAUDE.md` sections are not in the
  claude-file history.

### Before opening

- Final independent review over the whole PR; CI on the pushed branch (`gh workflow run ci.yml --ref
  gh-279-index-numbers`) since the parser is text handling that CRLF can change.
- After the agreement and before or with PR 1: a comment on #270 per [Q3](spec.md#q3).

## PR 2 — release 2 (new branch from `main`, after R1 is published)

Opened only once a published release contains PR 1 ([Q6](spec.md#q6)); that version is R1 in the text below.
Title: `feat: cg init creates the indexes without the # column`; `Fixes #279`.

### M3 — templates and note

Scenarios: S17–S22.

- `cmd/init.go`: `indexProjectsTODO` both tables `| Project | Status | Areas | Folder |` /
  `|---------|--------|-------|--------|`; `indexIdeas` `| Idea | Status | Areas | Tags | One-liner |` /
  `|------|--------|-------|------|-----------|` (S17, S18).
- `templates/notes/project-structure.md`: the S21 sentences in the S13 section, and item 5's "the one that brought
  this note" replaced, both with R1's version filled in.
- Tests: `cmd/init_test.go` reads both created indexes and checks the header lines (S17, S18) and that an existing
  index is left unchanged (S19, if not already covered); one test appends a row to the created project index and
  runs `parseProjectIndex` and `projectsSummary` on it (S20).
- Final independent review over the PR; CI as PR 1.

## Release notes

Both are `feat:`, so release-please lists them by their titles; no hand-written release text.

## Not done here

#270's warning and content check; an allocator; land-time auto-resolve; any migration of existing indexes
(spec "Out of scope").
