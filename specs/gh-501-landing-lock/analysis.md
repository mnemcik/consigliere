# Analysis — a landing during an extension command can be partly undone (#501)

Size **M**, as triaged. Written against `main` at `31266cc`.

## Problem

`cg worktree land` moves the main checkout to the landed commit. An extension command, `cg init`, `cg sync --apply` or
`cg migrate --apply` that runs there at that moment writes back what it read before. The landed changes to those files
are then undone in the checkout, as uncommitted changes. Nothing reports it, and the next commit there can make it
permanent.

Since #499 these commands, the rename and the pull at session start take turns through one lock, `cg-rename.lock` in the
shared git folder. A landing doesn't take it.

**Reproduced** at `31266cc` with a throwaway test, in a container (Go 1.26.12, Linux). A landing that changes `.cg.json`
and `CLAUDE.md` ran right after the first file an install wrote:

| Landing | Install succeeds | Install fails |
|---|---|---|
| `local` | landed `.cg.json` undone | landed `.cg.json` and `CLAUDE.md` undone |
| `direct-to-main` | the same | the same |

The landing reported success each time. With `pr` a landing moves no checkout, so it isn't affected.

**Where a landing moves a checkout** (found by searching the code for the git commands that do):

- `landLocal`, through `advanceLanding`. Here moving the checkout *is* the landing.
- `landDirect`, through `syncLandingCheckout`, after the push. The landing has already succeeded then. When the checkout
  can't be updated, for example because it has uncommitted changes, the landing says so and still succeeds.

The rename lands through the same two functions, but it already holds the lock.

## Recommendation

**A landing takes the same lock, only for the part that moves the checkout.**

- **`local`:** before the landing's own lock (`cg-land.lock`), and until the landing ends. If it is still taken after
  60 seconds, the landing stops with exit code 4 and nothing has landed, as when another landing keeps it waiting today.
- **`direct-to-main`:** after the push, around the update of the checkout. It waits 10 seconds at most, because the
  landing has already succeeded and the update is only a service. If the lock is still taken then, the landing succeeds,
  and says that the checkout wasn't updated and how to do that. Nothing before or during the push waits.

**The triage note** asks for this "without making landings wait for a download". A landing that pushes meets that, except
for up to 10 seconds after the push. **A `local` landing doesn't:** there, moving the checkout is the landing, so it
either waits or risks the damage. That is the decision for the maintainer.

**The order matters.** A rename takes the workspace's lock and then the landing's. A landing has to take them in the same
order, or the two could wait for each other. The landing's own lock stays: an older cg on the same machine knows only
that one, and it still keeps landings apart when the workspace's lock can't be taken.

**Why 10 seconds.** Another landing, or the pull at session start, usually has the lock for a few seconds, and the update
then still happens. After an install the checkout has uncommitted changes, so a longer wait would mostly end without an
update anyway. The check after the push can already take over a minute when the remote is unreachable. With another
minute on top, a caller with a limit of two minutes could stop a landing that has succeeded before it prints its commit.

**What it costs:**

- A `local` landing can wait for an extension command that is downloading, and has to be run again when that takes more
  than a minute.
- After a push during a download, the main checkout can stay behind until somebody pulls there. The next session start
  tries that too.
- A command waits for a `local` landing from its rebase to its end, also while git asks for a signature or runs hooks.
  That normally takes seconds.
- After an install, its changes are uncommitted in the main checkout. A local landing that changes the same files is then
  refused with exit code 6, and one that pushes leaves the checkout where it is. Both are so today for any uncommitted
  change. Nothing is lost.
- A rename that a `post-merge` hook starts during a `direct-to-main` landing waits for the landing that waits for the
  hook, and stops after 60 seconds. #499 decided that the mark for hooks doesn't change a rename. Under `local`, and in
  the pull at session start, it is so today.

## Alternatives

- **Don't wait: skip or refuse at once.** Two sessions that push at about the same time would then get in each other's
  way: the second would leave the main checkout behind, which today it updates.
- **A local landing that goes on without the lock after the wait.** It never fails because of a download, but the
  damage this issue is about is back in just that case.
- **The extension commands give up the lock while they download.** Landings would hardly ever wait. But everything
  checked before the download has to be checked again after it, in each command. #499 rejected this for the same reason.
- **The commands look for a moved checkout before they write.** Between the look and the write there is still a gap, and
  the undo of a failed command needs a mechanism of its own.

## What stays open

- **The session's own worktree.** A landing rebases it. An extension command that runs in that same worktree at the same
  time has the same problem, when the landing pushes. One session would have to do both at once. Covering it would make
  every push wait for a download.
- **`git pull`, an editor or another program** doesn't know cg's lock.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions and
cg-extensions-registry; the text of all issues there for landings, the checkout and the locks; the links to this issue
and from it.

| Issue | In common | What happens to it |
|---|---|---|
| [#499](https://github.com/mnemcik/consigliere/issues/499) (closed) | Brought the shared lock, and left landings out | Its rules stay. This adds the landing |
| [#512](https://github.com/mnemcik/consigliere/issues/512) (open) | What waits for a landing goes by the settings from before the wait | Stays open, and gets smaller. A rename will wait for a landing at the first lock, and since #508 it reads the settings after that wait. Left for #512: a `cg worktree land` that waits, now for either lock, and a rename that tries again after another commit landed first |
| [#508](https://github.com/mnemcik/consigliere/issues/508) (closed) | The rename reads its settings after the wait | Stays as it is |
| [#219](https://github.com/mnemcik/consigliere/issues/219) (open) | An automatic `cg sync`, which is to take this lock too | Stays open. Landings and that job will then take turns as well |
| [#520](https://github.com/mnemcik/consigliere/issues/520), [#459](https://github.com/mnemcik/consigliere/issues/459) (open) | The same two functions pick the wrong checkout, or none | Stay open. Which checkout is moved doesn't change here |
| [#461](https://github.com/mnemcik/consigliere/issues/461) (open), point 1 | `GIT_DIR` decides which repository a landing works on | Stays open. The landing takes the lock of the repository it works on |
| [#494](https://github.com/mnemcik/consigliere/issues/494), [#476](https://github.com/mnemcik/consigliere/issues/476) (open), point 2 of each | An undo overwrites what another program changed | Stay open, for programs other than cg |
| [#146](https://github.com/mnemcik/consigliere/issues/146) (closed) | Brought the update of the main checkout after a push | Stays as it is |
