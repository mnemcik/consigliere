# Plan — remaining gaps when keeping a worktree's ignored files (#428)

For [spec.md](spec.md). One PR, `fix:`; a commit per step, each building and passing its tests.

1. **Modes and separators** (`internal/keptfiles`): `copyTree` sets directory modes once their contents are copied,
   deepest first, not on Windows (M1 to M3); `Keep` and `Restore` pass each path through `filepath.ToSlash` before
   checking it (B1).
2. **One opened holding root** (`internal/keptfiles`, `keepIgnored` in `cmd/worktree.go`): a type that holds the opened
   root and the current folder name, with keep and move-back methods in place of the path-based `Keep` and `Restore`.
   Opening it does the inside check before creating the root, then again on the opened directory (`os.SameFile` with
   the resolved path) (H1 to H3). The handle is closed when the removal is over.
3. **Incomplete name** (same files): create under the incomplete name, rename at the end of the keep, list incomplete
   folders for the warning in `pruneKeptFiles` (I1 to I5).
4. **Same worktree** (same files): record the `.git` file's identity through the opened worktree directory, compare it
   before the move back (S1 to S3). The worktree directory isn't kept open while git runs, as that would block the
   removal on Windows.
5. **Docs** (D1).

## Tests

| Scenarios | Test |
|---|---|
| M1, M2 | Copy forced, a tree with `0755`, `0750` and `0555` directories: modes in the holding folder and after the move back; not on Windows |
| I1, I4, I5 | The folder's name seen from inside a replaced `rename`, after success and after a K7 stop; an existing final name; a failing final rename |
| I2, I3 | An `incomplete-` folder older than 14 days survives `Prune`; through the command, `create` and `remove` both warn |
| S1 to S3 | The worktree directory replaced between keep and move back: nothing moves; the locked-worktree test of K10 still passes; a new `git worktree add` at the same path has another identity |
| B1 | Windows only: `d\n` and `..\x`; elsewhere a file named `d\n` is kept under that name |
| H1 to H3 | The holding root's path swapped for a link after opening: files land in the opened directory; a mismatch at opening is refused; today's inside test still passes |

`make check` locally, then CI on the branch for Linux, macOS and Windows before the PR opens.
