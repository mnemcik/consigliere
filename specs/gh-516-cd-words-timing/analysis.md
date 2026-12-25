# Analysis — a test fails on a busy machine because it measures seconds (#516)

Size **S**: one check in one test. Written against `main` at `570ffa0`.

## Problem

`TestGateWorktreeLand` gives `landTargets` a line with 20,000 `cd` words and fails when that takes more than 5 seconds.
The time depends mostly on the machine and on the race detector, which the test suite always uses:

| Same code, same line | Time |
|---|---|
| without the race detector, load 37 to 43 on 14 cores | 0.04 s |
| with it, three runs at a load between 28 and 43 | 1.1 s, 3.3 s, 3.3 s |
| with it, the failure in the issue | 7.3 s |

The code isn't slow: four times as many words take about four times as long.

**What keeps the check fast** is a cap. Reading one `cd` word means reading the rest of the line, so reading them all
takes time that grows with the square of their number. With more than 256 `cd` words (`maxLandReadings`),
`landTargets` therefore stops before it reads the first one, and says that it was capped. This is for lines it can't
follow step by step, such as this one, where the `cd`s are arguments of `echo`. A plain chain of `cd` commands has no
such cap.

## Recommendation

**Two checks instead of one limit in seconds.**

1. **What the result shows.** When no `cd` word was read, the list of directories holds only the starting directory.
   When one was read, its target is in the list too. The check runs right at the limit: 256 words are read, 257 are
   not.
2. **How the time grows.** The first check doesn't see code that parses every word, throws the result away and tests the
   cap afterwards. So the second one compares two lengths: 8,000 words may take at most 32 times as long as 1,000. Both
   run on the same machine, so its load matters much less than with a limit in seconds.

Each was tried on broken versions of the code:

| Broken version | Noticed by |
|---|---|
| The cap is removed | 1 |
| The cap comes only after all words were read | 1 |
| Only the first 256 words are read | 1 |
| Every word is parsed before the cap is tested | 2: 55 and 133 times as long in two runs, 73 times with the race detector |

And the second check on the real code, with the race detector:

| Where | Times as long | Longest run of 8,000 words |
|---|---|---|
| Mac, load 14 to 18 on 14 cores, 60 rounds | 5.6 to 12.4 | 0.7 s |
| Linux container, 16 busy loops on the test's 2 cores, 12 rounds | 4.8 to 10.8 | 5.3 s |

In the container the old limit of 5 seconds would have failed even with 8,000 words.

**The clock on Windows** can move in steps of about 16 ms, and without the race detector 1,000 words take only about 2
ms. So the short time counts as at least 20 ms. The slow version still fails: it takes more than 10 seconds for 8,000
words.

**What gets weaker:** the old check noticed any slowness that brought 20,000 words over 5 seconds. The new ones miss
two kinds of it: code that is slower by about the same factor at every length, and work that grows with the square of
the number of words but is still small next to the rest at 8,000. An example of the second, one short search per word,
took 21 to 24 times as long, and 5 to 6 seconds for 20,000 words with the race detector.

## Alternatives

- **A higher limit in seconds.** Fails less often, still depends on the machine, and notices less.
- **Only the first check.** No clock at all, but it misses the last version in the table. That was the plan at first;
  the review of the pull request found the gap. The check of a long chain earlier in the same test doesn't fill it: a
  plain chain never reaches the code around the cap.

## Other tests that measure time

I searched all tests for `time.Since`. None of these changes here. (One more use, in `TestBadgeLockRefreshesTime`,
checks the age of a file.)

| Test | What it measures | Depends on the load? |
|---|---|---|
| `TestGateWorktreeLand`, the chain check | that 16 times the `cd`s may take at most 64 times as long | Less: both lengths run on the same machine. Measured at a high load: 19 and 29 times |
| `TestHostileFilesAreRewrittenFast` (`internal/namecheck`) | 5 s for each input | Yes, the same fault. It failed once on 2026-12-24 on a busy Mac, with 5.9 s |
| `TestHostileContentIsFast`, `TestManyNamesAreFast` (`internal/namecheck`) | 20 s | Yes, with more room |
| `TestBadgeLockReleasedOnClose` (`internal/session/lock_test.go`) | that a free lock is taken in less than 1 s | Yes, the same fault |
| `TestBadgeLockFailsOpenWhenHeld` (the same file) | that cg waits its whole limit for a held lock | No, load only makes it longer |
| Two tests in `cmd/session_names_test.go`; `internal/gitx/kill_test.go`; `TestRunUpstreamTimesOut` (`internal/session`) | that a time limit in cg is kept | Yes, but time is what they test |

The three in `internal/namecheck` have no cap whose effect the result would show, so they need a different answer.
They go into one follow-up issue, #518, together with `TestBadgeLockReleasedOnClose`, which the review of this change
found.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace; the text of all issues in consigliere, cg-extensions and
claude-marketplace for this test, `landTargets`, "wall time", "flaky" and "busy machine". No open pull request changes
`internal/pushpolicy`.

| Issue | In common | What happens to it |
|---|---|---|
| [#509](https://github.com/mnemcik/consigliere/issues/509) (open) | The macOS job runs out of time, and this test is one of the slowest there | Stays open. This saves a few seconds at most; the four runs of the chain check took 36 s together on the busy Mac |
| [#185](https://github.com/mnemcik/consigliere/issues/185) (open) | Another test that fails now and then; with #509 and this one it makes macOS results unreliable | Stays open; the cause is a different one |
| [#475](https://github.com/mnemcik/consigliere/issues/475) (open) | Another test that fails on a busy machine | Stays open; there the likely cause is a limit inside cg, not one in the test |
| [#354](https://github.com/mnemcik/consigliere/issues/354) (open) | Lists limits of the same check, the cap included | Stays open. The cap doesn't change |
