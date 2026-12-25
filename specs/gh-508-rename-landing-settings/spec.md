# Spec — a rename goes by the settings as they are after the wait (#508)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `40bb2ec`.

**A rename** is `cg migrate names --apply`, or the one that a session start runs in the background.

## The change

- **R1** A rename takes the workspace's lock first. Only then does it read `.cg.json` for its settings, list the
  worktrees, run its checks and work out how the workspace lands. One function does this for both ways, and gets none of
  it from its callers.
- **R2** Before the lock, a rename only finds the workspace, checks its own arguments, and refuses when the workspace
  isn't in git.
- **R3** WHEN the workspace lands through pull requests after the wait, THEN `cg migrate names --apply` opens a pull
  request, and the background rename does nothing and records nothing.
- **R4** WHEN a check fails after the wait, or `.cg.json` is gone or the workspace's path leads to another folder by
  then, THEN nothing is changed, and the lock is released. The command says why. The background rename keeps the reason
  for the next session start, as for its other failures.
- **R5** `docs/renaming-projects-and-areas.md` says that a rename that waited goes by the settings as they are then.

Not changed: what a rename does once it has begun, the lock and how long it waits, `cg worktree land`, and the list that
`cg migrate names` prints.

## Acceptance criteria

A1 and A2 fail without the fix.

- **A1** `cg migrate names --apply` waits for the lock while `landingStrategy` changes from `direct-to-main` to `pr`.
  Afterwards `main` on `origin` hasn't moved, and the renames are in a pull request.
- **A2** The same with the background rename. Afterwards nothing was pushed, and nothing is recorded.
- **A3** A worktree that is added during the wait, with a project of its own with an old name, is in the command's
  output.
- **A4** `.cg.json` is deleted during the wait: both ways change nothing, and the lock is free afterwards. The same for
  a link to the workspace that leads to another one after the wait, where the platform allows changing it.
- **A5** Outside git, the command refuses at once, as today.
- **A6** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
