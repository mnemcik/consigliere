# Spec — extension commands and the automatic rename take turns (#499)

See [analysis.md](analysis.md). Size **M**, delivered as one pull request ([plan.md](plan.md)). Written against `main`
at `7a50b05`.

**The lock** is the one a rename already holds for its whole run: `cg-rename.lock` in the shared git folder.

## The change

- **C1** These commands take the lock before they read the workspace files they work with, and keep it until they end,
  whether they succeed or fail: `cg extension install`, `update`, `remove` and `resolve`; `cg init` when it sets up or
  re-initialises; `cg sync --apply`; `cg migrate --apply`. One helper takes it for all of them. (Finding the workspace's
  folder reads `.cg.json` too; that read is only for finding it.) `cg migrate names --apply` and the rename at session
  start hold the lock already.
- **C2** The lock is that of the repository the workspace is in, also when git's variables (`GIT_DIR` and the like)
  point to another one.
- **C3** WHEN another process has the lock, THEN the command says once on stderr that it waits, and goes on when the
  lock is free. After 60 seconds it stops with exit code 4 and has changed nothing. The text says that another cg command
  is working in this workspace, and that the lock ends with that command, so no file has to be deleted. A rename that
  waits says the same.
- **C4** WHEN the workspace isn't in a git repository, or git isn't installed, THEN the command runs without the lock and
  says nothing: cg can't rename there. WHEN the lock can't be taken for a reason other than C3 (a git folder that can't
  be written, a repository git refuses to use), THEN the command warns on stderr that it isn't protected against a rename
  or another cg command at the same time, and runs as today.
- **C5** `cg init` first checks for an existing workspace without the lock, so where it only says that there is one, it
  waits for nothing. Otherwise it takes the lock, with `--wizard` after the questions are answered, and then reads
  `.cg.json` and checks again. A wizard that is left open blocks nobody.
- **C6** The pull at session start tries the lock once, without waiting, before it looks at the checkout, and keeps it
  until the pull is done. WHEN another process has it, THEN nothing is fetched or moved, and the session start says that
  the pull was skipped because another cg command is working in the workspace, and that the next session start tries
  again. WHEN the lock can't be taken for another reason, THEN it pulls as today.
- **C7** While cg holds this lock or the lock of a landing (`cg-land.lock`), the processes it starts, git hooks for
  example, carry a mark in their environment. A command of C1 with the mark tries the lock once: it takes it when it is
  free. When it is not, it doesn't wait: it gives the warning of C4 on stderr and goes on without the lock. The mark
  changes nothing for a rename or for the pull.
- **C8** A rename at session start that can't get the lock in time says nothing and is tried at the next session start,
  as already for two renames.
- **C9** The docs say it: exit code 4 in `docs/cg-subcommands.md`; the extension commands in `docs/extensions.md`; in
  `docs/renaming-projects-and-areas.md` that these commands and a rename take turns, and the repair for an old name that
  came back in another way (commit and land it, then `cg migrate names --apply`).

Not changed: how `.cg.json` is saved, what an undo puts back, what a rename does once it has the lock, `cg worktree
land`, and commands that only read.

## Acceptance criteria

A1 and A2 fail without the fix.

- **A1 — a command that succeeds.** A rename is started while `cg extension install` is between its read of `.cg.json`
  and its save, in a workspace that lands locally. When both have ended, the extension is recorded and no landed rename
  is overwritten. After the extension's changes are committed and the next session start has run, `.cg.json` has both
  the extension and the new project name in `share`.
- **A2 — a command that fails.** The same with an install that fails after its first write. When both have ended,
  `CLAUDE.md` links to the new folder, the `share` block has the new name, and nothing of the extension is left.
- **A3 — the other order.** An install started while a rename has the lock ends with both changes in the main checkout.
- **A4 — every command waits.** For each command in C1: while the lock is held, it changes no file; once the lock is
  free, it finishes. When the wait runs out, it exits with 4 and has changed nothing.
- **A5 — no lock possible.** Outside a git repository each command that works there today still does, without a warning.
  With a lock file that can't be opened, a command warns and does its work.
- **A6 — another `GIT_DIR`.** With `GIT_DIR` set to another repository, the lock is taken in the workspace's own.
- **A7 — the pull.** While the lock is held, a session start leaves the main checkout where it is and gives the notice
  at once; the next one pulls.
- **A8 — a git hook.** A `post-merge` hook that runs a command of C1 finishes without waiting: under a rename, under the
  pull at session start, and under a local landing while a rename waits for that landing. A command with the mark still
  takes the lock when it is free, and warns when it goes on without it.
- **A9** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
