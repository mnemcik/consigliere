# Plan — #434, #261, #339, #113

Four pull requests, each from `main` after the ones it needs have merged. 1 and 2 both change `remove.go`, so they go one
after the other, in either order.

| # | Branch | Title | Scenarios | Description says | Size | Needs |
|---|---|---|---|---|---|---|
| 1 | `gh-434-decide-ignored-files` (with this folder) | `feat: cg worktree remove recognises squash-merged branches` | A1–A11 | `Fixes #339`, part of #434 | M | – |
| 2 | `gh-434-ignored-guard` | `feat: list a worktree's ignored files and refuse to delete unclear ones` | B1–B14 | Part of #434 | M | – |
| 3 | `gh-434-wrap-rule` | `feat: the wrap cleans up what is safe and asks once about the rest` | C1–C16, H1–H14 | `Fixes #434`, `Fixes #261`, `Fixes #428` | M | 1, 2 |
| 4 | `gh-113-backup-branch` | `fix: delete a pause's backup branch once its work has landed` | D1–D6 | `Fixes #113` | S | 1 |

**Every pull request:** each new test fails before its change; each refusal also gets a mutation check (remove the guard,
see the test fail, restore). `make check` passes; CI runs on the pushed branch before the pull request opens, because
paths, file types and open files differ per platform. "Impact on workspaces" is filled in. Independent review before
opening. Open #436 also changes `internal/gitx/gitx.go`: whichever merges second updates from `main`.

## Pull request 1

- `internal/worktree/landed.go` (new): says how the branch landed (ancestor, commit, merged head) or that it didn't. It
  reads `git rev-list --first-parent --parents` for the candidates and
  `git diff-tree --stdin -r -z --raw --no-renames --no-abbrev --ignore-submodules=none` for the branch's commits, the net
  change and the candidates, and follows the versions of the branch's paths from *F* forward. Commits go in on stdin and
  paths are compared in Go, so no command line grows with the branch.
- `internal/gitx`: a `Run` variant with stdin.
- `internal/worktree/remove.go`: uses it in place of `IsAncestor`; `Options` gets `MergedHead`.
- `cmd/worktree.go`: `--merged-head`, help text.
- `templates/skills/wrap/SKILL.md`: the squash-merge case only; `go generate ./cmd`.
- `docs/cg-subcommands.md`: the check and the flag.
- The deciding part is a pure function over versions, so a test can run it over random histories (combined merges included) and compare it with what
  really landed, as the prototype did.
- Tests: A1–A11 and that one in `internal/worktree/landed_test.go`, the flag and messages in `cmd`. File-mode cases set the mode in
  git's index, so they run on Windows too.

## Pull request 2

- `internal/ignored` (new): classifies a worktree's ignored paths against the main checkout (B2–B5). It walks with `Lstat`
  and checks each parent directory in the main checkout for links. It compares sizes first, and reads only files that
  exist in both.
- `internal/gitx`: the lock state in `WorktreeList`; whether a worktree has a submodule that B6 refuses; ignored paths
  listed without taking git's optional locks, and grouped as the spec's Terms say.
- `internal/worktree/remove.go`: the check runs in the existing step right before the deletion.
- `cmd/worktree.go`: `worktree ignored`, `--check-ignored`, `--discard` (repeatable, no comma splitting; on Windows `\`
  is accepted), the lists.
- `docs/cg-subcommands.md`: the command, the flags and the classes.
- Tests: B1–B14; links and special files are skipped on Windows where they can't be created, with the reason.

## Pull request 3

- `templates/skills/wrap/SKILL.md`: Phase 8 rewritten by part C, its worktree, branch and scratch-file sections in one
  order; the mode table, Phase 7's hand-over and the summary examples match it. `go generate ./cmd`.
- `cmd/worktree.go`: `--keep-ignored` becomes the alias (C14); `keepIgnored` goes.
- `internal/keptfiles`: only the root, the folder-name pattern and `Prune` stay, with a comment that they can go after
  the next major version. `move_*.go`, `Keep`, `Restore`, the copy fallback and their tests go, and so does the undo step
  in `remove.go`. `go mod tidy`.
- `docs/cg-subcommands.md`: "Keeping ignored files" is replaced by what the wrap does and how old folders expire.
- Tests: C14, C16; the old `--keep-ignored` tests go or are turned around.
- By hand: H1–H14, one wrap run each, in throwaway repositories with the built `cg` and the changed skill. The results go
  into the pull request's description.
- **Impact:** the skill shows as drifted where a workspace edited it. Until a workspace syncs, its old wrap keeps a
  worktree with unclear ignored files and says why. A new skill with an older cg gets an unknown-flag error, and the
  worktree stays.

## Pull request 4

- `internal/worktree/backup.go` (new): the conditions and the deletion of part D. The tip and the reflog are read before
  the branch is deleted; `git ls-remote origin refs/heads/session/<slug>` runs after it, then a push that deletes the ref
  with `--force-with-lease=<ref>:<commit>`.
- `cmd/worktree.go`: passes whether the repository is the session's own workspace, and the prefix; help text.
- `docs/cg-subcommands.md`; one line in the skill's summary about a deleted backup branch; `go generate ./cmd`.
- Tests: D1–D6 with a bare `origin` in a temporary directory; the "just before" case of D2 calls the deletion with an
  outdated commit.
- **Impact:** the first remote deletion cg does. It is limited to `session/<slug>`, to commits the local branch had, and
  to workspaces that land through `origin`. The push runs the user's git hooks, as cg's landing push does.
