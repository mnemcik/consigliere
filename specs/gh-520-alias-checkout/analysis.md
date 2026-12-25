# Analysis — cg finds the landing branch's checkout by the branch git has there (#520)

Size **S**: two small shared functions and their callers, one pull request. Written against `main` at `6b9c711`.

## Problem

A branch can have a second name: an alias (a symbolic ref), made for example after a rename with
`git symbolic-ref refs/heads/main refs/heads/trunk`. git always names a checkout by the real branch, `trunk`, also when
the alias was checked out. cg looks for a checkout of `main`, finds none, and moves the branch without its files. The
main checkout then shows the landed work as staged deletions and reversals, and the next commit there undoes it.

The issue has one case. I ran the neighbouring ones too, with git 2.54 on macOS in throwaway repositories, `main` being
an alias of the checked-out `trunk`:

| Where | What happens |
|---|---|
| `cg worktree land`, local (the issue) | Exit 0, the main checkout keeps the old files, the landed work shows as undone |
| `cg worktree land` with a push, the default strategy | The same |
| Local landing while the main checkout is in the middle of a rebase of `trunk` | The branch moves under the rebase. With its own name, cg refuses |
| Local landing, with `main` an alias of a tag | The tag moves |
| The pull at session start | Nothing is pulled, and nothing says so |
| A rename of projects (`cg migrate names --apply`) that lands locally | It fails: "refs/heads/main is a symbolic ref" |
| Local landing on macOS, with `landingBranch` in another letter case than the branch (`Trunk`, `trunk`), no alias | The same as the issue: git finds the branch by either name, but calls the checkout `trunk` |

Two more places are wrong for the same reason and were only read:

- A rename of projects looks for files in the way in every checkout of the landing branch. It misses one that isn't the
  main checkout.
- The automatic rename never starts. Under a local landing it can't read the landing branch, as in the table. With a push
  it asks whether the landing branch has commits that origin doesn't have, and for an alias that counts as yes.

The third place the issue names, now `sessionBranch`, decides whether a worktree's branch may land. I ran a landing from
a checkout of the alias's own target: it succeeds and its files stay right. Nothing goes stale there.

**Impact.** As the issue says: rare, set up by hand in one's own clone, and the work stays in the history. The default
strategy and the letter case make it somewhat less rare than the issue assumed.

## Recommendation

**One function that answers which branch the local landing branch really is**, and every place that looks for its
checkout, reads it or moves it uses the answer. It follows an alias to its end, and fails when that isn't a branch. A
second small one says whether two names mean the same branch: they are equal, or git keeps both in the same file. The
name at origin doesn't change: cg still pushes to and fetches the configured one.

`cg worktree remove` already has the first half for itself (`localLandingRef`). It moves into the shared function, and
`remove` behaves as before.

This continues #454, which gave the landing branch one full ref name everywhere and made `cg worktree remove` treat every
alias of it as the landing branch.

A trial of this, not committed, gives the right result in every row of the table. It didn't include the advice in the
notes or the change in `remove`, and the automatic rename wasn't run.

## Alternatives

- **Correct the three places the issue names.** Smaller, but it isn't all of it: the pull at session start and the places
  of a rename would stay wrong, and the next comparison can bring the mistake back.
- **Refuse an alias as landing branch.** The least code, but it stops a set-up that git supports, and that
  `cg worktree remove` was made to support in #454.
- **Replace the configured name by git's spelling of it**, for the letter case. The first trial did, and it broke a set-up
  that works today: git can list a branch as `release/x` while the checkout of it is called `Release/x`.
- **Leave out the letter case.** Some fifteen lines less, and it has another cause than the alias: both review rounds
  found something in it. The same damage would then stay possible with a plain mistake in a setting, on the systems where
  most disks ignore case. The rule kept here is the simple one, and the spec names what it doesn't cover.

## Consequences

- With an alias, a landing now behaves as with the branch's own name. So it can also refuse: when files are in the way in
  the main checkout, or a rebase is in progress there.
- The notes on how to catch up named `git pull`. The real branch often doesn't track the landing branch at origin, and
  then a plain `git pull` fails, so for an alias the note names what to pull.
- When nothing has the real branch checked out, a landing with a push moves it with `git branch -f`. By default that also
  makes it track `origin/main`, so for an alias cg tells git not to: what `trunk` tracks is the user's.
- One or two more git calls per landing and per session start. For an ordinary branch nothing else changes.

## Related issues

Searched: the titles of all open issues, and of those closed since 26 September 2026, in `mnemcik/consigliere` and
`mnemcik/cg-extensions`; those updated since then in `mnemcik/cg-extensions-registry` and `mnemcik/claude-marketplace`;
the text of all issues in the four for "alias", "symbolic-ref" and "landing branch"; and the titles of the open pull
requests in `mnemcik/consigliere`.

| Issue | In common | What happens to it |
|---|---|---|
| #454 (closed) | Named the landing branch in full, and made every alias count for `cg worktree remove` | Its rules stay. This applies the last one to landing, the pull and renames |
| #146 (closed) | Made a landing with a push bring the main checkout up to date | Its behaviour stays, and now also holds for an alias |
| #501 (closed) | The lock around the same update of the checkout | Its rules stay. When cg waits and when it doesn't is unchanged |
| #506 (open, proposal waits) | Changes how git's list of worktrees is read, which this change uses | Stays its own item. It makes paths exact, and doesn't change the branch names this change compares. The two touch different functions, in one shared file (`internal/rename/places.go`, there only a comment) |
| #459 (open) | A landing doesn't find the main checkout there either, because git lists the git folder's path | Stays its own item. The cause is the path, not the branch's name |
| #512 (open) | The same landing, with settings read before a wait | Stays its own item. The alias is followed again after the wait, right before the branch is moved |
| #521 (open) | `create` and `list` read a wrong commit from this clone's copy of origin's branch | Stays its own item. That is about the copy, this about the local branch |
| #524 (open) | The wrap skill reads a branch's name with `git symbolic-ref` | Stays its own item. That is a tag with the same name, in the skill's text |
