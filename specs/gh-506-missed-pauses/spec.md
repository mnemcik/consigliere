# Spec — the lookup drops no failure (#506)

Implements the recommendation in [analysis.md](analysis.md). Size **M**. Written against `main` at `d97943b`. It builds
on the spec of #502 (`specs/gh-502-paused-missed/spec.md`) and uses its terms. What an incomplete lookup means for each
command stays as agreed there (R4–R9).

## The change

- **R1** Whatever the lookup reads gives an answer, isn't there, or makes the lookup incomplete with a reason. "Isn't
  there" is a missing file or folder, also because a part of the path is a file.
- **R2** `gitx.WorktreeList` reads `git worktree list --porcelain -z`. A path is then exact, also with a line break in it
  or a space at its end, and is never `Misread`. Only when git doesn't know `-z` (exit code 129; git before 2.36) does cg
  read the list by line, as today. Any other failure is returned.
- **R3** A `Misread` path makes the lookup incomplete, also when git's list seems to call the worktree prunable. This can
  only happen with git before 2.36.
- **R4** A record of renames that exists but can't be read or used makes the lookup incomplete. That covers no permission,
  a merge conflict, a file over the limits, and a link in place of the file or its folder. The reason names the file. Which
  checkouts' records are read doesn't change: a record in a checkout that is reached through a link still gives no names
  and no reason. A single entry that cg doesn't understand is skipped, as today.
- **R5** When the main checkout has no workspace where git lists it (`NoWorkspace`), the lookup is incomplete, and the
  reason says so with the path. From inside the main checkout nothing changes: there cg knows it.
- **R6** When the caller's own `projects` folder can't be listed, the lookup is incomplete for every question, no longer
  only for the list of all paused projects. An error for the `resume.md` that was asked for, in the caller's own checkout,
  is still returned as an error.
- **R7** `docs/cg-subcommands.md` says this where it describes when cg can't look everywhere, and what
  `cg migrate names` doesn't search.

**Changes for other commands, by R2 alone:** `cg migrate names` looks into a worktree whose path ends in a space or has a
line break, and lists what it finds, instead of reporting the worktree as not searched. The others get the whole path
where they got a cut one.

**Not changed:** the texts around a reason, exit codes, stdout formats, the time limits, every template, which names count
as one project, and that `cg migrate names --apply` refuses when a worktree's path has a line break.

**Known limits:**

- A separate git folder that is itself called `.git`, inside a folder that has a workspace of its own: git's answers are
  those of an ordinary repository, so a pause in the real main checkout is still missed without a word.
- With git before 2.36, a path whose line breaks imitate a whole entry of the list still can't be recognised, and a
  deleted worktree with an unclear path makes the lookup incomplete until `git worktree prune`.
- While the record can't be used, a renamed project that is paused can be listed under both names. The warning says that
  something can be missing.

## Acceptance criteria

Each is a Go test, except A8 and A9. Those that need such a folder name or file permissions are skipped on Windows, and
the latter also for root, with a reason.

- **A1** WHEN the record in the main checkout has the markers of a merge conflict, can't be read, or is a link, and the
  renamed project is paused in another worktree under its old name, THEN asking for the new name gives *unknown* with a
  reason that names the file. WHEN the record is valid or missing, THEN no reason is given.
- **A2** In A1's state, `cg active` shows the pausing session's badge as `paused`, `set-context` with the new name warns
  and releases no badge, and `cg session end` keeps the badge.
- **A3** WHEN the repository has a separate git folder, or is a submodule, THEN the lookup from another worktree is
  incomplete, and the one from the main checkout is complete and finds a pause there.
- **A4** WHEN a worktree's path ends in a space or has a line break, THEN a pause in it is found, with a complete lookup.
  WHEN that worktree's folder can't be entered, THEN the lookup is incomplete and names it. WHEN it is deleted, THEN the
  lookup is complete.
- **A5** The same as A4 WHEN lines in the path read like git's `HEAD`, `prunable` and `worktree` lines.
- **A6** WHEN the caller's own `projects` folder can be entered but not listed, and a renamed project is paused there under
  its old name, THEN asking for the new name gives *unknown*. A pause under the name asked for is still found.
- **A7** `gitx.WorktreeList` gives branch, head, and the bare, detached, locked and prunable marks as today. The
  reading by line has tests of its own, with git's output as text, for the paths of A4 and A5. A `Misread` checkout makes
  the lookup incomplete, with and without the prunable mark.
- **A8** The eight set-ups of the trial, run again by hand with the built `cg`: each gives the right result.
- **A9** Lint and tests pass on Linux, macOS and Windows in CI. The diff touches only `internal/gitx/gitx.go`,
  `internal/session/lookup.go`, `internal/session/aliases.go`, comments in `internal/session/lifecycle.go`, tests,
  `docs/cg-subcommands.md` and `specs/gh-506-missed-pauses/`.
