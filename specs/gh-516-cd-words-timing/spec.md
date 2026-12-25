# Spec — the check for many `cd` words doesn't count seconds (#516)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `570ffa0`.

## The change

In `TestGateWorktreeLand` (`internal/pushpolicy/land_test.go`), the check with 20,000 `cd` words and its limit of 5
seconds are replaced by two checks. Both use lines that aren't a plain chain of `cd` commands, because the cap is only
for those.

**What the result shows**

- **R1** With `maxLandReadings` `cd` words on one line, `landTargets` isn't capped, and its result holds the starting
  directory and the words' target.
- **R2** With one word more, it is capped, and its result holds only the starting directory: no word's target was added.

**What the time shows**

- **R3** 8,000 `cd` words take at most 32 times as long as 1,000, the better of two runs each. Time that grows with the
  number of words gives about 8 times, time that grows with its square about 64. No check counts seconds.
- **R4** Both lines of R3 are capped. So the cap can't be raised to 1,000 or more without a failing test.

Not changed: the code of cg, the cap, and what every other check in this test checks, the one that compares the times of
two chains included.

**Weaker than on `main` in one way:** code that is slower by about the same factor at every length isn't noticed. The
old check noticed it when a line took more than 5 seconds, which also depended on the machine.

## Acceptance criteria

- **A1** One of the new checks fails on each of these changed versions of `landTargets`: without the cap; with the cap
  only after the words were read; with a stop after the first `maxLandReadings` words; with every word parsed before the
  cap is tested. The pull request gives the result.
- **A2** `internal/pushpolicy` passes with the race detector on a busy machine. For R3, the pull request gives the
  highest ratio measured under load.
- **A3** The tests pass on Linux, macOS and Windows. For macOS, the owner's rule for failed runs at GitHub applies while
  #509 and #185 are open.
