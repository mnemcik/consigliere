# Analysis — a test fails on a busy machine because it measures seconds (#516)

Size **S**: one check in one test. Written against `main` at `570ffa0`.

## Problem

`TestGateWorktreeLand` gives `landTargets` a line with 20,000 `cd` words and fails when that takes more than 5 seconds.
The time depends mostly on the machine and on the race detector, which CI and `make test` always use:

| Same code, same line | Time |
|---|---|
| without the race detector, load 37 to 43 on 14 cores | 0.04 s |
| with it, three runs at a load between 28 and 43 | 1.1 s, 3.3 s, 3.3 s |
| with it, the failure in the issue | 7.3 s |

The code isn't slow: four times as many words take about four times as long.

**What keeps the check fast** is a cap. Reading one `cd` word means reading the rest of the line, so reading them all
takes time that grows with the square of their number. In a line like this one, where the `cd`s are arguments of
`echo`, `landTargets` therefore stops before it reads the first one when there are more than 256 (`maxLandReadings`),
and says that it was capped. A plain chain of `cd` commands has no such cap.

## Recommendation

**Two checks instead of one limit in seconds.**

1. **What the result shows.** When no `cd` word was read, the list of directories holds only the starting directory.
   When one was read, its target is in the list too. The check runs right at the limit: 256 words are read, 257 are
   not.
2. **What the memory shows.** The first check doesn't see code that parses every word, throws the result away and tests
   the cap afterwards. But parsing a word copies the rest of the line, so this takes a lot of memory. The second check
   allows 64 MB for a line with 8,000 words. The real code allocates 1.5 MB, and at most 14.5 MB with the race detector
   (100 runs).

Each was tried on broken versions of the code:

| Broken version | Noticed by |
|---|---|
| The cap is removed | 1 and 2 |
| The cap comes only after all words were read | 1 and 2 |
| Only the first 256 words are read | 1 and 2 |
| Every word is parsed before the cap is tested | 2: 18 GB |
| The rest of the line is copied once for each word | 2: 278 MB |
| Every 40th word is parsed before the cap is tested | 2: 480 MB |
| Every 300th word is parsed before the cap is tested | 2, only with the race detector: 78 MB. The old check would have missed it: 2 seconds for 20,000 words |

How busy the machine is doesn't change what is allocated.

**What gets weaker:** slowness that comes with less than 64 MB for this line isn't noticed. An example is one search
through the rest of the line for each word: it copies nothing, but took 5 to 8 seconds for 20,000 words with the race
detector, so the old check noticed it.

## Alternatives

- **A higher limit in seconds.** Fails less often, still depends on the machine, and notices less.
- **Only the first check.** That was the plan at first; the review of the pull request found that it misses the last
  four versions in the table. The check of a long chain earlier in the same test doesn't fill the gap: a plain chain never
  reaches the code around the cap.
- **Compare two lengths by time,** as the review proposed and the check of a long chain does. It would also notice
  work that allocates nothing. But a busy machine slows a long run more than a short one. With 1,000 and 16,000 words
  the real code took about 15 to 20 times as long on a quieter machine, but up to 59 times with the race detector and
  up to 156 times without it when several test runs shared the machine. Next to a limit of 64 that would fail now and
  then, which is what this issue is about.
- **Compare the memory for two lengths,** as `linear` in `internal/namecheck/namecheck_test.go` does. The race detector
  adds about 10 MB even to a short line, and that hides much of the growth. A fixed bound is simpler and notices more.

## Other tests that measure time

I searched all tests for `time.Since`. None of these changes here. (One more use, in `TestBadgeLockRefreshesTime`,
checks the age of a file.)

| Test | What it measures | Depends on the load? |
|---|---|---|
| `TestGateWorktreeLand`, the chain check | that 16 times the `cd`s may take at most 64 times as long | Less than a limit in seconds: 19 and 29 times at a high load. But several test runs at once can bring such a comparison close to 64, see Alternatives |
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
| [#185](https://github.com/mnemcik/consigliere/issues/185) (closed) | Another test that failed now and then; with #509 and this one it made macOS results unreliable | Fixed on 2026-12-25 by #510; the cause was a different one |
| [#475](https://github.com/mnemcik/consigliere/issues/475) (open) | Another test that fails on a busy machine | Stays open; there the likely cause is a limit inside cg, not one in the test |
| [#354](https://github.com/mnemcik/consigliere/issues/354) (open) | Lists limits of the same check, the cap included | Stays open. The cap doesn't change |
