# Plan — #506

Size **M**, one pull request: `fix: find or report every pause in another worktree`, `Fixes #506`.

1. **git's list** (`internal/gitx/gitx.go`): `WorktreeList` with `-z`, and today's reading by line as the fallback for an
   older git (R2). `WorktreePaths` uses it, and `ShowToplevel` keeps a space at the end. Tests
   for these, and those of A8.
2. **The lookup** (`internal/session/lookup.go`, `aliases.go`, `lifecycle.go`): unclear paths (R3), the record's failures
   (R4), the main checkout (R5), the caller's own folder (R6), a folder that can't be entered (R7).
3. **Tests.** The cases of A1–A8. The tests that expect today's result for such paths change: two in
   `internal/session/lookup_test.go`, two in `cmd/migrate_names_test.go`. The workspace that `pausedWorktreeRepo` sets up
   gets a `.cg.json`.
4. **Docs** (`docs/cg-subcommands.md`), then A9 by hand.

The pull request opens after pull requests 534 and 538 have merged, and the branch is updated from `main` first: they
change other parts of `gitx.go` and `docs/cg-subcommands.md`.
