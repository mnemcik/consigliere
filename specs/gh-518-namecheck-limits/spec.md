# Spec — tests for slow code count the code's own time (#518)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `87ede35`.

## The change

- **R1** A new package `internal/owntime`, for tests only, runs a function and returns the time it took by its own
  doing: the processor time the test's process used meanwhile, plus the time the function waited on timers, read from the
  clock of `testing/synctest`. It works on Linux, macOS and Windows.
- **R2** These four tests use it in place of the clock on the wall. Their inputs, their limits and everything else they
  check stay as they are:

  | Test | Limit |
  |---|---|
  | `TestHostileFilesAreRewrittenFast` | 5 s for each input |
  | `TestHostileContentIsFast` | 20 s |
  | `TestManyNamesAreFast` | 20 s |
  | `TestBadgeLockReleasedOnClose` | `lockWait` |

- **R3** The package has tests of its own: a wait on a timer counts in full, and so does computing.
- **R4** The package's description says what it doesn't count (waits inside the operating system) and that a test that
  uses it must not run in parallel with others of its package.

Not changed: the code of cg, and every other test.

**Known limit:** a wait inside the operating system (a slow disk, a file lock that another program holds, another program
that has to finish) isn't counted. The old checks counted it, but couldn't tell it from a busy machine.

## Acceptance criteria

- **A1** Each slow version in the analysis still makes its test fail. The pull request gives the result, also for a milder
  version of at least one, which ends by itself and is over the limit.
- **A2** The four tests pass with the race detector on a machine that is busy enough for one of the old limits to be
  exceeded. The pull request gives the highest own time measured.
- **A3** The `cg` program doesn't contain the new package.
- **A4** The tests pass on Linux, macOS and Windows. For macOS, the owner's rule for macOS runs applies.
