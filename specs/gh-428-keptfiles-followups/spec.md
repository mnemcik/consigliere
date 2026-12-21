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

- **I1** WHILE a keep is moving paths THEN its holding folder has the incomplete name. WHEN the keep ends, with every
  path kept or stopped at one it can't keep (K7), THEN the folder has the final name before cg prints it.
- **I2** WHEN the process is killed during the keep THEN the folder keeps the incomplete name, and retention (K8)
  never deletes it, whatever its age.
- **I3** WHEN `cg worktree create` or `remove` starts and the holding root has folders with an incomplete name THEN cg
  prints one warning per folder on stderr, which names the folder and says that it holds ignored files from an
  interrupted (or still running) `cg worktree remove --keep-ignored`, that its last path may be a partial copy, and
  that cg won't delete it. The exit code doesn't change.
- **I4** WHEN a folder with the final name exists already THEN the keep refuses before moving anything, as today.
- **I5** WHEN the rename to the final name fails THEN the files stay in the folder with the incomplete name, cg prints
  that name in its place, and the removal goes on.

## A successor worktree (item 5)

- **S1** WHEN git refuses the removal after the keep and the worktree at the path is the one the paths came from THEN
  they move back as today (K10).
- **S2** WHEN it is another worktree, or cg can't tell, THEN nothing moves back, the files stay in the holding folder,
  and cg says so on stderr with the folder and the time after which retention deletes it. The exit code is that of
  git's refusal, as today.
- **S3** It is the same worktree when its `.git` file has the same file ID and modification time as at the start of the
  keep, both read through the opened worktree directory that the files are moved from or to.

## A backslash on Windows (item 6)

- **B1** On Windows, `\` in a path to keep or move back is read as `/`, before the check that the path is inside the
  worktree: `d\n` is kept as `d/n`, and `..\x` is refused. On other platforms `\` stays part of the name.

## The holding root (item 7)

- **H1** cg opens the holding root once per keep. The check that it isn't inside the worktree applies to that opened
  directory, and the holding folder is created, filled, renamed, moved back from and deleted through it, without
  looking up the holding root's path again.
- **H2** WHEN the opened directory isn't the one the check resolved THEN cg refuses the removal (exit 2) with nothing
  moved.
- **H3** WHEN the holding root's path is inside the worktree THEN cg refuses before creating anything there, as today.

## Documentation

- **D1** `docs/cg-subcommands.md` ("Keeping ignored files") and the help of `cg worktree remove` cover M1, I2, I3 and
  S2, including what to do with an incomplete folder: move what is needed back into the worktree, then delete it.

## Not changed

- The output, folder name and exit codes of a run that isn't interrupted.
- The `/wrap` skill and every other template.
- Unreadable directories (`0000`) that have to be copied: the keep stops there and the original stays (K7).
- Folders left by interrupted runs of earlier versions: they have a final name and expire.
- Someone moving the opened holding root into the worktree after the check: no check on a path or handle prevents that.
