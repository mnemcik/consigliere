# Spec — a landing takes turns with the commands that change the workspace (#501)

See [analysis.md](analysis.md). Size **M**, delivered as one pull request ([plan.md](plan.md)). Written against `main`
at `31266cc`.

**The workspace's lock** is `cg-rename.lock` in the shared git folder, which the commands of #499, a rename and the pull
at session start hold. **The landing's lock** is `cg-land.lock` there.

## The change

- **L1** A `local` landing takes the workspace's lock before the landing's lock and before it rebases, and keeps both
  until it ends, whether it succeeds or fails.
- **L2** WHEN another process has the workspace's lock, THEN a `local` landing says once on stderr that it waits, and
  goes on when the lock is free. After 60 seconds it stops with exit code 4. The text says that another cg command is
  working in this workspace, that nothing has landed, and that there is no file to delete.
- **L3** After the push and its check, WHEN a checkout has the landing branch and isn't at the landed state yet, THEN a
  `direct-to-main` landing takes the workspace's lock. Once it has the lock it looks at that checkout again, and it keeps
  the lock until the checkout is updated or left alone. Nothing up to then waits for it. A landing branch that is
  checked out nowhere is moved without the lock, as today. A checkout whose folder is missing, or that has commits which
  aren't on `origin`, gets today's note at once, without the lock. One with uncommitted changes waits: they can be the
  other command's. If it still has some after that, it is left alone as today, with or without the lock (L5), and the
  note names `git pull --rebase` instead of `git pull --ff-only`: after a commit there, only the first works (also in
  L4). A rename's own notes stay as they are.
- **L4** WHEN another process has the lock at L3, THEN the landing says once on stderr that the push succeeded and that
  it waits to update the checkout. After 10 seconds it leaves the checkout as it is. Unless the checkout is up to date by
  then, the landing says that it wasn't updated because another cg command is working there, and how to catch up: once
  that command has ended and its changes, if there are any, are committed or stashed, run `git pull --rebase` there. The
  landing has succeeded: exit code 0, and stdout is the same as without the wait.
- **L5** WHEN the workspace's lock can't be taken for another reason than L2 or L4 (a lock file that can't be opened,
  for example), THEN the landing warns on stderr that it isn't protected against another cg command at the same time,
  and goes on as today. What stops it today, such as a landing's lock that can't be opened, still does.
- **L6** A landing that cg itself set off through a git hook (the mark of #499, C7) tries the workspace's lock once
  instead of waiting. WHEN it is taken, THEN a `local` landing goes on as in L5, to the landing's lock, where it waits as
  today; a `direct-to-main` landing leaves the checkout as in L4. While a landing has the workspace's lock, what it
  starts carries the mark, so a command of #499, C1, in a `post-merge` hook doesn't wait for the landing that waits for
  the hook. As in #499, the mark changes nothing for a rename.
- **L7** A rename lands under the lock it already has. It doesn't take it again, and still updates the main checkout.
- **L8** The lock is that of the repository the landing works on. A landing outside a workspace takes it too.
- **L9** The docs say it: `docs/extensions.md` (One command at a time), `docs/cg-subcommands.md` (exit code 4, and the
  landing of `local` and `direct-to-main`), `docs/renaming-projects-and-areas.md` (a rename and a landing take turns
  too), the help of `cg worktree land`, and what the wrap skill says about exit code 4.

Not changed: a `pr` landing; which checkout a landing moves, and when it leaves one alone; the landing's own lock; what
the commands of #499 and the pull do; that a landing goes by the settings it read before a wait (#512).

## Acceptance criteria

A1 and A2 fail without the fix.

- **A1 — a command that succeeds.** A landing that changes `.cg.json` is started while `cg extension install` in the
  main checkout is between its first write and its save of `.cg.json`. When both have ended, before anything is done by
  hand, the checkout's `.cg.json` has the extension, and it has the landed change if the checkout's commit has it. Then
  the install is committed there. For `local`, the landing is run again if it was refused; for `direct-to-main`, the
  note that the landing gave is followed. No conflict comes up, and `.cg.json` has both. (The file has cg's own format, and
  the landed change is away from the extension's entry.) For both strategies.
- **A2 — a command that fails.** The same with an install that fails after its first write, and a landing that changes
  `CLAUDE.md` too. When both have ended, the main checkout is at the landed commit, `git status` is clean, and nothing
  of the extension is left. For both.
- **A3 — the other order.** An install that starts while a landing moves the checkout waits, and ends with both changes
  in the main checkout. For both.
- **A4 — the wait runs out.** `local`: exit code 4, the landing branch and the checkout haven't moved, and the next
  `cg worktree land` lands. `direct-to-main`: exit code 0, the commit is on `origin`, the SHA is on stdout, the checkout
  hasn't moved, and the note says how to catch up. Following that note works when the other command left nothing, and
  when its changes were committed (away from what landed, as in A1). With the landing branch checked out nowhere, the
  landing neither waits nor gives that note.
- **A5 — the push doesn't wait.** With the lock held, a `direct-to-main` landing has pushed before it says that it waits.
  A `pr` landing never waits.
- **A6 — a rename and a landing.** Started while the other one runs, in both orders and for both strategies, both end
  without a timeout, and a rename updates the main checkout as before.
- **A7 — a git hook.** A `post-merge` hook that runs a command of #499 during a landing finishes without waiting. For
  both.
- **A8 — no lock possible.** With a lock file that can't be opened, both landings warn and land.
- **A9 — two landings at once** both land, and leave the main checkout clean and at the last landed commit. For both.
- **A10** The existing tests pass on Linux, macOS and Windows. None is removed or weakened. One changes its expected
  text: a rename that waits for a local landing now waits at the workspace's lock and says so.
