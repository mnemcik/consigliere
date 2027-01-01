# Plan — #219

Size **L**, two pull requests, the second from `main` after the first has merged.

| # | Branch | Title | Covers | Description says |
|---|---|---|---|---|
| 1 | `gh-219-auto-sync` (with this folder) | `feat: update a workspace's framework content by itself at session start` | R1–R10, R12–R23, A1–A20 | Part of #219; point 3 of #599 |
| 2 | `gh-219-session-end` | `feat: update a workspace's framework content by itself at session end` | R11, A21–A23 | `Fixes #219` |

## Pull request 1

1. **Notice:** resolve the folder first (#599, point 3), with a test in a linked subfolder. The record gets lists of sections and commits, which a record that replaces it takes over under the notice's lock.
2. **`cg sync`'s work apart from its output:** what `runSync` does between reading the manifest and printing becomes functions that take a folder and return what
   changed, used by the command and by the run. The command's output stays as it is; its tests aren't changed.
3. **What renames and updates share:** the detached start, the wait, the check for unpushed commits, the kinds of failure, "files in the way" with uncommitted changes added,
   and the small state file. Shared as functions; no framework for jobs.
4. **The run** (`internal/autosync`, new, and a hidden command under `cg session`): the lock, the checks, the temporary folder, the commit from git's objects, landing with `CommitLander`, the notice.
5. **Session start:** the checks of R3 to R10, after the renames.
6. **`sync.auto`** in `.cg.json`, kept when cg writes the file.
7. **Docs, and `/cg-sync`.**

## Pull request 2

1. The test of A23 and the real session on macOS, first, with a small build that only starts a process at session end. If a run doesn't survive on one of the systems, that goes to the owner before anything else is built.
2. The start in `cg session end`, with the hook's `reason`.
3. Docs.

## Tests and reviews

- Tests with real git repositories in temporary folders, with a local bare repository as `origin`. Linux in a container; macOS and Windows in CI.
- Each pull request: an independent review until a round is clean, with the security lens (hooks, and code that writes into workspaces).
- By hand on macOS: the check of step 1 above, and before pull request 2 merges a real session end and the next start. Both need a machine with Claude Code signed in, so the maintainer's side does it.
