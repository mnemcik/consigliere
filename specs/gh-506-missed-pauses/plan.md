# Plan — #506

Size **M**, one pull request: `fix: find or report every pause in another worktree`, `Fixes #506`.

1. **git's list** (`internal/gitx/gitx.go`): `WorktreeList` with `-z`, and today's reading by line as the fallback for an
   older git (R2). Tests for both.
2. **The lookup** (`internal/session/lookup.go`, `aliases.go`): the record's failures (R4), the main checkout (R5), the
   caller's own folder (R6), unclear paths (R3).
3. **Tests.** The cases of A1–A6. The tests that expect today's result for such paths change: two in
   `internal/session/lookup_test.go`, two in `cmd/migrate_names_test.go`. The workspace that `pausedWorktreeRepo` sets up
   gets a `.cg.json`.
4. **Docs** (`docs/cg-subcommands.md`), then A8 by hand.

Before the pull request opens, the branch is updated from `main`: other open work changes `docs/cg-subcommands.md` and
other functions of `gitx.go`.
