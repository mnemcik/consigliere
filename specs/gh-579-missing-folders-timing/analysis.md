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

**A shortcut for the state that a long command soon reaches.** After any command but `cd` that runs in every case, each
folder is in the list as "worked" and as "failed". From then on only a `cd` can change the list, whatever `&&`, `||` or
`;` stands before a command. So cg follows such a command once from each folder and leaves the list alone. All other
commands are followed as before.

The first version kept one state for each folder instead. It was as fast, but listed the pushes in another order in a few
commands. Near cg's limits that could turn a refusal into no answer: the review showed it for the 1,000 `-C` folders and
for the 16 branch names cg asks git about. The shortcut keeps the order.

**Times** of the first version, old and new code in the same run, three rounds each. On a Mac the shortcut is as fast
(0.5 s for the whole command); the pull request gives its times on Windows:

| Machine | `placePushes`, old | `placePushes`, new | The whole command, new |
|---|---|---|---|
| Windows, [run 1](https://github.com/mnemcik-forks/consigliere/actions/runs/52329440130) | 2.5 s | 0.8 s | 1.4 to 1.7 s |
| Windows, [run 2](https://github.com/mnemcik-forks/consigliere/actions/runs/52329446591) | 3.2 to 3.3 s | 1.0 s | 1.8 to 2.3 s |
| Windows, [run 3](https://github.com/mnemcik-forks/consigliere/actions/runs/52329452062) | 1.7 s | 0.6 s | 1.1 to 1.2 s |
| Mac | 0.8 to 0.9 s | 0.1 s | 0.5 to 0.6 s |

These machines were faster than the ones that failed. In the three runs the command took 0.70 to 0.77 of the time of the
test's slowest other command. That one took 6.0 seconds in the slowest failed run, so there this command would need
about 4.5 seconds.

**The limit for this command goes from 10 to 7 seconds,** so that the test still notices when cg looks for folders without
its cap of 1,000. Without the cap, the command takes 17 to 36 seconds on Windows. On a Mac it takes 7.7 to 9.2 seconds, so
there the test fails only just. `TestPushOptionLimits` also fails without the cap, and doesn't go by the time.

**The answers stay the same.** I compared old and new code on 400,000 random short commands on a Mac, half of them with
the limits lowered to 4 folders and 5 `-C` folders. cg could read about 130,000 of them. The pushes, their folders and
their order were the same in all of them.

## Alternatives

- **One state for each folder.** See above: it changes the order.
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
