# Analysis — cg runs that install or remove git hooks at the same moment (#185)

Size **M**: one pull request, more than the few lines the triage assumed. Written against `main` at `7a50b05`.

## Problem

Every session start, and every command that installs, updates or removes extensions, checks cg's git hooks
(`githooks.Ensure`). It moves a user's own hook to `<hook>.pre-cg`, puts cg's dispatcher in its place, and undoes that
when the last approved script goes. Nothing stops two runs from doing this together.

The issue lists three symptoms. They have three causes, and one lock alone would fix only the first.

| Symptom | Cause | Shown by |
|---|---|---|
| Windows: `round 0: no dispatcher installed` | Two runs at once. One links the user's hook to `.pre-cg` and then can't delete the old name, because another run is reading the file. | **Confirmed.** Probe on GitHub's Windows runner ([run](https://github.com/mnemcik/consigliere/actions/runs/51675464947)): 4 of 25 repositories, each with `remove …post-commit: The process cannot access the file because it is being used by another process`. In 4 repositories a run also failed to replace `cg-hooks.allow` (`Access is denied`) |
| macOS: `user hook lost; .pre-cg holds ""` after good rounds | A failed `git` call read as an answer. `Ensure` treats a script whose `git hash-object` failed as not approved, so it removes the dispatcher. | **Likely.** By reading the code, only `uninstall` takes `.pre-cg` away, and in this test it runs only when that call fails or gives another id. A `git` that fails now and then reproduces it ([comment](https://github.com/mnemcik/consigliere/issues/185#issuecomment-7989391214)). The CI logs don't show the failed call, and 25 repositories with 60 rounds each on GitHub's macOS runner had none. |
| macOS: the test hangs | Not cg's hook code. In both logs one `Ensure` is left, and it waits in `syscall.forkExec` for a child process that never started its program. | **Seen in both logs, cause open.** CI runs these tests with Go's race detector, and #485 shows it crashing in a helper process on the same runner. |

**What users can meet:**

- **On every system:** when sessions start together right after the first hook is installed, all but one can report
  `both <hook> and <hook>.pre-cg exist; move one of them away`, although nothing is wrong. The probe had it in 11
  of 25 repositories on Windows, 1 of 25 on GitHub's macOS runner and 18 of 24 on a Mac.
- **On Windows it can be permanent.** The hook then exists under both names, so every later run stops with that
  message, and the extension's scripts don't run until the user deletes a file.
- **A user's hook can be deleted.** `uninstall` checks that the file is cg's dispatcher and deletes it in a second
  step. If another run puts the user's hook back in between, that is what gets deleted. Found by reading the code. The same
  mix of an installing and a removing run explains the dispatcher that was once found in `.pre-cg`.
- **After a failed `git` call the extension's scripts stop running** until the next run, without a word on why.

## Recommendation

1. **One run at a time.** `Ensure` takes a lock, `cg-hooks.lock` in the shared git folder, before it reads what is
   approved, and keeps it until it is done. It is the kind of lock landings and renames use already
   (`internal/worktree/landlock.go`), with a name of its own.
2. **"Couldn't find out" is never an answer.** When a `git` call or a read fails, cg removes no hook and says why. To
   compare a script with its approved version it needs no `git` process: `gitx` computes git's id for a file itself
   already (since #467).
3. **A half-done move is finished, not reported.** When both names are the same file, cg completes the move, in the
   direction that is wanted now. This also repairs workspaces that are stuck today.

**Why not the lock of #499** (`cg-rename.lock`): the commands that call `Ensure` hold it already, some for as long as a
download takes. A session start would have to wait for that. The new lock is held for a fraction of a second, and
always taken last: while cg holds it, it takes no other lock and runs no git command that starts a hook. So the two can't block each other.

## Alternatives

- **Only the lock.** Fixes Windows. The macOS failure stays: one failed `git` call still removes the dispatcher.
- **Safer file operations without a lock** (retry, compare before each step). There is no "delete only if it is still
  this file", so the user's hook could still be lost.
- **Look first, and lock only when something has to change.** Saves most session starts the lock. But the look reads the
  hook files, and on Windows a file that is being read can't be deleted or replaced: the failure would come back.
- **Make the test tolerant.** Hides a fault that users can meet.

## Limits

- An older cg takes no lock. While one runs beside a new one, a user's hook can still be lost, also when the new cg takes
  the older one's unfinished move for one that was cut off. It needs both within the same moment, and ends once every cg
  on the machine is new.
- Another program that changes `.git/hooks` at that moment isn't held back either (as in #494, point 2).
- An extension source that only the store layout of an older cg holds is still taken for missing when `git` fails on it.
  The dispatcher then goes until the next check; the user's hook is safe.
- The macOS hang isn't fixed here. Fewer processes started may make it rarer; that isn't shown.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-25, and the text of all issues ("githooks",
"git hook", "pre-cg", "dispatcher", "cg-hooks.allow", "lock file", "concurrent sessions", the test's name), in
`mnemcik/consigliere`, `mnemcik/cg-extensions`, `mnemcik/cg-extensions-registry` and `mnemcik/claude-marketplace`.

- **#499** (open, in work): makes extension commands and renames take turns. Same kind of lock; this item is built on
  it and starts once it has merged.
- **#485** (open): the race detector crashes in a helper process on macOS. It gets the hang of this test, which looks
  like the same family; it stays its own item.
- **#494** (open), point 2: an undo that overwrites another program's change. Stays its own item.
- **#500** and **#488** (open): the text of the dispatcher (temporary folder in the sandbox; names it prints). Not
  touched here.
- **#285** (open): one shared helper for atomic writes. `githooks` has one of the four; not changed here.
- **#467** (closed): brought the function that computes git's id for a file. Reused.
