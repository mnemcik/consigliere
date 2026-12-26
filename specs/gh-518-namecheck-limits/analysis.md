# Analysis — four tests fail on a busy machine because they measure seconds (#518)

Size **S**: four checks in three test files, and one small helper for tests. Written against `main` at `87ede35`.

## Problem

Four tests check that code isn't slow, by the clock on the wall:

| Test | Limit |
|---|---|
| `TestHostileFilesAreRewrittenFast` (`internal/namecheck/scanner_test.go`) | 5 s for each input |
| `TestHostileContentIsFast` (`internal/namecheck/namecheck_test.go`) | 20 s |
| `TestManyNamesAreFast` (the same file) | 20 s |
| `TestBadgeLockReleasedOnClose` (`internal/session/lock_test.go`) | `lockWait`, 1 s |

The clock also runs while other programs have the processor. The first test failed twice for that reason, with 5.9 s and
6.1 s. The code isn't slow: the slowest input takes about 0.4 s with the race detector.

## Recommendation

**Keep the inputs and the limits, and count only the time the code takes by its own doing.** That is the sum of two
parts:

1. **Processor time of the test's process.** The system counts it (`getrusage` on Linux and macOS, `GetProcessTimes` on
   Windows). It stands still while another program runs.
2. **Time the code waits on a timer,** such as `time.Sleep`. It uses no processor, so part 1 misses it, and it is what
   the lock test is about. Go's `testing/synctest` runs the code with a clock that moves only when all of it waits, by
   exactly the time it waits for.

One helper does this for all four tests: a small package that only tests import, so it isn't part of the `cg` program.

### Measured, with a prototype and the race detector

| Where | Clock on the wall | Own time |
|---|---|---|
| `TestHostileContentIsFast`, limit 20 s; container with 2 processors and 16 busy loops, 3 runs | 23 to 28 s for the whole test, which also writes its files first | not printed; under the limit |
| `wiki`, the slowest input of the first test, limit 5 s; the same container | not printed; 15 to 16 s for all eight inputs | 0.56 to 0.58 s |
| `wiki`, on a Mac at low priority, 8 runs, 4 at once | up to 1.9 s | up to 1.6 s |
| `TestHostileContentIsFast` and `TestManyNamesAreFast`, the same 8 runs | up to 4.0 s | up to 3.1 s |

A busy machine still raises the own time, because the processor itself can work slower, but the worst value seen is a
third of the limit.

### Do the tests still notice slow code?

Each slow version was tried with the old and with the new check. With both, the test fails:

| Slow version | Test that fails |
|---|---|
| Each link target is read to the end of the line | `TestHostileContentIsFast` |
| The start of each line is summed from all lines before it | `TestHostileFilesAreRewrittenFast` |
| The size limit for frontmatter is gone | `TestHostileContentIsFast` |
| Each name is compared with every entry | `TestManyNamesAreFast` |
| 6 s of waiting for each file | `TestHostileFilesAreRewrittenFast` |
| 21 s of waiting before the names | `TestManyNamesAreFast` |
| The lock waits before the first try | `TestBadgeLockReleasedOnClose` |
| A free lock is taken for a held one | `TestBadgeLockReleasedOnClose` |
| More than a second of computing before the lock | `TestBadgeLockReleasedOnClose` |

The first four are so slow that they were still running when `go test` stopped them after 50 s, so neither check got to
report its time. The pull request adds a milder version that ends by itself and is over the limit (A1 in the spec).

**What the new check can't see** is a wait inside the operating system: for a slow disk, a file lock another program
holds, or another program to finish. Only the clock on the wall shows these, and it can't tell them from a busy machine.
None of the four tests is about such a wait: they read a few small local files at most, start no program, and the lock is
free. A wait there that never ends still fails, at the time limit of `go test`.

## Alternatives

- **Higher limits.** They fail less often, still depend on the machine, and notice less.
- **Compare a short and a long input by time.** #516 measured this: a busy machine slows the long run more, and correct
  code came over the limit. It also doesn't notice code that is slower by the same factor at every length.
- **Limit the memory,** as #516 does. There, slow code copies text. Here, slow code can also just search or compare, which
  takes no memory and would go unnoticed.
- **Only for the lock: a check without any time,** for example that the lock was taken on the first try. It wouldn't
  notice a wait before that try, and it would be a second way of checking.
- **The helper copied into both packages' test files.** That avoids a new package, but needs the code for each system
  twice.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions and
cg-extensions-registry; the text of all issues for "namecheck", "flaky", "busy machine", "time limit test" and "race
detector". No open pull request changes these test files.

| Issue | In common | What happens to it |
|---|---|---|
| [#516](https://github.com/mnemcik/consigliere/issues/516) (closed) | The same fault in `TestGateWorktreeLand`; this issue comes from it | Stays closed, and its checks stay as they are |
| [#475](https://github.com/mnemcik/consigliere/issues/475) (open) | Another test that fails on a busy machine | Stays its own item: a time limit inside cg runs out there, not one in the test |
| [cg-extensions#47](https://github.com/mnemcik/cg-extensions/issues/47) (open) | Tests that fail under load | Stays its own item: shell tests that don't wait for a job to start |

Other tests that use the clock check that a time limit in cg is kept, so the clock is what they test. #516's analysis
lists them. They stay as they are.
