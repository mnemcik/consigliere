# Spec — a shorter text in the test for long commands (#553)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `15ad9d3`.

## The change

In `TestPushLongCommand` (`internal/pushpolicy/push_test.go`):

- **R1** The command with 20,000 repetitions names the folder it goes back to as `~/`, and the test sets `HOME` to that
  folder. The number of repetitions stays.
- **R2** That command ends in `git push origin main`, and the test fails unless cg refuses it. So it can't pass when cg
  stops reading early.
- **R3** The limit for each of the five commands is 10 seconds instead of 15, still by the clock on the wall.

Not changed: the code of cg, the other four commands, and every other test.

**Weaker than on `main` in one way:** work that is repeated for the commands and also grows with the length of the text is
noticed only when it is about five times as heavy as before.

## Acceptance criteria

- **A1** On each of these slower versions of `placePushes` the test fails: 0.4 ms more for each command; two looks at all
  earlier commands for each command; the whole text read again for every 100th command. The pull request gives the times.
- **A2** With `cd ~` in place of `cd ~/`, which cg doesn't follow, the test fails.
- **A3** The Windows job "rest" passes in three runs, and the longest of the five commands takes at most 7 seconds in
  each. The pull request gives the times.
- **A4** The tests pass on Linux, macOS and Windows. For macOS, the owner's rule for macOS runs applies.
