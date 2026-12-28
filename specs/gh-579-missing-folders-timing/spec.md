# Spec — the push check doesn't repeat work for a command in many folders (#579)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `eab88c3`.

## The change

- **R1** WHEN `placePushes` (`internal/pushpolicy/push.go`) has each folder the shell may be in both as "the last command
  worked" and as "it failed", THEN it follows a command other than `cd` once from each folder and leaves that list as it
  is. It follows every other command as before.
- **R2** It finds the same pushes, in the same folders and in the same order, and can't read the same commands as before.
  All limits stay.
- **R3** In `TestPushLongCommand`, the limit for the command with missing folders goes from 10 to 7 seconds. The commands
  and the limit for the others stay.

## Acceptance criteria

- **A1** The existing tests of the package pass unchanged, apart from R3.
- **A2** A new test gives the folders of the pushes for commands with `&&`, `||`, `;` and a pipe around a `cd`, among them
  one where a folder is reached both by a command that worked and by one that was skipped.
- **A3** Old and new code list the same pushes in the same order in at least 50,000 random commands that cg can read, also
  with lower limits. The pull request gives the numbers; the old code isn't kept for it.
- **A4** When cg looks for folders without its limit of 1,000, `TestPushLongCommand` fails on Windows, and
  `TestPushOptionLimits` fails on every platform.
- **A5** The Windows job "rest" passes in three runs. The pull request gives the times of the command.
- **A6** The tests pass on Linux, macOS and Windows.
