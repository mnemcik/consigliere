# Spec — cg names the landing branch in full (#454)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `8fb4613`.

**The landing branch** is the branch that sessions land onto. **This clone's copy** of it is
`refs/remotes/origin/<branch>`.

## The change

- **R1** cg names the landing branch by its full ref name wherever it reads, fetches, pushes or moves it: in
  `cg worktree create`, `list` and `land`, in the update of the main checkout at session start, and when it lands
  renames. A tag or another branch with a similar name is never taken for it. One shared place makes these names.
  `cg share` does the same for the branch it publishes to.
- **R2** WHEN this clone has no copy of the landing branch, THEN `create` and `land` stop with an error that says so
  where they need it, before they create a branch or push. That replaces the error they stop with today. What works
  without the copy today still works: attaching a paused branch, attaching a branch with `--force`, and landing through a
  pull request. `list` shows the number of commits ahead as unknown, as today.
- **R3** Messages still say `origin/<branch>`. A git command that cg prints for the user to run has the full name.
- **R4** A new session branch still tracks the landing branch at origin, as today.
- **R5** cg reads the name of a branch from git by its full ref name, and exactly as git prints it.
- **R6** What has landed is judged by the history the commits themselves record. Local settings that make git show
  another history don't count.
- **R7** cg never removes the landing branch, and every alias of it (a symbolic ref) counts as the landing branch.
  `cg worktree remove` changes nothing then and exits 2.

Not changed: the strategies, the retries of a landing, what counts as landed after a squash merge, and the settings in
`.cg.json`.

## Acceptance criteria

A1 to A3 fail without the change; that is shown by a run on the old code.

- **A1** The repository has a tag `origin/<landing branch>` at another commit. `create` starts the new branch at the
  landing branch's last commit and reports the unlanded commits of an existing worktree and of a branch without one;
  `list` counts the commits ahead of the landing branch; the update at session start brings the main checkout to it.
- **A2** With the same tag, `land` succeeds, also when its first push is rejected because the landing branch moved. The
  work is on the landing branch at origin afterwards, on top of what was there, and the main checkout has it.
- **A3** origin has a tag with the landing branch's own name, at an older commit. `create` starts at the branch's last
  commit, and `land` lands. The tag doesn't move.
- **A4** This clone has no copy of the landing branch, and a tag has the copy's whole name. A new session with `create`,
  and `land` with a push to the landing branch, stop with the error of R2, and nothing was created or pushed. Attaching a
  paused branch, attaching a branch with `--force`, and `land` through a pull request work.
- **A5** After `create`, the new branch tracks the landing branch at origin.
- **A6** Tests cover R5, R6 and R7.
- **A7** With a tag `origin/<branch>` in the share repository, `cg share` publishes on top of the branch.
- **A8** The existing tests pass on Linux, macOS and Windows. None is removed or weakened, except where one expects a
  short name in a git command.
