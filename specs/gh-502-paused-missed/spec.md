# Spec — a failed lookup never reads as "nothing is paused" (#502)

Implements the recommendation in [analysis.md](analysis.md). Size **M**. Written against `main` at `7a50b05`.

## Terms

- **Lookup:** finding `resume.md` files in the workspace's checkouts, the caller's own and those in the other worktrees.
- **Incomplete:** the lookup couldn't look everywhere (R2). It carries a reason.
- **Pause marker:** `"paused": true` in the badge of the session that paused its project.

## The change

- **R1** The lookup returns what it found together with whether it is incomplete. No function in `internal/session`
  returns checkouts or paused projects and drops that. For one project the answer is *paused* (a `resume.md` was found),
  *not paused* (none found, complete) or *unknown* (none found, incomplete).
- **R2** A lookup is incomplete when:
  - a git call it needs fails or runs out of time, or git names a repository that the workspace isn't in;
  - git's path for a worktree can't be read with certainty (`Misread`);
  - the `projects` folder or a `resume.md` in another worktree gives an error other than "doesn't exist".

  An error in the caller's own checkout is handled as today. In the gate, which ignores it today, it makes the lookup
  incomplete.
- **R3** A workspace that isn't in a git repository has a complete lookup: neither its folder nor any folder above it has
  a `.git` entry. cg checks this only after git found no repository.
- **R4** What was found is used and shown also when the lookup is incomplete.
- **R5** `cg session set-context` does one lookup, with a limit of 5 s, for its name warnings, the hand-over and the
  resume notice. When it is incomplete, it prints one warning on stderr: other worktrees couldn't be checked, the
  reason, that the project can be paused there, and to run the command again before starting work. The badge is written
  and the exit code is 0, as today. With *unknown*, no other session's badge is released.
- **R6** `cg active`, in every form, has a limit of 5 s. When the lookup is incomplete, it prints one warning on stderr:
  paused projects can be missing, and the reason. Its stdout format and exit code don't change. With *unknown*, a badge
  with the pause marker is listed as `paused`, whatever its age.
- **R7** `cg session start-gate` keeps the limit of 400 ms. When the lookup is incomplete, it adds a notice after the
  list of paused projects, or in its place when there are none: a paused project can be missing, the reason, and to run
  `cg session set-context` before treating a project as not paused. It is added for every gate template.
- **R8** `cg session end` keeps the limit of 400 ms. With *unknown*, a badge with the pause marker is kept. It prints
  nothing about it, because Claude Code shows this hook's output to the user and nothing was lost.
- **R9** Reasons are in cg's own words (no answer within the limit, git failed, a folder can't be read). A path in one is
  neutralised. Git's own error text isn't printed.
- **R10** `docs/cg-subcommands.md` and the help of `set-context` and `cg active` say this.

Not changed: what `resume.md` is and where it is looked for, the resume notice's text, `cg migrate names`, the rename at
session start, `cg worktree`, every template, and the test helper `pausedWorktreeRepo`.

Known limits:

- A worktree whose folder is missing (deleted, or on a drive that isn't attached) counts as having no pause, as today.
- A badge that R8 keeps although its project was no longer paused stays until `session.pruneDays`, and can be listed as
  `live` within its window. That needs a pause that ended without `set-context`.
- In a git repository on a machine without git, `set-context`, `cg active` and the gate say each time that they couldn't
  check.
- The limits cover only the lookup. Other git calls of these commands have none, as today.

## Acceptance criteria

Each is a Go test, except A9 and A10.

- **A1** WHEN git runs out of time, or fails in a folder that has `.git`, THEN the lookup is incomplete with a reason,
  and the caller's own `resume.md` is still found.
- **A2** WHEN the workspace isn't in a git repository, THEN the lookup is complete and none of the four commands prints
  anything new.
- **A3** WHEN `projects` in another worktree can't be read, THEN the lookup is incomplete, names that folder, and still
  finds a pause in a third worktree. Skipped on Windows and for root, with a reason. WHEN that worktree's folder is
  missing, THEN the lookup is complete.
- **A4** `set-context` with an incomplete lookup writes the badge, prints R5's warning once, exits 0 and leaves the
  pausing session's badge in place. Run again with a complete one, it releases that badge and prints the resume notice.
  A pause in its own checkout is printed also when the lookup is incomplete.
- **A5** `set-context` lists the worktrees once.
- **A6** `cg active`, `--slugs`, `--json` and `--all` with an incomplete lookup exit 0 with R6's warning on stderr only.
  A marked badge is `paused`, also when it is older than its window, and isn't in `--slugs`. A badge without the marker
  is listed as today.
- **A7** The gate with an incomplete lookup has R7's notice once, with the built-in and with a workspace's own template,
  next to the paused projects it did find. With a complete one its text is what it is today.
- **A8** `cg session end` with an incomplete lookup keeps a marked badge and prints nothing; it deletes a clean badge
  without the marker. With a complete lookup and no `resume.md` it deletes the marked badge, as today.
- **A9** The table in the analysis, run again with the slowed git: the two commands with 5 s give the normal result, the
  gate prints its notice and the badge stays. With git calls that take 6 s each, the first two warn.
- **A10** Lint and tests pass on Linux, macOS and Windows in CI. The diff touches only `internal/session/`,
  `cmd/session.go`, `cmd/active.go`, tests in `cmd/`, `docs/cg-subcommands.md` and `specs/gh-502-paused-missed/`.
