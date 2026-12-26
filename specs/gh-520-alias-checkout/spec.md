# Spec — cg finds the landing branch's checkout by the branch git has there (#520)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `6b9c711`.

**The real landing branch** is the local branch that the configured landing branch leads to: the end of the alias when it
is one (a symbolic ref), else the branch itself.

## The change

- **R1** One shared function gives the real landing branch. Wherever cg looks for a checkout of the local landing branch,
  for a rebase of it or for a lock on it, moves it, or reads its last commit through a check that refuses an alias, it
  uses that branch: in `cg worktree land` with the `local` and the `direct-to-main` strategy, when a rename reads the
  landing branch and lands, in the rename's search for files in the way, in the automatic rename's question whether there
  are commits that origin doesn't have, and in the pull at session start. `cg worktree remove` uses the same function
  instead of its own, with the same check of the name and the same results.
- **R2** A landing then treats that checkout as it treats one of an ordinary landing branch: it updates branch and files
  together, or refuses or leaves it alone for the same reasons.
- **R3** A checkout or a rebase is one of the real landing branch WHEN the names are equal, or differ only in letter case
  or in how accented letters are encoded and both lead to the same file of git's (a disk that ignores the difference).
  One shared function says so. Where the disk tells the two names apart, they stay two branches. A branch that matches
  today still does.
- **R4** WHEN the configured branch is an alias of something else than a branch, or git can't follow it, THEN cg moves
  nothing. A `local` landing stops with exit code 6 and says why, before it rebases or makes a branch for a detached
  `HEAD`, so the session's branch is as it was.
  A `direct-to-main` landing has succeeded with its push, and says in a note that the local branch wasn't moved, and why.
  `cg migrate names --apply`, when there is something to rename, stops with exit code 1 and changes nothing, with any
  strategy; the automatic rename doesn't start; the pull at session start does nothing. An alias of a branch that doesn't
  exist is treated as a landing branch that doesn't exist, as today.
- **R5** cg still fetches from and pushes to the configured name at origin. WHEN the checkout's branch has another name
  than the configured one, THEN a note that names `git pull` for catching up says what to pull: `origin` and the
  configured branch's full name. When cg moves a branch that an alias leads to, what that branch tracks stays.
- **R6** `docs/cg-subcommands.md` says it: exit code 6 also for a `local` landing under R4, how to catch up with an alias,
  and that an alias counts as the branch it leads to.
- **R7** WHEN more than one worktree has the real landing branch checked out (git allows a second one through an alias),
  THEN cg moves nothing and says why. A `local` landing stops with exit code 6 and names the worktrees; nothing has landed
  then. A `direct-to-main` landing has succeeded with its push: it leaves the local branch and the checkouts as they are,
  with a note that names them. The pull at session start does nothing.
  ([decided on the issue](https://github.com/mnemcik/consigliere/issues/520#issuecomment-8079941269))

Not changed: which branches count as a session's, `cg worktree create` and `list`, what `remove` does, how a `pr`
landing opens its pull request, the push check, the locks and waits of #501, the other exit codes, and stdout.

**Known limits:**

- The automatic rename under R4 gives the reason it gives today for a branch it can't read.
- On macOS, git can find a branch by another encoding of its accented letters also when the branch has no file of its own
  (after `git gc`, for example). R3 then takes the two names for two branches, so a landing leaves the checkout stale, as
  today. It takes a landing branch with an accent in its name, encoded differently in `.cg.json`.

## Acceptance criteria

Each is a Go test, except A10. A1, A3 to A6, A11, and the rebase in A2 fail without the change; that is shown by a run on the
old code. Parts that say something stays as it was can pass there too, and so does the `Release/x` part of A5.

- **A1** `main` is an alias of `trunk`, which the main checkout has. After a landing that changes one file and adds one,
  the main checkout has both and `git status` shows no change to a tracked file. For `local` and `direct-to-main`, and
  with the alias itself checked out (`HEAD` leads to `main`).
- **A2** In A1's set-up, a `local` landing refuses with exit code 6, and `trunk` hasn't moved, WHEN an uncommitted change
  is in the way, and WHEN a rebase of `trunk` is in progress. A `direct-to-main` landing lands, leaves the checkout with
  uncommitted changes as it is, and its note's command, run after the changes are committed, brings the checkout up to
  date.
- **A3** `main` is an alias of a tag, or of itself through a second alias. A `local` landing refuses with exit code 6, and
  neither the tag nor the session's branch has moved, also when a rebase would have been needed; from a detached `HEAD`
  it makes no branch. (The worktree is made before the alias leads in a circle.) With the tag, a
  `direct-to-main` landing succeeds, gives the note, and the tag hasn't moved; `cg migrate names --apply` fails and
  changes nothing; the pull at session start does nothing.
- **A4** In A1's set-up with a push strategy, the pull at session start brings the main checkout to origin's last commit.
- **A5** On a disk that ignores case, a `local` landing updates the main checkout WHEN `landingBranch` is in another case
  than the branch, and WHEN setting and checkout say `Release/x` but git lists `release/x`. Skipped with a reason where
  the disk tells case apart. There, with two branches whose names differ only in case, a landing on one leaves the
  checkout of the other alone.
- **A6** `main` is an alias of `trunk`. `cg migrate names --apply` lands and updates the main checkout, which has `trunk`,
  for `local` and `direct-to-main`. With the main checkout on another branch and `trunk` in a second one with a file in
  the way, it refuses. The automatic rename starts, for both.
- **A7** `trunk` is checked out nowhere and tracks another branch: a landing moves it, `main` is still an alias of it, and
  `trunk` tracks what it did, for both strategies.
- **A8** The shared functions have tests of their own. The real branch: no alias, one step, two steps, an alias of a
  missing branch, of a tag, a loop, and a name that doesn't exist. The same branch: equal names, another case and another
  encoding of an accent (for a branch with a file), each by what the disk does, and two different names.
- **A9** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
- **A10** The docs say what R6 names.
- **A11** `main` is an alias of `trunk`, which the main checkout has, and a second worktree was made with `main`. A `local`
  landing refuses with exit code 6, and a `direct-to-main` landing succeeds with a note. Both name the two worktrees, and
  `trunk` and the files of both are as they were. Once the second one is on another branch, what the message says to do
  brings the main checkout up to date. The pull at session start does nothing.
