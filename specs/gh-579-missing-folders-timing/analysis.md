# Analysis — the push check repeats work for a command that may be in many folders (#579)

Size **S**: one function and one limit in a test. Written against `main` at `eab88c3`.

## Problem

`TestPushLongCommand` allows 10 seconds for each long command. The first one took 10.0 and 11.3 seconds in two failed
Windows runs. It is `make x && cd d; ` 60 times, so that the shell may be in any of 61 folders, followed by 10,000 pushes
with `-C` into missing folders. The test's limit isn't the problem: the check does the same work several times over.

**Where the time goes,** on GitHub's Windows machines with the race detector, which CI always uses
([run](https://github.com/mnemcik-forks/consigliere/actions/runs/52327923275), first round):

| Part | Time |
|---|---|
| The whole check | 5.7 s |
| `placePushes`, which follows the command from folder to folder | 4.7 s |
| The three searches of the text | 0.3 s |
| For comparison: looking for 1,000 missing folders on disk, the most cg does | 0.03 s |

**Why:** for each folder, `placePushes` keeps "the last command worked" and "it failed" as two separate states. After
the 60 `cd` commands these are 122 states. For each of the 10,000 pushes it goes through all of them, does the same for
both states of a folder, and compares each result with all the others.

**Users don't notice.** Without the race detector the whole check takes 0.18 s on a Mac, and real commands are far shorter.

## Recommendation

**One state for each folder,** with two marks: the last command may have worked there, and may have failed. Only `cd`
can add a folder, so only after a `cd` are folders compared. The rules for `&&`, `||`, `;` and pipes stay.

**Times** with a prototype, old and new code in the same run, three rounds each:

| Machine | `placePushes`, old | `placePushes`, new | The whole command, new |
|---|---|---|---|
| Windows, [run 1](https://github.com/mnemcik-forks/consigliere/actions/runs/52329440130) | 2.5 s | 0.8 s | 1.4 to 1.7 s |
| Windows, [run 2](https://github.com/mnemcik-forks/consigliere/actions/runs/52329446591) | 3.2 to 3.3 s | 1.0 s | 1.8 to 2.3 s |
| Windows, [run 3](https://github.com/mnemcik-forks/consigliere/actions/runs/52329452062) | 1.7 s | 0.6 s | 1.1 to 1.2 s |
| Mac | 0.8 to 0.9 s | 0.1 s | 0.5 to 0.6 s |

These machines were faster than the ones that failed. In the three runs the command took 0.70 to 0.77 of the time of the
test's slowest other command. That one took 6.0 seconds in the slowest failed run, so there this command would need
about 4.5 seconds.

**The limit for this command goes from 10 to 7 seconds.** The command is there to notice when cg looks for folders
without its cap of 1,000. Without the cap, the new code takes 17 to 36 seconds on Windows and 9.2 seconds on a Mac, so
with 7 seconds the test fails on both.

**The same pushes are found.** I compared old and new code on 60,000 random short commands, on a Mac and on Windows. cg
could read about 25,500 of them, and the pushes and their folders were the same in all of them.

**One difference:** in 7 (Mac) and 11 (Windows) of those the pushes come in another order. The one I looked at on each
mixes `||` and `&&` around several `cd`. The order decides only two things: which push a refusal names when several are
refused, and which `-C` folders are looked at when a command names more than cg's limit of 8 repositories.

## Alternatives

- **Fewer pushes in the test.** With 3,000 the command is fast enough, but the test gets weaker: without the cap it took
  6.0 seconds on a Mac, on a busy moment when the full command took 15.5.
- **A higher limit.** Hides the repeated work, and the test would notice less.
- **Count only the code's own time** (`internal/owntime`, #541). Doesn't help: nearly all of it is the code's own time.
- **Keep both states, but look them up instead of comparing.** Tried on a Mac: saves about a fifth at best.

## Related issues

Searched: the titles of all open issues, and of those closed since 29 September, in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace; the text of the issues in consigliere for this test, `pushpolicy`,
`maxGitFolders`, "slow windows" and "flaky".

| Issue | In common | What happens to it |
|---|---|---|
| [#580](https://github.com/mnemcik/consigliere/issues/580) (closed) | The same report, with more times | Closed as a duplicate; solved here |
| [#553](https://github.com/mnemcik/consigliere/issues/553) (closed) | The same test, another command; there the text was too long | Nothing. Its shorter text and the limit of 10 seconds for the other commands stay |
| [#567](https://github.com/mnemcik/consigliere/issues/567) (closed) | Made this command start from many folders, which showed the repeated work | Nothing. The command stays as it is |
| [#550](https://github.com/mnemcik/consigliere/issues/550) (closed) | Brought `-C` folders and their cap | Nothing. The cap stays |
| [#518](https://github.com/mnemcik/consigliere/issues/518), [#516](https://github.com/mnemcik/consigliere/issues/516) (closed) | Tests with fixed limits in seconds | Nothing. Their answers don't fit here |
| [#561](https://github.com/mnemcik/consigliere/issues/561) (open) | Another test in the same Windows job that can fail on a slow machine | Stays its own item; the likely cause there is a waiting time in a lock |
| [#475](https://github.com/mnemcik/consigliere/issues/475) (open) | Another test that can fail on a busy machine | Stays its own item |
| [#543](https://github.com/mnemcik/consigliere/issues/543) (open) | A missing test for the helper from #541 | Stays its own item; the helper isn't used here |
| [#572](https://github.com/mnemcik/consigliere/issues/572), [#574](https://github.com/mnemcik/consigliere/issues/574), [#576](https://github.com/mnemcik/consigliere/issues/576) (open) | The same check, but which repository's rules count | Stay their own items; that part isn't touched |
