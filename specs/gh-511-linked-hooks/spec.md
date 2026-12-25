# Spec — git hooks that are links (#511)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `16251aa`.

"The user's hook" is the file cg keeps as `<hook>.pre-cg`. "Link" means a symbolic link.

## The change

- **R1 Follow the links.** WHEN there is a `<hook>.pre-cg` for the name the dispatcher was started by, THEN that is the user's
  hook, as before, also when `<hook>` is a link. Otherwise the dispatcher looks for the user's hook beside the file it
  really is, after following the links from that name. WHEN the hook found is, or leads to, another dispatcher of cg's,
  THEN it goes on to the hook kept beside that one, and so on.
- **R2 Always ends.** WHEN the links go round in a circle or lead only back to a dispatcher, THEN there is no user's
  hook: the dispatcher prints nothing about it and goes on with the approved scripts.
- **R3 The rest as today.** The user's hook runs once, first, with the hook's arguments and input, and its exit code
  counts. Approved scripts are those of the hook git started, never those of the hook it links to. A dispatcher that
  isn't reached through a link behaves exactly as before. Still no temporary file (#500).
- **R4 No link to itself.** WHEN cg removes a dispatcher, or finds no `<hook>`, and `<hook>.pre-cg` is a link that leads to
  `<hook>`, directly or through other links, THEN it deletes that link instead of renaming it. Every other link is put
  back unchanged.
- **R5 Docs:** `docs/extensions.md` says that a hook that is a link to another hook keeps running, that such a hook sees
  the name of the file it is kept as, and that a copy instead of a link avoids that.
- **R6 No endless start.** A script shared through a link can start the other hook itself. Because it sees the name of the
  file it is kept as (R5), it can start that hook again and again. WHEN a user's hook reached through a link is to run
  inside more than 10 such runs, THEN the dispatcher doesn't start it, says so in one message that names the hook and the
  way out, and exits 1. It counts in the environment variable `CG_LINKED_HOOKS`. Hooks that aren't reached through a link
  are neither counted nor stopped.

Not changed: which scripts are approved, the dispatcher's first two lines and its other messages, the user's own links (R4 apart),
and what happens when a user's hook is at both names.

## Acceptance criteria

A1 and A3 fail without the fix.

- **A1 Links.** The user's `pre-commit` prints its arguments and input and exits 3. `pre-push` is a link to it: relative,
  absolute, through a folder, and through a second hook that is a link. Whichever of the hooks cg took over, one or all,
  starting `pre-commit` or `pre-push` runs the user's code exactly once with the arguments and input, and exits 3. Only
  the scripts of the hook that was started run.
  WHEN `pre-push` is a link to a dispatcher and also has its own `pre-push.pre-cg`, starting `pre-push` runs that one only,
  both when a hook is kept beside the target and when none is.
- **A2 Put back.** When the scripts are gone, every link and the user's file of A1 are as they were.
- **A3 A link that leads back,** directly and through another link, with a dispatcher installed and with no hook at all:
  after a check that removes, neither name exists, and the next check that installs works.
- **A4 Circle.** With a kept link that leads back to its dispatcher, and with two kept links that lead to each other's
  hooks, starting the hook ends, prints nothing and runs the approved script.
- **A5 No endless start.** A script shared by `pre-commit` and a `pre-push` that links to it runs the push checks when its
  name starts with `pre-push`, and starts `pre-push` otherwise. Starting `pre-commit` ends with exit code 1 and one
  message. A hook that isn't a link can still start itself more than 10 times.
- **A6 Systems.** The tests run on Linux, macOS and Windows; on a machine that can't make links they are skipped. The existing tests pass; none is
  removed or weakened.
