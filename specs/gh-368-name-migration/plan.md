# Plan — #368

Size **M**, one PR, one milestone, on branch `gh-368-name-migration`. Title: `feat: list project and area names that
break the name rule, and warn when one is claimed` (`Fixes #368`; a minor release). Each step builds and passes its
tests, and is pushed as one slice.

1. **The rule** (`internal/session/names.go`): `ValidName`, `NameRule` and the pattern, taken unchanged from #367's
   branch (whose later update from `main` conflicts on this file, since both add it, and keeps `main`'s part);
   `NameProblems(s) []string` (L6), with a test that it is empty exactly when `ValidName` holds. The claim checks of
   that file stay on #367.
2. **The index parser** stays in `cmd/match.go` and gains a form that returns each row's line number beside the
   `project`, whose fields don't change (R1). The command passes the rows to the listing, so it and `cg match` read
   the index with one parser.
3. **Items and proposals** (`internal/namecheck`): entries per checkout, items, N1–N4, L4, L5. `internal/session` gets
   a form of `Checkouts` that takes a longer timeout and reports a git failure (L7: 5 seconds); `Checkouts` keeps its
   behaviour.
4. **References** (`internal/namecheck`): one pass over each file of a checkout for all items (R2–R4, R6–R9), the
   index rows (R1), the share keys with their line (R5), every other checkout's `.cg.json` read through
   `internal/nofollow` too, not `workspace.Detect`, which follows links; the caller's own configuration is the one the
   command has already loaded. Files are opened through `internal/nofollow`; folders are walked without following
   links; the size limit and the unread list (L8).
5. **The command** (`cmd/migrate_names.go`): subcommand of `migrate`, output, exit codes (L1–L3, L9, L10).
6. **Warning and marker:** `runSessionSetContext` after the claim is written (W1–W4); `pausedNotice` (G1, G2).
7. **Docs:** the procedure page, `docs/cg-subcommands.md`, README, help texts.
8. **Manual check** of the procedure (P) against builds of this branch and of #367's branch, in temporary workspaces.

**Tests.** Table tests for the rule, the reasons, the proposals and each reference form (both sides of each: what is
listed and what isn't, such as `todo.md` linked inside the project, `ops` for `Ops`, a longer name with the item's
name as its prefix). Command tests in temporary git workspaces with worktrees: L1–L10, W1–W4, G1–G2, and that a run
leaves `git status` and every file unchanged. Escape characters in a folder name (skipped on Windows, which can't
create one). Links at `projects/`, at a searched file and at a folder: not read through (guard tests, each checked by
removing the guard and seeing the test fail).

**Platforms.** Paths are compared in `/` form; files are read with either line ending; the case-only cases run on all
three. `make check` locally, tests in a Linux container, and `gh workflow run ci.yml --ref gh-368-name-migration`
before the PR opens. No template, hook wrapper or skill changes, so no `go generate`.

**Review.** The author's independent review before the PR opens, repeated until clean, with a security lens: the
command reads files a cloned workspace can plant and prints their names.

## Risks

- **Overlap with #367** (`cmd/session.go`, `internal/session/gate.go`, `names.go`, the docs): expected and small; the
  amendment on #343 says what #367 does with each.
- **Missed references:** the listing says what it doesn't search, and the procedure has the user check the old path.
- **Speed on a large workspace:** one pass per file in each checkout that holds an item, only when the command runs;
  no item, no search.
