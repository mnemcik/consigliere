# Plan — remaining gaps when keeping a worktree's ignored files (#428)

For [spec.md](spec.md). One PR, `fix:`; a commit per step, each building and passing its tests.

1. **Modes and separators** (`internal/keptfiles`): `copyTree` sets directory modes once their contents are copied,
   deepest first, not on Windows (M1 to M3); `Keep` and `Restore` pass each path through `filepath.ToSlash` before
   checking it (B1).
2. **One opened holding root** (`internal/keptfiles`, `keepIgnored` in `cmd/worktree.go`): a type that holds the opened
   root and the current folder name, with keep, move-back and finish methods in place of the path-based `Keep` and
   `Restore`. Opening it does the inside check before creating the root, then again as H1 says (H1 to H3).
3. **Outcome step** (`internal/worktree/remove.go`): `Before` returns both what to run when git refused (today's undo)
   and what to run in every other outcome, a successful removal included. When `Before` succeeds, exactly one of them
   runs, and each closes the holding root's handle. When it returns an error (K7, H2, I5), neither runs: `keepIgnored`
   itself closes the handle, and finishes the folder if this run created it. So no handle is left open on Windows.
4. **Incomplete name** (same files): create under the incomplete name; finish renames and prints. The platform
   `renameAt` takes a source and a destination name, so the final rename is no-replace too. Only for the final rename,
   and only when that call reports no support (`errors.ErrUnsupported`, or `EINVAL`, which Linux returns when the
   filesystem lacks the flag), check that the name is free, then rename. Moving a kept path has no such fallback: it is
   copied, as today. Handles inside the folder are closed before it is renamed. `pruneKeptFiles` lists incomplete
   folders for the warning (I1 to I7).
5. **Same worktree** (same files): record the `.git` file's identity through the opened worktree directory, compare it
   before the move back (S1 to S3). The worktree directory isn't kept open while git runs, as that would block the
   removal on Windows.
6. **Docs** (D1).

## Tests

| Scenarios | Test |
|---|---|
| M1, M2 | Copy forced, a tree with `0755`, `0750` and `0555` directories: modes in the holding folder and after the move back; not on Windows |
| I1, I2 | The folder's name seen from inside a replaced `rename` and from the step that runs git; the final name and the list after success, a K7 stop, a partial git failure and a partial move back; no list after a full move back; a keep that stops with nothing kept gets the final name and today's line; a path whose held copy was only partly deleted (replaced `removeAll`) is listed |
| I5 to I7 | Each of the two names taken beforehand; a final name that appears during the keep isn't replaced; a no-replace rename that fails with `ErrUnsupported`, or with `EINVAL` (replaced function), still ends in the final name; a failing final rename prints the incomplete name and no retention time |
| I3, I4 | An `incomplete-` folder older than 14 days survives `Prune`; through the command, `create` and `remove` both warn |
| S1 to S3 | The worktree directory replaced between keep and move back: nothing moves; the locked-worktree test of K10 still passes; a new `git worktree add` at the same path has another identity |
| B1 | Windows only: `d\n` and `..\x`; elsewhere a file named `d\n` is kept under that name |
| H1 to H3 | The holding root renamed away and its path replaced by a link after opening: files land in the opened directory (not on Windows, where an open root can't be renamed); a function variable run between opening and checking swaps the path, and the keep is refused; today's inside test still passes |

`make check` locally, then CI on the branch for Linux, macOS and Windows before the PR opens.
