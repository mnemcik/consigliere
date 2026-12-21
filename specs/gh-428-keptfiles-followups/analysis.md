# Analysis — remaining gaps when keeping a worktree's ignored files (#428)

Issue: https://github.com/mnemcik/consigliere/issues/428 (Bug, Low, M; scope agreed in
https://github.com/mnemcik/consigliere/issues/428#issuecomment-7853040825: items 3 to 6). Item 7 was added after that
(https://github.com/mnemcik/consigliere/issues/428#issuecomment-7853188649) and is proposed here as part of the scope.
Items 1 and 2 were fixed by #429.

Written against `main` at `3f4815a` (v2.6.1). Code references are to that commit.

## Problem (validated)

`cg worktree remove --keep-ignored` moves a worktree's ignored paths into a holding folder (`keptfiles.Keep`), then
runs `git worktree remove`; when git refuses, it moves them back (`keptfiles.Restore`).

| Item | Checked how | Result |
|---|---|---|
| 3. Directory modes | Probe: copy fallback forced, a tree with a `0755` and a `0555` directory kept and moved back | Confirmed, and wider than reported: `copyEntry` creates every directory `0700` on the way **out** too, so the holding folder has already lost the modes. File modes survive. |
| 4. Interrupted keep | Code: nothing is printed or recorded until `Keep` returns (`cmd/worktree.go`, `keepIgnored`), and `Prune` judges the folder by its name alone | Confirmed. After 14 days the only copy of a **still existing** worktree's files is deleted, without the user having been told where they were. A copy across filesystems can take long enough for Ctrl-C to hit it. |
| 5. Successor worktree | Probe: source directory replaced by a new one between `Keep` and `Restore`; code: `removeOn` checks only that the path is registered | Confirmed: the old worktree's `.env` lands in the new one. |
| 6. Backslash on Windows | Code: `fs.ValidPath` and `filepath.IsLocal` accept `d\n`; `keepOne` splits on `/` only | Confirmed by reading; not run on Windows. Git prints `/`, so no known caller hits it. Nothing is lost. |
| 7. Check and use of the holding root | Code: `Inside(root, path)` resolves the path, `Keep` creates and opens it by path again, `Restore` a third time | Confirmed by reading. Needs a process that can write the user's own config folder. |

## Recommendation

One PR, changes in `internal/keptfiles` and its caller:

- **3: copy directory modes, both ways.** Create a directory `0700`, fill it, then give it the original's permission
  bits. A copy then leaves what a rename leaves. The holding folder itself stays `0700`, so nothing in it becomes
  readable to others.
- **4: put the state in the folder's name.** The holding folder is called `incomplete-<final name>` from its creation
  until the outcome is known: git removed the worktree, or files stay in the folder for another reason. Then cg renames
  it to the final name and prints it. A killed run, at any point before that, leaves the `incomplete-` name (so does a
  final rename that fails). Retention never matches that name (in older cg versions either), so the files aren't
  deleted, and every `cg worktree create` and `remove` warns about such a folder until the user has dealt with it.
- **5: check that it is the same worktree.** Remember the identity (file ID and modification time) of the worktree's
  `.git` link file, and move back only when it is unchanged. `git worktree add` writes a new one for a new worktree;
  probed with git 2.54, a refused removal leaves it alone. Otherwise the files stay in the holding folder and cg says so.
- **6: read `\` as a separator on Windows,** where it can't be part of a file name. On other platforms it stays an
  ordinary character.
- **7: check the folder that is used.** Open the holding root once, check that opened directory, and create, fill,
  rename and move back from the holding folder through that handle.

### Alternatives considered

- **4, use the final name as soon as the paths are moved:** a run killed while git deletes the worktree, or during the
  move back, would still leave a live worktree's files in a folder that expires.
- **4, print the folder before moving:** simplest, but the line is lost with the killed run's output, and retention
  still deletes the files.
- **4, a record file next to the folder or in git's admin directory:** works, but adds a second thing that has to
  stay consistent with the folder, and older cg versions would still delete the folder.
- **4, move the files back automatically on the next run:** cg can't tell an interrupted run from one still going, and
  the last path may be a partial copy. Left to the user.
- **5, keep the worktree directory open until git is done:** exact on Linux and macOS, but on Windows Go opens it
  without delete sharing, which would block git's own removal.
- **5, compare the directory's file ID only:** Linux filesystems reuse the number for a new directory at once.
- **6, refuse such a path:** also safe, but blocks the removal over a path that has one clear meaning.
- **Fix only 3 and 4, close the rest as not planned:** defensible, as 5 to 7 are very unlikely. Not recommended: they
  touch the same few functions, and each is small.

## Impact on workspaces

Binary only; no template, skill or note changes, so nothing shows on `cg sync`. The final folder name and the text of
the kept list stay as they are. The list is printed once git is done instead of before it starts, and no longer when
the files were all moved back. New for users: a warning on `cg worktree create` and `remove` while an `incomplete-`
folder exists. Folders
that an interrupted run left before this change have a normal name and still expire.

## Size

M, as triaged: five small fixes, each with its own test. See [spec.md](spec.md) and [plan.md](plan.md).

## Open decisions for the owner

1. Item 7 in this PR (recommended), or left out.
2. An interrupted keep's folder is never deleted by cg, only warned about (recommended), or deleted after 14 days with
   a warning until then.
