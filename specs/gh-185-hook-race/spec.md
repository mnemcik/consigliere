# Spec — one run at a time installs or removes git hooks (#185)

See [analysis.md](analysis.md). Size **M**, one pull request ([plan.md](plan.md)). Written against `main` at `7a50b05`;
built on the lock code of #499 once that has merged.

"The check" is what `githooks.Ensure` does: bring the dispatchers in the repository's hooks folder and the
approved-scripts list (`cg-hooks.allow`) in line with the approved scripts.

## The change

- **R1 One at a time.** The check holds the lock `cg-hooks.lock` in the shared git folder from before it reads
  `.cg.json`, the extensions' sources and the hooks until it is done. While cg holds it, it takes no other lock and runs
  no git command that starts a hook.
- **R2 Busy.** WHEN another run has the lock, THEN the check waits without a message, for 5 seconds at most, and at
  session start never past 22 seconds after the hook began (Claude Code ends the hook at 30). It always tries once, also
  when no time is left. If it doesn't get the lock it changes nothing and warns that another cg command is working on the
  git hooks, and that the next session start checks them again.
- **R3 No lock possible.** WHEN the lock can't be taken for another reason (a git folder that can't be written, a file
  system without locks), THEN the check runs without it, as today, and finishes no half-done move (R5). If it changed
  something it warns that it wasn't protected against another cg command.
- **R4 "Couldn't find out" is never an answer.** cg compares a script with its approved id itself, without a `git`
  process. A file that doesn't exist is an answer; a `git` call or a read that fails is not:
  - **The whole check stops** with a warning that names the error, and installs and removes no hook, WHEN this fails:
    reading `.cg.json` (one that isn't valid JSON included) or a script in the workspace, or, once `git worktree list` has
    shown that this is a repository, a `git` call: the main worktree of a separate git folder, the shared git folder,
    `core.hooksPath` (not set only when git exits with 1), the hooks folder, the id of a source script that can be read.
  - **Only that hook is skipped,** with a warning, WHEN `<hook>` or `<hook>.pre-cg` can't be read and the hook has to be
    installed, or `<hook>.pre-cg` exists. Otherwise a hook that can't be read is left alone without a word, as today.

  **The list:** approvals that ended come off it as soon as cg knows what is approved. New ones go on it only once
  `core.hooksPath` is known not to be set. WHEN the check stops before it knows what is approved, or doesn't get the lock
  (R2), THEN the list stays as it is until the next check. As today: a source that is missing or can't be read approves
  nothing, and outside a git repository the check does nothing and says nothing.
- **R5 Moving the user's hook** never leaves a moment without a hook. Installing links it to `<hook>.pre-cg`, then
  replaces `<hook>` with the dispatcher in one step (a hook that is a symbolic link, a broken one too, is renamed first,
  as today). Removing renames `<hook>.pre-cg` over the dispatcher in one step; where there is no `<hook>`, it puts the
  user's hook back without overwriting, as today. WHEN cg holds the lock and both names are one regular file, neither of
  them a symbolic link, THEN an earlier move was cut off, and cg finishes it: installing puts the dispatcher at `<hook>`,
  removing deletes `<hook>.pre-cg`. In every other case with a user's hook at both names, installing stops with today's
  message and removing leaves both.
- **R6 The test** `TestConcurrentEnsureKeepsForeignHook` fails on an error of its parallel calls or of its reads.
- **R7 Docs:** `docs/extensions.md` ("Reconciling") says that one run at a time does this, and what happens when
  cg can't find something out.

Not changed: the dispatcher's text, which scripts are approved, what cg does with `core.hooksPath` set, and the exit
codes of the commands (these are warnings, as today).

## Acceptance criteria

A1 to A4 fail without the fix.

- **A1 — together, first install.** Four checks at once in a repository with a user's own hook: none returns an error,
  the dispatcher is installed, and `<hook>.pre-cg` holds the user's hook. Repeated in new repositories, not only in
  later rounds of one.
- **A2 — install against removal.** Checks that install and checks that remove run at once. After every round the user's
  hook exists with its content, and one more check of either kind brings the state that belongs to it.
- **A3 — a failure on the way.** For each `git` call of the check, made to fail in turn, also with a separate git folder:
  the hooks folder is unchanged, and there is a warning (none when `git worktree list` fails). The same for a `.cg.json`
  that isn't valid. When `core.hooksPath` can't be read, an approval that ended is off the list all the same, and no
  new one is on it. A `<hook>` that can't be read, for a hook no script needs, stops nothing. The next check works.
- **A4 — half-done move.** With `<hook>` and `<hook>.pre-cg` one file: a check that installs puts the dispatcher in place
  and keeps the user's hook; one that removes leaves only `<hook>`. With two different files, or with one name a
  symbolic link to the other, installing changes neither and gives today's message. The same when the
  lock can't be taken.
- **A5 — busy.** While another process holds the lock, a check changes nothing, ends after the wait and warns; with no time left
  it still takes a free lock. When the lock is freed in time, it acts on what `.cg.json` says then, not on what it said when the check started.
- **A6 — no lock possible.** With a lock file that can't be opened: no message when all is in order; otherwise the check
  does its work and warns.
- **A7** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
