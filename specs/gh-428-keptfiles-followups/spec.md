# Spec — remaining gaps when keeping a worktree's ignored files (#428)

Implements the recommendation of [analysis.md](analysis.md). Extends
[gh-360's spec](../gh-360-keep-ignored-files/spec.md); its K1 to K10 stay as they are unless named here. Each scenario
maps to at least one test. Written against `main` at `3f4815a`. Plan: [plan.md](plan.md).

## Terms

- **Holding root:** `<config root>/kept-worktree-files`.
- **Final name:** a holding folder's name as in K1. **Incomplete name:** `incomplete-` followed by the final name.
- **Copy:** the fallback for when a rename fails (K6).

## Directory modes (item 3)

- **M1** WHEN a directory tree is copied, by the keep or by the move back, THEN every directory in the copy has its
  original's permission bits (`rwx` for user, group and others), read-only ones included.
- **M2** The holding folder, and parent directories cg creates that aren't themselves a kept path, stay `0700`.
- **M3** On Windows directory modes aren't copied (there are none).

## An interrupted keep (item 4)

- **I1** The holding folder is created with the incomplete name and has it while paths move, while git deletes the
  worktree and while paths move back.
- **I2** WHEN the outcome is known and files stay in the folder THEN cg renames it to the final name and then prints it
  with the kept paths, as K2 does. That is when: git removed the worktree; the keep stopped at a path (K7); git failed
  partway, or cg can't tell whether the worktree is still registered (K10); not every path could be moved back (K10);
  or S2 applies. The list names the paths still in the folder, one that was moved back but whose held copy was only
  partly deleted included. WHEN the keep stopped with no path kept THEN the folder gets the final name too, and cg
  prints today's `kept nothing; holding folder …` line with it. WHEN every path moved back THEN the folder is deleted
  under its incomplete name and no kept list is printed, only the line that says the files were moved back.
- **I3** WHEN the process is killed before that rename THEN the folder keeps the incomplete name, and retention (K8)
  never deletes it, whatever its age.
- **I4** WHEN `cg worktree create` or `remove` starts and the holding root has folders with an incomplete name THEN cg
  prints one warning per folder on stderr. It names the folder and says that: a `cg worktree remove --keep-ignored`
  that was interrupted, is still running, or couldn't rename the folder left it; it may hold ignored files of that
  worktree, the last one possibly a partial copy; and cg won't delete it. The exit code doesn't change.
- **I5** WHEN a folder with the final or the incomplete name exists already THEN the keep refuses before moving
  anything (exit 2), and leaves that folder alone.
- **I6** The rename to the final name never replaces an existing entry. WHERE the platform or the filesystem has no such
  rename, cg checks that the name is free and then renames; an entry created between the two is the one case not
  covered. WHEN the rename fails (on Windows, after a few retries within about a second, since an open file in the
  folder blocks it) THEN the files stay under the incomplete name, cg prints that name in place of the final one, and
  the exit code is what it would have been.
- **I7** A message that gives the time after which retention deletes the folder (K10, S2) gives it only for a final
  name; for an incomplete name it says that cg won't delete the folder.

## A successor worktree (item 5)

- **S1** WHEN git refuses the removal after the keep and the worktree at the path is the one the paths came from THEN
  they move back as today (K10).
- **S2** WHEN it is another worktree, or cg can't tell, THEN nothing moves back, the files stay in the holding folder,
  and cg says so on stderr with the folder and the time after which retention deletes it (I7). The exit code is that of
  git's refusal, as today.
- **S3** It is the same worktree when its `.git` file has the same file ID and modification time as at the start of the
  keep, both read through the opened worktree directory that the files are moved from or to. WHEN `.git` can't be read
  at the start THEN the keep goes on, and S2 applies if git refuses.

## A backslash on Windows (item 6)

- **B1** On Windows, `\` in a path to keep or move back is read as `/`, before a trailing separator is dropped and
  before the check that the path is inside the worktree: `d\n` is kept as `d/n`, and `..\x` is refused. On other
  platforms `\` stays part of the name.

## The holding root (item 7)

- **H1** cg opens the holding root once per keep. After opening it, cg resolves the holding root's path, checks that the
  result isn't inside the worktree, and checks that it is the same directory as the opened one (`os.SameFile`). From
  then on the holding folder is created, filled, renamed, moved back from and deleted through the opened directory, without
  looking up the holding root's path again.
- **H2** WHEN they aren't the same directory THEN cg refuses the removal (exit 2) with nothing moved.
- **H3** WHEN the holding root's path is inside the worktree THEN cg refuses before creating anything there, as today.

## Documentation

- **D1** `docs/cg-subcommands.md` ("Keeping ignored files") and the help of `cg worktree remove` cover M1, I1 to I7
  and S2, including what to do with an incomplete folder. First check that no `cg worktree remove` is still running. If
  the worktree the files came from still exists, move back only the paths missing from it, and compare a path that is in
  both, as either one can be the partial copy. If it is gone, or another one was created at its path, take what is
  needed from the folder instead of moving it back as a whole. Then delete the folder.

## Not changed

- The final folder name, the text of the kept list and the exit codes of a run that isn't interrupted. (When the list
  is printed changes: I2.)
- The `/wrap` skill and every other template.
- Unreadable directories (`0000`) that have to be copied: the keep stops there and the original stays (K7).
- Folders left by interrupted runs of earlier versions: they have a final name and expire.
- Someone moving the opened holding root into the worktree after the check: no check on a path or handle prevents that.
