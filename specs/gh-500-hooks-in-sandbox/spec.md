# Spec — the git hook dispatcher works without a temporary folder (#500)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `d6fde06`.

## The change

- **R1 No file.** The dispatcher (`internal/githooks`) creates no file. It reads the hook's input once, into a shell
  variable.
- **R2 Same input for all.** The user's own hook (`<hook>.pre-cg`) and every approved script each get the hook's
  arguments and the whole input, through a pipe. When there is no input, they get an empty one. A script that
  doesn't read its input causes no error message.
- **R3 Exit code as today:** that of the last one that failed, or 0. The pipe never changes it.
- **R4 Shells.** It runs with the `sh` of macOS (Bash 3.2), of Linux (dash, Bash, BusyBox) and of Git for Windows.
- **R5 Installed dispatchers** are replaced by the check that exists already, at the next session start with the new
  cg. The first two lines of the dispatcher don't change.
- **R6 Docs:** `docs/extensions.md` says that the dispatcher needs no temporary folder and that scripts read their
  input from a pipe.

Not changed: which scripts are approved, the order they run in, the dispatcher's messages, and how it is installed and
removed. Hooks that are links stay with #511.

## Acceptance criteria

A1 fails without the fix on every system.

- **A1 No temporary folder.** With a `mktemp` that always fails first in `PATH`, and `TMPDIR` set to a folder that doesn't
  exist: a commit runs the user's own `post-commit` hook and the approved script, and a commit with an approved
  `pre-commit` script that passes succeeds.
- **A2 Input.** Two `post-rewrite` scripts and the user's own hook each get the same whole input. With an input of more
  than 64 KB, a script that doesn't read it, followed by one that does: the second gets all of it, and the dispatcher
  prints nothing.
- **A3 Exit code.** A failing `pre-push` script stops the push, also when it doesn't read its input; one that passes
  without reading it lets the push through.
- **A4 Replacing.** A dispatcher with the text of 2.12.0 is replaced by the next check, and the user's own hook stays in
  `<hook>.pre-cg`.
- **A5 In a sandbox.** On macOS, by hand: the package's tests pass with writing to the user's own temporary folder denied and
  `TMPDIR` writable. The result goes into the pull request.
- **A6** The existing tests pass on Linux, macOS and Windows. None is removed or weakened.
