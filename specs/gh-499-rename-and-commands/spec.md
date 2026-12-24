# Spec — extension commands and the automatic rename take turns (#499)

See [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against `main` at `7a50b05`.

**The lock** is the one a rename already holds for its whole run: `cg-rename.lock` in the shared git folder.

## The change

- **C1** These commands take the lock before they read `.cg.json` or any other file of the workspace that they later
  write, and keep it until they end, whether they succeed or fail: `cg extension install`, `update`, `remove` and
  `resolve`; `cg init` when it sets up or re-initialises; `cg sync --apply`; `cg migrate --apply`. One helper takes it
  for all of them. (Finding the workspace's folder reads `.cg.json` too; what a command works with is read after the
  lock is taken.) `cg migrate names --apply` and the rename at session start hold it already and don't change.
- **C2** The lock is that of the repository the workspace is in, also when git's variables (`GIT_DIR` and the like)
  point to another one.
- **C3** WHEN the lock is taken, THEN the command says once on stderr that it waits, and goes on when the lock is free.
  After 60 seconds it stops with exit code 4, names the lock file, and has changed nothing. The text fits every holder,
  not only a rename.
- **C4** WHEN the workspace isn't in a git repository, or git isn't installed, THEN the command runs without a lock, as
  before: cg can't rename there. WHEN the lock can't be taken for another reason, such as a git folder that can't be
  written, THEN the command stops and has changed nothing.
- **C5** `cg init --wizard` takes the lock after the questions are answered, and then reads `.cg.json` again. A wizard
  that is left open blocks nobody.
- **C6** The pull at session start takes the lock only while it moves the checkout, not while it fetches. WHEN it
  doesn't get the lock within 2 seconds, THEN it leaves the checkout as it is and says that the pull was skipped because
  another cg command is working in the workspace, and that the next session start pulls.
- **C7** A rename at session start that can't get the lock in time says nothing and is tried at the next session start.
  This is so already for two renames.
- **C8** The docs say it: exit code 4 in `docs/cg-subcommands.md`, the extension commands in `docs/extensions.md`, and
  the rename in `docs/renaming-projects-and-areas.md`.

Not changed: how `.cg.json` is saved, what an undo puts back, the rename, `cg worktree land`, and commands that only
read.

## Acceptance criteria

- **A1 — a command that succeeds.** A rename is started while `cg extension install` is between its read of `.cg.json`
  and its save. Afterwards the `share` block has the new project name and the extension is recorded. The test fails
  without the fix.
- **A2 — a command that fails.** The same with an install that fails after its first write. Afterwards `CLAUDE.md` links
  to the new folder, and nothing of the extension is left. The test fails without the fix.
- **A3 — every command waits.** For each command in C1: while the lock is held, it changes no file; once the lock is
  free, it finishes. When the wait runs out, it exits with 4 and has changed nothing.
- **A4 — no git.** Each command in C1 that works without a repository today still does.
- **A5 — another `GIT_DIR`.** With `GIT_DIR` set to another repository, the lock is taken in the workspace's own.
- **A6 — the pull.** While the lock is held, a session start leaves the main checkout where it is and gives the notice;
  the next one pulls.
- **A7** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
