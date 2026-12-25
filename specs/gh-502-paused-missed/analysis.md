# Analysis — a paused project is missed when git is slow (#502)

Size **M**, as triaged. Written against `main` at `7a50b05`. Probed with git 2.54 on macOS in a throwaway workspace.

## Problem

A pause is a `resume.md` in the paused session's worktree, so cg has to ask git for the worktrees to find it. That
lookup gets 400 ms. When it fails, `Checkouts` (`internal/session/lifecycle.go`) drops the error and returns only the
caller's own checkout, and every caller reads "found nothing" as "nothing is paused".

Reproduced with a `git` that answers 0.45 s late. All commands exit 0:

| Command | Normal git | Slow git |
|---|---|---|
| `cg session set-context` | releases the pausing session, prints how to resume | prints only "Session badge set" |
| `cg active`, pausing session's badge present | `p … paused` | `p … live` |
| `cg session start-gate` | lists the paused project | says nothing |
| `cg session end`, for the pausing session | keeps the badge | deletes it |

The second row adds to the issue, which has the case without a badge (the project isn't listed). With the badge the
project is shown as **live**, so `cg active --slugs` makes a session that picks work skip it as taken.

**Two more ways to the same silence:**

- Git fails outright, for example because it refuses a repository with another owner. Slowness is only one cause.
- Another worktree can't be read. The docs say it is skipped, so that one bad worktree doesn't break every lookup. That
  is right, but nothing says that it was skipped.

**What isn't a failure:** a workspace that isn't in a git repository. `cg init` allows it, it has no other worktrees,
and a message there would be noise. Today cg can't tell the two apart.

How often git is this slow in real use isn't measured. On this machine both git calls together take about 25 ms.

## Recommendation

**The lookup returns its result together with whether it is complete, and no function returns the one without the
other.** The function that drops the error goes away. A question about one project then has three answers: paused, not
paused, unknown. Each command does what is safe for *unknown*:

1. **`cg session set-context`** warns, names the reason and says to run it again before starting work.
2. **`cg active`** warns on stderr, as it does for a badge it can't read. Its stdout format and exit code stay.
3. **`cg session start-gate`** adds a line that a paused project can be missing, and points at `set-context`.
4. **`cg session end`** keeps the badge.

**With *unknown*, the pause marker decides.** The pausing session's badge carries `"paused": true`, and the mark goes
when somebody resumes the project. So `cg active` shows that badge as paused, not live, and `cg session end` keeps it.

**More time where there is time.** `set-context` and `cg active` run as ordinary commands and get 5 s, as
`cg migrate names` has. They then find the pause in most cases where today they miss it. The two hooks keep 400 ms:
the shipped settings stop the gate's hook after 5 s, the one at session end has about 1.5 s, and the gate runs on every
prompt. With a normal git nothing gets slower. `set-context` also looks once instead of up to three times, so its 5 s
aren't spent three times over.

## Alternatives

- **Only raise the limit.** It makes the miss rarer, not visible, and the hooks have no room for it. A git that fails
  outright stays silent.
- **Read git's worktree files directly, without running git.** Fast, but it copies git's own rules for separate git
  folders, moved worktrees and access checks into cg, and still needs an answer for when reading fails.
- **Keep a list of paused projects in the main checkout.** A second record of the same fact, which goes wrong when a
  worktree is removed or a pause is made by hand.
- **Fail the command when the lookup fails.** `set-context` has recorded the claim by then, and a failing `cg active`
  hides the sessions it does know.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-25, and the text of all issues ("paused",
`resumeLookupTimeout`, "timeout worktree", "worktree list", "slow git", "session end badge"), in
`mnemcik/consigliere` and `mnemcik/cg-extensions`; the titles only in `mnemcik/cg-extensions-registry` and
`mnemcik/claude-marketplace`. Open pull requests of `mnemcik/consigliere` too.

| Issue | In common | What happens to it |
|---|---|---|
| #475 | The same limit makes a test fail | Stays its own item; #477 fixes it. This change leaves that test's helper and the limit's name alone |
| #366, item 2 | `set-context` lists the worktrees up to three times, and the lists can disagree | Solved here for `main`. Items 1 and 3 stay there |
| #343 (#367, on hold) | Its check that a project exists uses the same lookup, so a failed one can warn that a folder is missing | Stays its own item. When #367 is updated, its check uses the shared lookup and doesn't warn on *unknown* |
| #382 | The same resume notice: which worktree it points to | Stays its own item. The notice's text doesn't change here |
| #422 | Nothing notices a skipped resume step | Stays its own item. This change covers only a notice that never came |
| #466 | `cg active --all` is silent about a damaged part of a record | Stays its own item, with another cause. It can use the same kind of warning |
| #112 (closed) | Made `cg session end` keep a paused badge | Its outcome stays, and now also holds when git is slow |
| #499 | Its open work also changes `cmd/session.go` | Another function there (`pull-latest`); no conflict expected |

`cg overview` (the `session-overview` extension) reads `cg active --all --json` and drops stderr when the call succeeds,
so it won't show the warning. It gets the right state for a paused session with a badge. A follow-up issue in
`mnemcik/cg-extensions` will cover the rest.
