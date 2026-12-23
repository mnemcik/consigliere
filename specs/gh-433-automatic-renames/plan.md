# Plan — #433

Size **L**, three pull requests, one after another, each from `main` after the one before has merged.

| # | Branch | Title | Scenarios | Description says | Size |
|---|---|---|---|---|---|
| A | `gh-433-analysis` (with this folder) | `feat: rename old project and area names with cg migrate names --apply` | A1–A29, S1–S4 | Part of #433 | L |
| B | `gh-433-redo-at-landing` | `feat: land branches made before a project or area was renamed` | B1–B18 | Part of #433 | L |
| C | `gh-433-session-start` | `feat: rename old project and area names at session start` | C1–C14 | `Fixes #433` | M |

**Against #434:** before each pull request, its files are checked against #434's open ones (the spec's table). Whichever
merges second updates from `main`. The wrap skill's generated history is regenerated (`go generate ./cmd`), never merged
by hand.

## Pull request A

1. **Positions.** `internal/namecheck/references.go`: each form also returns where in the line the name is and how it is
   spelled there. The listing prints what it prints today; its tests stay as they are.
2. **The source of files.** The search reads through a small interface: a checkout (today's code) or a commit's tree
   (`git ls-tree -z`, `git cat-file --batch`).
3. **The rename step** (`internal/rename`, new): moves paths, rewrites blobs, writes the record, returns a tree (`git
   update-index --index-info` on a temporary index, `git write-tree`). Rewritten blobs are cached by path and blob. Also
   here: the three new forms (A11), what is left (A15), the link check (A16).
4. **The record** (`internal/rename/record.go`): parse, check, merge, write (A23–A25).
5. **Landing a commit without a worktree** (`internal/worktree/land.go`): a function that takes the repository, the
   commit and the landing strategy, built from the existing pieces (`acquireLandLock`, `advanceLanding`,
   `syncLandingCheckout`, `ghPRCreateOrView`). It never rebases; it reports a landing branch that moved, and the caller
   computes again (A3).
6. **The checkout afterwards** (`internal/rename/tidy.go`): A26–A28.
7. **The command:** flags, IDs, output; a lock in the git folder, the same kind as the land lock.
8. **Docs.**

## Pull request B

1. **The redo** (`internal/worktree/redo.go`, new): the copies, then `git rebase -i --empty=drop --onto <landing tip>
   HEAD` with a sequence editor that puts in cg's own list of `pick` lines (`noop` when it is empty). The list replaces
   what git's settings add, such as autosquash. cg writes the list to a file in the worktree's git folder, and the
   editor command only copies it, with a quoting that works in Git for Windows' shell too. The copies are raw commit
   objects, so message, author and encoding stay; a signature is dropped, and git's rebase signs again where it is set
   to. A copy's parents are the copies of its parents, also of those the branch started from. Merges are left out, as
   today's rebase does. A commit that changed something before the rename step and nothing after it is left out too, and
   so is one that `git rev-list --cherry-pick` drops, asked once for the branch's commits and once for the copies. All
   copies get the landing tip's record.
2. **Landing:** the three strategies call it in place of their rebase, and before the first push. For pull requests, the
   checks of B9, on every push of the branch, with `--force-with-lease=<ref>:<commit>`. Only inside a workspace.
3. **One project, two names** (`internal/session`): a list of aliases, built once from the checkouts and used by
   `findResume`, `HandOver`, `ActiveProjects`, `PausedProjects` and the gate. `Propose` moves to `internal/session`,
   because `namecheck` imports that package.
4. **The wrap skill's sentence,** `go generate ./cmd`.
5. **Docs.**

## Pull request C

1. **The detached start** is taken out of `internal/autoupdate` into a small package that both use.
2. **The check, the run, the wait, the state file** (`internal/rename/auto.go`), and the notices in
   `cmd/session.go`, merged into the hook's one JSON object.
3. **Docs,** and the manual check of C14.

## Tests

- Table tests for each form, both sides: what is rewritten and what isn't (`ops` for `Ops`, a longer name, a URL, CRLF,
  no final newline, `%20`, invalid UTF-8). A property test: for generated workspaces, the rename step changes nothing
  outside the reported places, a second application changes nothing, and no working link breaks.
- Real temporary repositories with worktrees and a bare `origin` for A1–A8 and parts B and C; `gh` is a stub.
- **The central test of B:** random histories on both sides, with and without the rename. The histories include
  merges of the landing branch, several renames, reverts, cherry-picks and aborted attempts. The branch with the rename
  conflicts only where the same history without it conflicts, and the landed files equal the rename step applied to the
  result without it. A commit picked to the landing branch between two renames is left out there and has its own test.
- Interruptions: a failure forced after each step (A4, C5), then a second run.
- Each refusal and each guard of S1–S4: remove the guard, see the test fail, restore it.
- Case-only names run on all three systems. Names Windows can't create are made as git objects.
- C3 with a run that is made slow, and the hook's time measured.

`make check`, tests in a container, and CI on the pushed branch before each pull request opens. Each gets the
independent review with the security lens, repeated until clean, and "Impact on workspaces" filled in.

## Risks

- **A wrong rewrite in the user's files.** Against it: the link check, the list of what is left, one commit to revert,
  and the property test.
- **Claude Code may end the detached run together with the hook** (not verified; C14). The run is then cut off, and the
  next session start tries again; a small workspace may finish within the 5 seconds. If C14 shows this, the owner is
  asked before C opens.
- **Speed at landing:** a branch with many commits in a large workspace. Only Markdown files and `.cg.json` are read,
  each version once. Measured before B opens with 200 commits and 5000 files; the result goes into its description.
- **A run that hangs** (a password or signing window nobody answers): the 10-minute limit, and a lock that ends with the
  process.
- **git's clean-up while a rebase is open:** nothing refers to the copies then. git keeps such objects for two weeks by
  default. After that, continuing can fail; aborting and landing again works.
- **Overlap with #367** (`cmd/session.go`, `internal/session`): #367 is updated after C, by its author, with the
  amendment.
