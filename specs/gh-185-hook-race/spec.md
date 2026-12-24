# Spec — one run at a time installs or removes git hooks (#185)

See [analysis.md](analysis.md). Size **M**, one pull request ([plan.md](plan.md)). Written against `main` at `7a50b05`;
built on the lock code of #499 once that has merged.

"The check" is what `githooks.Ensure` does: bring the dispatchers in the repository's hooks folder and the
approved-scripts list (`cg-hooks.allow`) in line with the approved scripts.

## The change

- **R1 One at a time.** The check holds the lock `cg-hooks.lock` in the shared git folder from before it reads
  `.cg.json`, the extensions' sources and the hooks until it is done. While cg holds it, it takes no other lock and runs
  no git command that starts a hook.
- **R2 Busy.** WHEN another run has the lock, THEN the check waits without a message, for 5 seconds at most. After that it
  changes nothing and warns that another cg command is working on the git hooks, and that the next session start checks
  them again.
- **R3 No lock possible.** WHEN the lock can't be taken for another reason (a git folder that can't be written), THEN cg
  looks without changing anything. If all is in order it says nothing; otherwise it warns with the reason.
- **R4 A failed `git` call is never an answer.** cg compares a script with its approved id itself, without a `git`
  process. WHEN a `git` call the check needs fails (the id of a source script that can be read, `core.hooksPath`, the
  git folders), THEN the check changes nothing and warns with git's error. An approval that ended then stays on the list
  until the next check. `core.hooksPath` counts as not set only when git says so (exit code 1). As today: a source that
  is missing or can't be read approves nothing, and outside a git repository the check does nothing and says nothing.
- **R5 Moving the user's hook aside** never leaves a moment without a hook: cg links it to `<hook>.pre-cg`, then
  replaces `<hook>` with the dispatcher in one step. (A hook that is a symbolic link is renamed, as today.) WHEN both
  names are already the same file, THEN cg finishes the move. When they are two different files it stops with today's
  message.
- **R6 The test** `TestConcurrentEnsureKeepsForeignHook` reports the errors of its parallel calls and of its reads.
- **R7 Docs:** `docs/extensions.md` ("Reconciling") says that one run at a time does this, and what happens after a
  failed `git` call.

Not changed: the dispatcher's text, which scripts are approved, what cg does with `core.hooksPath` set, and the exit
codes of the commands (these are warnings, as today).

## Acceptance criteria

A1 to A4 fail without the fix.

- **A1 — together, first install.** Four checks at once in a repository with a user's own hook: none returns an error,
  the dispatcher is installed, and `<hook>.pre-cg` holds the user's hook. Repeated in new repositories, not only in
  later rounds of one.
- **A2 — install against removal.** Checks that install and checks that remove run at once. After every round the user's
  hook exists with its content, and one more check of either kind brings the state that belongs to it.
- **A3 — a failing `git`.** For each `git` call of the check, made to fail in turn: the hooks folder and the list are
  unchanged, and there is a warning (none where git can't say that this is a repository). The next check works.
- **A4 — half-done move.** With `<hook>` and `<hook>.pre-cg` the same file, the check installs the dispatcher and keeps
  the user's hook. With two different files it changes neither and gives today's message.
- **A5 — busy.** While another process holds the lock, a check changes nothing, ends after the wait and warns. When the
  lock is freed in time, it acts on what `.cg.json` says then, not on what it said when the check started.
- **A6 — no lock possible.** With a lock file that can't be opened: no message when all is in order; a warning and no
  change otherwise.
- **A7** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
