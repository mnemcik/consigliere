# Spec — the check for many `cd` words doesn't use the clock (#516)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `570ffa0`.

## The change

In `TestGateWorktreeLand` (`internal/pushpolicy/land_test.go`), the check with 20,000 `cd` words and its limit of 5
seconds are replaced by two checks. Both use lines that aren't a plain chain of `cd` commands, because the cap is only
for those.

**What the result shows**

- **R1** With `maxLandReadings` `cd` words on one line, `landTargets` isn't capped, and its result holds the starting
  directory and the words' target.
- **R2** With one word more, it is capped, and its result holds only the starting directory: no word's target was added.

**What the memory shows**

- **R3** For a line with 8,000 `cd` words, `landTargets` allocates at most 64 MB.
- **R4** That line is capped. So the cap can't be raised to 8,000 or more without a failing test. On `main` that
  starts at 20,000.

Neither check measures time.

Not changed: the code of cg, the cap, and every other check in this test, the one that compares the times of two chains
included.

**Weaker than on `main` in one way:** slowness that comes with less than 64 MB of memory for that line isn't noticed,
for example a search through the rest of the line for each word. The old check noticed any slowness that brought a
line with 20,000 words over 5 seconds, which also depended on the machine.

## Acceptance criteria

- **A1** One of the new checks fails on each of these changed versions of `landTargets`: without the cap; with the cap
  only after the words were read; with a stop after the first `maxLandReadings` words; with every word parsed before the
  cap is tested. The pull request gives the result.
- **A2** `internal/pushpolicy` passes with the race detector on a busy machine. For R3, the pull request gives the most
  memory measured.
- **A3** The tests pass on Linux, macOS and Windows. For macOS, the owner's rule for macOS runs applies.
