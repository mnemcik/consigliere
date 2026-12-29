# Spec — lookup of known workspaces: what an entry says, and two leftovers (#586)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `014d2e3`. This adds to R3 and
R4 of `specs/gh-309-workspace-trust/spec.md`. R7 is an exception to its R10 ("A worktree that today's check recognises stays
recognised"). Its other rules stay.

## The change

- **R1** An entry says what kind of folder it holds, in a third field `kind`: `repository` for a repository's shared git
  folder, `folder` for the workspace's own folder. Two places are the same only when their kinds are equal too. The kind also
  goes into the name of the entry's file, so entries of two kinds don't replace each other.
- **R2** An entry without a kind, or with another value, says nothing. The next session started in that workspace writes a new
  one beside it.
- **R3** WHEN `PlaceOf` finds the shared git folder of a checkout THEN it takes it only if it is a git folder: it has a `HEAD`
  that isn't a folder, and the folders `objects` and `refs`. Otherwise the workspace's own folder is its place. No git command
  runs for this.
- **R4** `TestSpecialFilesAreNotWaitedFor` runs its cases a second time while the test holds the FIFO open.
- **R5** The comment on `PlaceOf` says that a swap between two lookups needs a process that can write to those folders while cg
  looks, not content planted in advance.
- **R6** `docs/cg-subcommands.md`: "Where it is kept" names `kind`. "The workspace becomes known" says that `cg start` and bare
  `cg` warn when they can't record the workspace, and that the gate says nothing.
- **R7** On Windows, WHEN a checkout's `.git` file, or `commondir` or `gitdir` in the git folder it names, names a path that
  doesn't begin with a drive letter (a network share or a device path), and the folder that holds the file isn't on the same
  share, THEN cg doesn't look that path up, and the checkout counts as not confirmed. The two shares are compared as they are
  written, ignoring case. A relative path stays as it is. One that begins with a single slash or
  backslash and has no drive letter (`\dir`) counts as relative too, as today: cg looks for it below the folder that holds the
  file. Nothing changes on Linux and macOS. The docs name it under "Worktrees", with what else follows from it: such a
  worktree is another workspace for a session of its repository, and `set-context --worktree` and `CG_SESSION_WORKTREE` don't
  take it.
- **R8** cg resolves the links in the path to the git folder that a `.git` file names, before it reads the files there. A
  relative path in `commondir` or `gitdir` then counts from where that folder really is. A folder that doesn't exist names
  nothing, as today.

## Acceptance criteria

- **A1** Two places with the same folder and path and different kinds are different, in both directions, and both can be
  recorded side by side. (R1)
- **A2** An entry without a kind, or with an unknown one, says nothing; after the next record the workspace is known. (R2)
- **A3** `TestPlantedCheckoutIsNotKnown` also covers a shared git folder that isn't a git folder. (R1, R3)
- **A4** The main checkout, linked worktrees, a bare repository's worktrees and a moved repository are known as before. (R3)
- **A5** With the check in `readOpen` removed, the second run of R4 fails on Linux. On macOS it passes either way. (R4)
- **A6** On Windows: a share, the `\\?\` form of one and a device path aren't taken from a local checkout's files; a linked
  worktree whose repository is on the same share is known as before. The first test fails without R7. (R7)
- **A7** A linked worktree with relative paths is known when its repository is. A folder that reaches the repository's git
  folder through a link isn't one of its checkouts. (R8)
- **A8** The tests pass on Linux, macOS and Windows.
