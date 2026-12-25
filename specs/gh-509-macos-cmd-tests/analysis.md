# Analysis — the macOS CI job runs out of time (#509)

Size **S**: one script and one workflow step. Written against `main` at `527cffb`.

## Problem

Go stops the tests of a package after 10 minutes. On GitHub's macOS runner the tests of `cmd` now need more than that,
so the job fails at every commit and gives no result for that package.

**The tests are slow there; they don't hang.** With a limit of 30 minutes the whole suite passed
([run](https://github.com/mnemcik/consigliere/actions/runs/51760385081)):

| | `cmd` | Whole suite |
|---|---|---|
| macOS, 30-minute limit | 820 s | 884 s |
| Linux ([a recent run](https://github.com/mnemcik/consigliere/actions/runs/51755657156)) | 141 s | 181 s (whole job) |

The tests of `cmd` run one after another: they set environment variables, which Go doesn't allow in parallel tests. So
for most of the run only one of the runner's three processors has a package to test. `cmd` had 312 tests on 2026-11-30
and has 613 now. Windows had the same problem earlier, and #284 solved it there by splitting the tests into parts.

**A second cause of red runs.** Often GitHub finds no macOS runner for the job and cancels it after about 15 minutes. Of
the 195 macOS jobs from 2026-12-11 to 2026-12-25, 75 got a runner and 66 were cancelled this way. The rest were mostly
stopped earlier, for example by a newer push. Nothing in this repository can fix that, but a solution shouldn't make it
worse.

## Recommendation

**Use the split that Windows uses, but run the parts side by side in the one macOS job.** The script that runs one part
on Windows gets a mode that runs all parts of a plan on one machine, three at a time. Measured with a trial version, in
the same workflow run as the table's first row:

| | Time |
|---|---|
| All parts together, three at a time | 491 s |
| Longest part (`cmd`, 4 parts) | 196 s, with a limit of 600 s |
| Longest part of the other packages | 177 s |

All parts passed. This is one measurement.

When `cmd` grows further, its number of parts goes up, as on Windows.

## Alternatives

- **Separate macOS jobs, as on Windows.** Faster when runners are free: one of four `cmd` parts took 149 s alone. But
  each job needs its own runner, at most five macOS jobs run at once for the account, and one job without a runner
  makes the run red. With almost half the jobs finding none, that would happen more often.
- **A longer time limit.** One line, but the job then takes about 15 minutes and grows with every new test, and a test
  that really hangs is noticed later.
- **Making the tests of `cmd` parallel.** The best use of the machine, but it means rewriting how hundreds of tests set
  their environment.

## Risk

Three parts at a time keep the runner busier than today, and a few tests depend on timing (#516, #475). They passed in
the measurement. If one turns out to fail often, the number of parts at a time can go down to two.

## What stays open

- **Jobs that get no runner** still turn a run red. The macOS check isn't required for a merge.
- **The segmentation fault** in `git update-index`, seen once in `TestApplySigns`, didn't come back in the measurements.
  I didn't look into it.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace; the text of all issues in consigliere for macOS, shards, slow CI and test
time limits, and in cg-extensions for macOS.

| Issue | In common | What happens to it |
|---|---|---|
| [#284](https://github.com/mnemcik/consigliere/issues/284) (closed) | Split the Windows tests, and decided against splitting macOS for the time being | Windows stays as it is. macOS now uses the same script |
| [#332](https://github.com/mnemcik/consigliere/issues/332) (open) | The script's check fails with an unclear message when a test prints text without a line end | Stays open. It then also applies to macOS |
| [#516](https://github.com/mnemcik/consigliere/issues/516), [#475](https://github.com/mnemcik/consigliere/issues/475) (open) | Tests that can fail on a busy machine | Stay open. See the risk above |
| [#485](https://github.com/mnemcik/consigliere/issues/485) (open) | Another crash seen only on this runner | Stays open |
| [claude-marketplace#50](https://github.com/mnemcik/claude-marketplace/issues/50) (open) | Jobs that get no runner count as failures in the pull request flow | Stays open. This change adds no macOS jobs |
