# Spec — the check for many `cd` words doesn't use the clock (#516)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `570ffa0`.

## The change

In `TestGateWorktreeLand` (`internal/pushpolicy/land_test.go`), the check with 20,000 `cd` words and its limit of 5
seconds are replaced:

- **R1** With `maxLandReadings` `cd` words on one line, `landTargets` isn't capped, and its result holds the starting
  directory and the words' target.
- **R2** With one word more, it is capped, and its result holds only the starting directory. That shows that it stopped
  before it read any of them.
- **R3** The new check measures no time.

Not changed: the code of cg, the cap, and every other check in this test, the one that compares the times of two chains
included.

## Acceptance criteria

- **A1** The new check fails when the cap is removed, and when it comes only after the words were read. Shown by a run on
  each of the two changed versions; the pull request gives the result.
- **A2** `internal/pushpolicy` passes with the race detector on a busy machine.
- **A3** The tests pass on Linux, macOS and Windows. For macOS, the owner's rule for failed runs at GitHub applies while
  #509 and #185 are open.
