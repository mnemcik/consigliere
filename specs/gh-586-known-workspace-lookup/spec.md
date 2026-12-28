# Spec — lookup of known workspaces: what an entry says, and two leftovers (#586)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `014d2e3`. This adds to R3 and
R4 of `specs/gh-309-workspace-trust/spec.md`; its other rules stay.

## The change

- **R1** An entry says what kind of folder it holds, in a third field `kind`: `repository` for a repository's shared git
  folder, `folder` for the workspace's own folder. Two places are the same only when their kinds are equal too. The kind also
  goes into the name of the entry's file, so entries of two kinds don't replace each other.
- **R2** An entry without a kind, or with another value, says nothing. The next session started in that workspace records it
  again.
- **R3** WHEN `PlaceOf` finds the shared git folder of a checkout THEN it takes it only if it is a git folder: it has a `HEAD`
  that isn't a folder, and the folders `objects` and `refs`. Otherwise the workspace's own folder is its place. No git command
  runs for this.
- **R4** `TestSpecialFilesAreNotWaitedFor` runs its cases a second time while the test holds the FIFO open.
- **R5** The comment on `PlaceOf` says that a swap between two lookups needs a process that can write to those folders while cg
  looks, not content planted in advance.
- **R6** `docs/cg-subcommands.md`: "Where it is kept" names `kind`. "The workspace becomes known" says that `cg start` and bare
  `cg` warn when they can't record the workspace, and that the gate says nothing.
- **R7** Only if a run on Windows shows that cg waits for a machine that doesn't answer: a path that a checkout's `.git` or its
  git folder names isn't looked up when it is on a network share or is a device path, unless the checkout is on the same share.
  It then counts as not confirmed. If no run shows it, R7 is left out and the pull request says so.

## Acceptance criteria

- **A1** Two places with the same folder and path and different kinds are different, in both directions, and both can be
  recorded side by side. (R1)
- **A2** An entry without a kind, or with an unknown one, says nothing; after the next record the workspace is known. (R2)
- **A3** `TestPlantedCheckoutIsNotKnown` also covers a shared git folder that isn't a git folder. (R1, R3)
- **A4** The main checkout, linked worktrees, a bare repository's worktrees and a moved repository are known as before. (R3)
- **A5** With the check in `readOpen` removed, the second run of R4 fails on Linux. On macOS it passes either way. (R4)
- **A6** If R7 is in: a test on Windows fails without it, and one shows that a checkout on a share still works. (R7)
- **A7** The tests pass on Linux, macOS and Windows.
