# Analysis — an extension command can undo part of the automatic rename (#499)

Size **S**. Written against `main` at `7a50b05`.

## Problem

`cg session pull-latest` starts a rename as a process of its own (`runSessionRename`, `cmd/session_names.go`). The
rename lands a commit and moves the main checkout to it, which rewrites `CLAUDE.md`, `.cg.json` and the indexes.

The extension commands read the same files early and write them late:

| Command | Reads | Writes | In between |
|---|---|---|---|
| `cg extension install`, `update` | `.cg.json` in `requireWorkspace` | all of `.cg.json` in `recordEntry` | a fetch, all checks, the files |
| the same, when they fail | the files they may change, before the first write | all of those files (`Undo.Restore`) | the write that failed |
| `cg extension remove` | `.cg.json` | all of it (`cfg.Save`) | the files it removes |
| `cg init --force` | `.cg.json` | all of it, and again for each restored extension | a fetch |

A rename that lands in between is overwritten with what was read before it. No later rename repairs that: it looks for
folders and files with an old name, and there are none left. The review of
[#493](https://github.com/mnemcik/consigliere/pull/493#pullrequestreview-6501135388) reproduced it for an install that
succeeds and for one that fails.

More places have the same gap. They were found by reading the code, not by a run:

- **The pull at session start** (`session.PullLatest`). A rename made on another computer arrives through it, also
  without the user. It skips a checkout with changes, but during the fetch of an install there are none yet.
- **`cg sync --apply`** reads and rewrites `CLAUDE.md` and notes. It is often run after an update of cg, when the
  renames happen too.
- **`cg extension resolve` and `cg migrate --apply`** read and rewrite notes, or project and area files.

In the last two points nothing is fetched in between, so the moment is much shorter.

The rename already holds an OS file lock for its whole run: `cg-rename.lock` in the shared git folder
(`AcquireRenameLock`). Nothing else takes it.

## Recommendation

**The commands take the rename's lock, before they read anything, and keep it until they end.** One helper takes it, and
every command above goes through that helper. The rename itself doesn't change.

- What a command read stays true until it is done, so its save and its undo need no change.
- The OS drops the lock when a process ends, however it ends. Nothing can be left locked.
- Two of these commands at the same time also stop overwriting each other's `.cg.json`. The spec of #440 left that out.
- The cost is waiting. The second one waits up to 60 seconds and then stops without a change. A rename at session start
  that can't get the lock is tried again at the next session start, as now when another rename runs.

The session-start pull takes the same lock, only while it moves the checkout. It can't wait long, because Claude Code
ends the hook after 30 seconds. So after 2 seconds it skips the pull and says so; the next session start pulls.

## Alternatives

- **A careful save:** read `.cg.json` again just before writing, and change only the own entry; on a failure, put back
  only files that nobody else changed. No waiting. But it needs two mechanisms, one for the save and one for the undo,
  and between the last look and the write there is still a gap. The undo also has to decide what to do with a file that
  both changed. That is point 2 of #494.
- **The lock only for the writing part,** after the fetch. It makes the wait shorter, but everything checked before it
  (names, commands, skills, destinations) has to be checked again with the new `.cg.json`.
- **A new lock at each place where cg moves a checkout,** taken by the extension commands too. It would also cover
  `cg worktree land`. But a land would then wait for an extension's download, and could fail after its push. Too much
  for this fix.

## What stays open

- **`cg worktree land` in another session** can bring a rename that someone pushed into the main checkout during an
  extension command. That rename also has to be new on `origin` since the last session start. Not covered.
- **`git pull`, an editor or another program** doesn't know cg's lock. For what an undo overwrites then, see #494.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace; the text of all issues in the first three for the lock and for
`.cg.json` being overwritten.

| Issue | In common | What happens to it |
|---|---|---|
| [#494](https://github.com/mnemcik/consigliere/issues/494) (open), point 2 | An undo overwrites what another program changed | Stays open. This removes the case where the other program is one of these cg commands |
| [#476](https://github.com/mnemcik/consigliere/issues/476) (open), point 2 | The same undo, during a rename of a file | Stays open, for the same reason |
| [#219](https://github.com/mnemcik/consigliere/issues/219) (open) | An automatic `cg sync` with a lock of its own, `cg-sync.lock` | Stays open. It should take this lock instead of a new one |
| [#285](https://github.com/mnemcik/consigliere/issues/285) (open) | How `.cg.json` is written | Stays open. The writing doesn't change here |
| [#433](https://github.com/mnemcik/consigliere/issues/433) (closed) | Brought the automatic rename and its lock | Its behaviour stays |
| [#440](https://github.com/mnemcik/consigliere/issues/440) (closed) | Its spec left out two cg runs at the same time | Now covered for these commands |
