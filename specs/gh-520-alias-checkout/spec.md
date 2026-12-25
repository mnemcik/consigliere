# Spec — cg finds the landing branch's checkout by the branch git has there (#520)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `6b9c711`.

**The real landing branch** is the local branch that the configured landing branch leads to: the end of the alias when it
is one (a symbolic ref), else the branch itself. Its name is spelled as git lists it.

## The change

- **R1** One shared function gives the real landing branch. Wherever cg looks for a checkout of the local landing branch,
  for a rebase of it or for a lock on it, moves it, or asks for its last commit to compare it with origin's, it uses that
  branch: in `cg worktree land` with the `local` and the `direct-to-main` strategy, when a rename lands, in the rename's
  search for files in the way, in the automatic rename's question whether there are commits that origin doesn't have, and
  in the pull at session start.
- **R2** A landing then treats that checkout as it treats one of an ordinary landing branch: it updates branch and files
  together, or refuses or leaves it alone for the same reasons.
- **R3** WHEN the configured name differs from the branch's only in letter case or in how accented letters are encoded,
  and git finds the branch by it (a disk that ignores the difference), THEN the real landing branch is the one git lists.
  Where git tells the two names apart, they stay two branches.
- **R4** WHEN the configured branch is an alias of something else than a branch, or git can't follow it, THEN cg moves
  nothing. A `local` landing stops with exit code 6 and says why. A `direct-to-main` landing has succeeded with its push,
  and says in a note that the local branch wasn't moved, and why. A rename that would land changes nothing, and the pull
  at session start does nothing. A `local` landing branch that doesn't exist gets today's error.
- **R5** cg still fetches from and pushes to the configured name at origin. WHEN the real landing branch has another name,
  THEN a note that names `git pull` for catching up says what to pull: `origin` and the configured branch's full name.

Not changed: which branches count as a session's, `cg worktree create`, `list` and `remove`, a `pr` landing, the push
check, the locks and waits of #501, exit codes, and stdout.

## Acceptance criteria

Each is a Go test. A1 to A6 fail without the change, except where a part says that nothing moves; that is shown by a run
on the old code.

- **A1** `main` is an alias of `trunk`, which the main checkout has. After a landing that changes one file and adds one,
  the main checkout has both and `git status` shows no change to a tracked file. For `local` and `direct-to-main`, and
  with the alias itself checked out (`HEAD` leads to `main`).
- **A2** In A1's set-up, a `local` landing refuses with exit code 6, and `trunk` hasn't moved, WHEN an uncommitted change
  is in the way, and WHEN a rebase of `trunk` is in progress. A `direct-to-main` landing lands, leaves the checkout with
  uncommitted changes as it is, and its note's command, run after the changes are committed, brings the checkout up to
  date.
- **A3** `main` is an alias of a tag. A `local` landing refuses with exit code 6 and the tag hasn't moved. A
  `direct-to-main` landing succeeds, gives the note, and the tag hasn't moved.
- **A4** In A1's set-up with a push strategy, the pull at session start brings the main checkout to origin's last commit.
- **A5** On a disk that ignores case, with `landingBranch` in another case than the branch, a `local` landing updates the
  main checkout. Skipped with a reason where the disk tells case apart. There, with two branches whose names differ only
  in case, a landing on one leaves the checkout of the other alone.
- **A6** In A1's set-up, a rename lands and updates the main checkout, and refuses when a second checkout has `trunk` and
  a file in the way. The automatic rename starts.
- **A7** `trunk` is checked out nowhere: a landing moves it, and `main` is still an alias of it, for both strategies.
- **A8** The shared function has tests of its own: no alias, one step, two steps, an alias of a missing branch, of a tag,
  a loop, and a name that doesn't exist.
- **A9** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
