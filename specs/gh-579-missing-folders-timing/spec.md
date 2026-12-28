# Spec — the push check follows each folder once (#579)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `eab88c3`.

## The change

- **R1** `placePushes` (`internal/pushpolicy/push.go`) keeps one state for each folder the shell may be in: whether the
  last command may have worked there, and whether it may have failed. It follows each command at most once from each folder.
- **R2** It finds the same pushes in the same folders as before, and can't read the same commands as before. The limits
  of 64 folders and 1,000 `-C` folders stay.
- **R3** In `TestPushLongCommand`, the limit for the command with missing folders goes from 10 to 7 seconds. The commands
  and the limit for the others stay.

**One difference:** when a command mixes `||` and `&&` around several `cd`, the pushes can come in another order. That
can change which push a refusal names when several are refused, and which `-C` folders are looked at when a command names
more than cg's limit of 8 repositories.

## Acceptance criteria

- **A1** The existing tests of the package pass unchanged, apart from R3.
- **A2** A new test gives the folders of the pushes for commands with `&&`, `||`, `;` and a pipe around a `cd`, among them
  one where a folder is reached both by a command that worked and by one that was skipped.
- **A3** Old and new code find the same pushes in at least 50,000 random commands. The pull request gives the numbers;
  the old code isn't kept for it.
- **A4** Without the limit of 1,000 `-C` folders, `TestPushLongCommand` fails on Windows and on a Mac.
- **A5** The Windows job "rest" passes in three runs. The pull request gives the times of the command.
- **A6** The tests pass on Linux, macOS and Windows.
