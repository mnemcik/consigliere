# Analysis — a rename goes by landing settings it read before it waited (#508)

Size **S**: one function and its two callers. Written against `main` at `40bb2ec`.

## Problem

A rename of projects and areas starts in two ways: the user runs `cg migrate names --apply`, or a session start runs it
in the background. Both do this, in this order:

1. read `.cg.json` and list the worktrees;
2. check the repository and the main checkout, and work out how the workspace lands (`beginNames`,
   `cmd/migrate_names.go`);
3. take the workspace's lock, for which they wait up to 60 seconds;
4. rename and land, with what steps 1 and 2 found.

Whatever changes during step 3 is missed. I reproduced it for both ways: while the rename waited, `landingStrategy` in
`.cg.json` was changed from `direct-to-main` to `pr`. Both then pushed to `main`. The background rename even has a check
that stops it in a workspace that lands through pull requests, but it looked at the old setting.

The same goes for a changed landing branch, for index paths in `.cg.json`, and for a worktree that was added.

## Recommendation

**Take the lock first, then read and check everything once.** `beginNames` takes the lock and reads the config, the
worktrees and the landing settings itself. Its callers no longer pass them in, so there is nothing older left to use.

Before the lock, a rename only finds the workspace, checks its own arguments and makes sure that the workspace is in
git, because without git there is no lock.

What the user can notice: when another command is running, a rename that is refused anyway, for example because the main
checkout can't be confirmed, says so only after the wait. If the wait runs out, it says that instead (exit code 4), and
gives the real reason the next time.

## Alternative

**Check before the wait and again after it.** A refusal then still comes at once. But every check and its notes exist
twice, and the older values stay within reach of the code, which is how this fault came about.

## What stays open

- **The second wait.** In a workspace that lands locally, the rename also waits for a running `cg worktree land`, with
  the settings it has read by then. If that landing brings a new landing strategy, the rename still lands locally.
  `cg worktree land` itself also reads its settings before that wait. Both were found by reading the code. They are at
  least as unlikely as this fault, and a landing is started by the user or an agent. They go into one follow-up issue.
- **A change on `origin`** that the main checkout doesn't have yet isn't seen, as today: cg goes by the main checkout.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere and cg-extensions; the
open ones in cg-extensions-registry and claude-marketplace; the text of all issues in the first two for the lock, the
landing settings and renames.

| Issue | In common | What happens to it |
|---|---|---|
| [#499](https://github.com/mnemcik/consigliere/issues/499) (closed) | Made the commands and the rename share the lock; the commands read the config after the wait | Its behaviour stays. The rename now does the same |
| [#433](https://github.com/mnemcik/consigliere/issues/433) (closed) | Brought both ways of renaming, and the rule that only the user opens a pull request | Its behaviour stays. The rule now also holds after a wait |
| [#501](https://github.com/mnemcik/consigliere/issues/501) (open) | A landing doesn't take the workspace's lock | Stays open. The second wait above is a different gap |
| [#492](https://github.com/mnemcik/consigliere/issues/492) (open) | What a session start says in a workspace that lands through pull requests | Stays open. The texts don't change |
