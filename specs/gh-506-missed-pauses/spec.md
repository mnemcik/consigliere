# Spec — the lookup drops no failure (#506)

Implements the recommendation in [analysis.md](analysis.md). Size **M**. Written against `main` at `d97943b`. It builds
on the spec of #502 (`specs/gh-502-paused-missed/spec.md`) and uses its terms. What an incomplete lookup means for each
command stays as agreed there (R4–R9).

## The change

- **R1** Whatever the lookup reads gives an answer, isn't there, or makes the lookup incomplete with a reason. "Isn't
  there" is a missing file or folder. For a `resume.md` and a `projects` folder, that includes a path of which a part is a
  file.
- **R2** `gitx.WorktreeList` reads `git worktree list --porcelain -z`. A path is then exact, also with a line break in it
  or a space at its end, and is never `Misread`. Only when git doesn't know `-z` (exit code 129; git before 2.36) does cg
  read the list by line, as today. Any other failure is returned. `gitx.WorktreePaths` takes its paths from
  `WorktreeList`, so there is one reading of the list in `internal/gitx`. `sessionWorktree` in `cmd/external.go`, which
  avoids `-z` on purpose and compares against one known path, stays as it is. `gitx.ShowToplevel` removes only git's line
  ending, no longer a space that belongs to the folder's name: otherwise the lookup takes such a workspace for one outside
  its own repository. `internal/githooks` reads the paths it compares with the list the same way: otherwise it no longer
  finds the main checkout when a separate git folder's name ends in a space.
- **R3** A `Misread` path makes the lookup incomplete, also when git's list seems to call the worktree prunable. This can
  only happen with git before 2.36.
- **R4** A record of renames that exists but can't be read or used makes the lookup incomplete. That covers no permission,
  a merge conflict, an empty file, one over the limits, and a link or anything else in place of the file or of its folder
  `.cg`. The reason names the file, once for each checkout whose record is unusable. Which
  checkouts' records are read doesn't change: a record in a checkout that is reached through a link still gives no names
  and no reason. A single entry that cg doesn't understand is skipped, as today.
- **R5** When the main checkout isn't in the folder git lists for it, the lookup is incomplete, and the reason says so with
  that path. That is so when there is no workspace in the folder (`NoWorkspace`), no `.git` either, and git, asked there,
  doesn't call the repository bare. The question is asked with `-c safe.bareRepository=all`, so that a user's setting
  doesn't stop it; any other failure of it counts as "isn't there". With a `.git` in the folder it is
  the main checkout, only without the workspace, and the lookup stays complete. From inside the main checkout nothing
  changes: there cg knows it.
- **R6** When the caller's own `projects` folder can't be listed, the lookup is incomplete for every question, no longer
  only for the list of all paused projects. An error for the `resume.md` that was asked for, in the caller's own checkout,
  is still returned as an error.
- **R7** cg connects a paused folder whose name is in no record with the name it would propose for it. A folder whose
  `resume.md` can't be looked for counts as paused for this. The lookup for the proposed name then meets that folder, and is
  incomplete with the file as the reason. For any other project such a folder changes nothing, as today. Only this step
  treats the error so: `HoldsPaused` itself doesn't change, because `cg migrate names` marks paused folders by it.
- **R8** `docs/cg-subcommands.md` says this where it describes when cg can't look everywhere, and what
  `cg migrate names` doesn't search.

**Changes for other commands, by R2 alone:** `cg migrate names` looks into a worktree whose path ends in a space or has a
line break, and lists what it finds, instead of reporting the worktree as not searched. `--apply` and
the rename at session start, run from another worktree, no longer refuse because the path of the main checkout, or of one
of the landing branch, ends in a space. Run in such a main checkout, both still refuse and change nothing.
`cg worktree list`, `land` and `remove`, and the git hooks, get the whole path where they got a cut one: in a workspace
whose folder name ends in a space, `cg worktree land` works instead of failing. For ordinary paths they behave as today.
One exception: when the main worktree's path has a control character, cg approves no git-hook script and installs no hook,
takes away the approvals that are there, and gives the reason. The list of approved scripts is read by line. The advice
about git hooks no longer takes a main worktree whose name ends in a space for a linked one.

**Not changed:** the texts around a reason, exit codes, stdout formats, the time limits, every template, which names count
as one project, and that `cg migrate names --apply` refuses when a worktree's path has a line break.

**Known limits:**

- A separate git folder that is itself called `.git`, inside a folder that has a workspace of its own: git's answers are
  those of an ordinary repository, so a pause in the real main checkout is still missed without a word. The same goes for
  an ordinary git folder whose `core.worktree` was set by hand to another folder.
- With git before 2.36, a path whose line breaks imitate a whole entry of the list still can't be recognised, and a
  deleted worktree with an unclear path makes the lookup incomplete until `git worktree prune`.
- While the record can't be used, a renamed project that is paused can be listed under both names. The warning says that
  something can be missing.

## Acceptance criteria

Each is a Go test, except A9 and A10. Those that need such a folder name or file permissions are skipped on Windows, and
the latter also for root, with a reason.

- **A1** WHEN the record in the main checkout has the markers of a merge conflict, can't be read, or is a link, and the
  renamed project is paused in another worktree under its old name, THEN asking for the new name gives *unknown* with a
  reason that names the file. WHEN the record is valid or missing, THEN no reason is given.
- **A2** In A1's state, `cg active` shows the pausing session's badge as `paused`, `set-context` with the new name warns
  and releases no badge, and `cg session end` keeps the badge.
- **A3** WHEN the repository has a separate git folder, or is a submodule, THEN the lookup from another worktree is
  incomplete, and the one from the main checkout is complete and finds a pause there. WHEN the repository is bare, or the
  main checkout is on a branch without the workspace, THEN the lookup from another worktree is complete. The question
  whether a folder is a bare repository has a test of its own, on a bare one, a separate git folder and a submodule's: a
  current git already marks the bare one in its list, so the lookup alone wouldn't show that the question works.
- **A4** WHEN a worktree's path ends in a space or has a line break, THEN a pause in it is found, with a complete lookup.
  WHEN that worktree's folder can't be entered, THEN the lookup is incomplete and names it. WHEN it is deleted, THEN the
  lookup is complete.
- **A5** The same as A4 WHEN lines in the path read like git's `HEAD`, `prunable` and `worktree` lines.
- **A6** WHEN the caller's own `projects` folder can be entered but not listed, and a renamed project is paused there under
  its old name, THEN asking for the new name gives *unknown*. A pause under the name asked for is still found. WHEN a
  paused project's folder in another worktree can't be entered, and its name breaks the name rule but is in no record,
  THEN asking for the name cg would propose gives *unknown*, and asking for another project is complete.
- **A7** `gitx.WorktreeList` gives branch, head, and the bare, detached, locked and prunable marks as today. The
  reading by line has tests of its own, with git's output as text, for the paths of A4 and A5. A `Misread` checkout makes
  the lookup incomplete, with and without the prunable mark.
- **A8** In a workspace whose folder name ends in a space, `cg worktree create`, `list`, `land` and `remove` work, the
  landing updates the main checkout, and `list` prints the whole path. In one with a line break, `list` prints it with the
  break replaced, and `create` refuses as today. In both, a lookup from the main checkout is complete and finds a pause in
  another worktree. When the main checkout's folder name ends in a space, `cg migrate names --apply`, run from another
  worktree, lands the rename, and the untracked files in the main checkout move to the new folder. The existing tests of `internal/worktree` and `internal/githooks` pass
  unchanged. `githooks.MainWorktree` gives the main checkout when the name of a separate git folder, of the workspace, or
  of both ends in a space. WHEN the main worktree's path has a control character, THEN no approval is left, no hook is
  installed and the reason is given, in an ordinary checkout and with a separate git folder.
- **A9** By hand, with the built `cg`: `cg active --all`, `set-context`, `start-gate` and `session end` give the result
  named here.

  | Set-up | Result |
  |---|---|
  | Valid record, project paused in another worktree under its old name | The pause is found, no warning |
  | The same, with a merge conflict in the record | Warning that names the file; badge `paused` and kept |
  | The same, with a record that can't be read | The same |
  | Own `projects` folder with mode 0311, pause there under the old name | Warning that names the folder; badge `paused` and kept |
  | Separate git folder, pause in the main checkout, run from a worktree | Warning that names the folder git lists |
  | Submodule, the same | The same |
  | Worktree whose path ends in a space, folder with mode 0000 | Warning that names the folder |
  | Worktree whose path imitates git's `HEAD`, `prunable` and `worktree` lines | The pause is found |

- **A10** Lint and tests pass on Linux, macOS and Windows in CI. The diff touches only `internal/gitx/gitx.go`,
  `internal/session/lookup.go`, `aliases.go` and `lifecycle.go`, `internal/githooks/githooks.go`, `cmd/extension.go` (`inLinkedWorktree`), a comment
  in `internal/rename/places.go`, tests, `docs/cg-subcommands.md`, `docs/extensions.md` and `specs/gh-506-missed-pauses/`.
