# Analysis — the test for long commands needs about its whole limit on Windows (#553)

Size **S**: one text and one limit in one test. Written against `main` at `15ad9d3`.

## Problem

`TestPushLongCommand` gives the push check five long commands and fails when one takes more than 15 seconds. The second
one is `cd sub; cd <the test's folder>; `, 20,000 times, before a `git push`. On GitHub's Windows machines it takes
about as long as it may, so the test fails now and then, and `Test (windows-latest)` is required for every merge.

**Where the time goes.** I measured the parts in the fork, on one of GitHub's Windows machines, with the race detector,
which CI always uses ([run](https://github.com/mnemcik-forks/consigliere/actions/runs/52007613614)). First of three rounds:

| Part | Clock on the wall | Time cg computes itself |
|---|---|---|
| The whole check | 14.4 s | 14.0 s |
| Three searches of the text with a pattern: two for a landing command, one for `git push` | 8.3 s | 7.9 s |
| Following the command to its pushes, with everything after the searches | 5.3 s | 5.2 s |
| For comparison: asking the disk 40,000 times about a folder, which cg does only a few times here | 0.9 s | 0.9 s |

- **It is computing, not the file system,** and not other programs on the machine either. So the helper from #541, which
  counts only the code's own time, wouldn't help.
- **More than half of it is searching, which grows in step with the text's length.** The text is 1.7 MB long, and most of
  that is the path of the test's temporary folder, written 20,000 times.
- **cg isn't slow for users.** Without the race detector, the same command takes 0.35 s on a Mac.

## Recommendation

**Write the folder as `~/`, with `HOME` set to it.** The shell, and cg, go to the same folder. There are still 40,000 `cd`
commands, but the text is 0.3 MB long. Then two things can be stricter than today:

- **The limit goes from 15 to 10 seconds,** for all five commands.
- **The test also checks the answer.** The command ends in `git push origin main`, which cg refuses only after it has
  read everything before it. This matters: with `cd ~` instead of `cd ~/`, cg gives up early, and the test would pass
  without testing anything.

Both texts on Windows, in turn, three rounds in each of three runs:

| Run | Text of today | New text |
|---|---|---|
| [1](https://github.com/mnemcik-forks/consigliere/actions/runs/52009118866) | 11.1 to 12.6 s | 2.7 to 3.5 s |
| [2](https://github.com/mnemcik-forks/consigliere/actions/runs/52009131237) | 12.8 to 18.2 s | 3.4 to 5.1 s |
| [3](https://github.com/mnemcik-forks/consigliere/actions/runs/52009141168) | 6.4 to 8.7 s | 1.8 to 2.6 s |

The slowest of the other four commands took 3.4 s in the runs in the issue's table.

**What the test still notices.** I made the check slower on purpose and ran both texts once on a Mac, with the race
detector:

| Slower version | Today (limit 15 s) | New (limit 10 s) |
|---|---|---|
| none | 5.2 s | 1.8 s |
| 0.2 ms more for each command | 13.3 s, not noticed | 11.9 s, **noticed** |
| for each command, a look at all commands before it | 14.8 s, not noticed | 11.0 s, **noticed** |
| for every 500th command, the whole text read again | 16.6 s, **noticed** | 5.5 s, not noticed |
| for each command, a copy of the whole text | 13.2 s, not noticed | 3.4 s, not noticed |
| for each command, a search of the whole text | 6.9 s, not noticed | 2.4 s, not noticed |
| for each command, ten questions to the disk | 7.2 s, not noticed | 2.5 s, not noticed |

**Weaker in one way:** work that is repeated for the commands and also grows with the text's length has to be about five
times as heavy to be noticed, because the text is shorter. Reading the whole text again for every 500th command isn't
noticed any more. For every 100th it should be: by the numbers above, that takes about 20 s.

## Alternatives

- **A higher limit.** The simplest, but it weakens the check for all five commands, and the test would still take up to
  26 seconds of a Windows run.
- **Count only the code's own time** (`internal/owntime`, #541). Doesn't help, see above. It also doesn't see the time
  spent waiting for git, which this test should notice.
- **Fewer repetitions.** Also shortens the text, but the test then notices less of everything that grows with the number
  of commands.
- **Make cg faster,** for example by looking for the word `worktree` before the two searches for a landing. That changes a
  check that guards pushes, for a cost that matters only with the race detector.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions and
cg-extensions-registry, and of the open ones in claude-marketplace; the text of all issues in consigliere for this test,
`owntime` and `pushpolicy`, and in consigliere and cg-extensions for "busy machine", "wall time", "flaky" and "slow".

| Issue | In common | What happens to it |
|---|---|---|
| [#518](https://github.com/mnemcik/consigliere/issues/518) (closed) | Tests with fixed limits in seconds; #541 made them count the code's own time | Nothing. That answer doesn't fit here |
| [#516](https://github.com/mnemcik/consigliere/issues/516) (closed) | The same for the test of landing commands in the same package | Nothing. As there, the new check is tried on slower versions of the code |
| [#543](https://github.com/mnemcik/consigliere/issues/543) (open) | A missing test for the helper from #541 | Stays its own item; the helper isn't used here |
| [#550](https://github.com/mnemcik/consigliere/issues/550) (open) | Changes the same check, so it has to pass this test | Stays its own item |
| [#475](https://github.com/mnemcik/consigliere/issues/475) (open) | Another test that can fail on a busy machine | Stays its own item; the likely cause there is a limit inside cg |
