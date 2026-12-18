# Spec — keep ignored files of a removed external worktree (#360)

Implements the owner's amended C2 and the `--keep-ignored` rules of #277, agreed on
[#277](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7458252816) (the text in
[the question it answers](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7458215131)), under the
owner's decision to keep instead of ask
([#277](https://github.com/mnemcik/consigliere/issues/277#issuecomment-7445247690)). #359 shipped the stopgap
(ignored files send the worktree to the ask path); this replaces it. The analysis is #277's
([gh-277 analysis](../gh-277-external-repo-worktrees/analysis.md), C2 in its
[spec](../gh-277-external-repo-worktrees/spec.md)). Size M, one PR, released as `feat`.

## Scenarios

Each maps to a test.

- **K1** WHEN `cg worktree remove --keep-ignored` removes a worktree holding ignored paths THEN, after every check
  that can refuse the removal has passed and right before the worktree is deleted, each ignored path moves to the
  same path relative to the worktree root inside a new holding folder
  `<config root>/kept-worktree-files/<UTC YYYYMMDDTHHMMSSZ>-<repo folder name>--<slug>/`, an ignored directory as a
  whole, and the worktree and branch are removed. (`TestWorktreeRemoveKeepIgnored`, `TestKeepRenames`)
- **K2** It prints the holding folder and each kept path on stdout. (`TestWorktreeRemoveKeepIgnored`)
- **K3** WHEN nothing is ignored THEN nothing moves and no folder is created; without the flag, ignored files are
  deleted with the worktree as before. (`TestWorktreeRemoveKeepIgnoredNothing`)
- **K4** WHEN no home directory can be found (and `XDG_CONFIG_HOME` is unset) THEN cg keeps nothing and refuses the
  removal (exit 2). (`TestWorktreeRemoveKeepIgnoredNoHome`, `TestRoot`)
- **K5** WHEN a check refuses the removal (a dirty tree, unlanded commits) THEN nothing is moved.
  (`TestWorktreeRemoveKeepIgnoredAfterChecks`)
- **K6** WHEN a rename fails THEN the path is copied (directories, regular files with their mode bits, symbolic links
  as links) and the original deleted only after its copy completed. (`TestKeepCopiesWhenRenameFails`)
- **K7** WHEN a path can't be kept THEN cg stops before deleting the worktree, exits 2 naming the path, and leaves
  what it already kept in the holding folder, which it prints. (`TestKeepStopsOnUncopyable`)
- **K8** Every `cg worktree create` and `remove` run deletes the holding folders whose name's time is more than 14
  days old, judged by the name, touches no entry whose name doesn't match, and only warns on a failure.
  (`TestWorktreeKeptRetention`, `TestPrune`)
- **K10** WHEN git refuses to delete the worktree after the keep (a locked worktree; one with submodules without
  `--force`) THEN the kept paths move back into the worktree and the emptied holding folder is deleted; if that
  fails, cg says so and the files stay in the printed folder. When git instead fails partway through deleting
  (it has unregistered the worktree), the files stay in the holding folder and cg says so.
  (`TestWorktreeRemoveKeepIgnoredGitRefuses`, `TestWorktreeRemoveKeepIgnoredGitFailsPartway`, `TestRestore`)
- **K7** through the command: (`TestWorktreeRemoveKeepIgnoredKeepFails`); read-only directories are kept and pruned
  (`TestReadOnlyDirectories`).
- **K9** `/wrap` Phase 8 step 2 checks clean with `git status --porcelain --untracked-files=all`, removes with
  `cg worktree remove --repo <repo> --keep-ignored -- <slug>` (and `--keep-ignored --force --` in the
  unlanded-commits case), names the kept files in its summary, and asks (step 3) when a path can't be kept. Step 3
  is unchanged. (Skill text.)

## Calls within the agreement

- **Which ignored paths.** The agreed text names `git status --porcelain --ignored --untracked-files=all` and says
  an ignored directory moves as a whole. With `--untracked-files=all`, git's default (`traditional`) ignored mode
  lists every file inside an ignored directory, not the directory, and loses empty ignored subdirectories. cg uses
  `--ignored=matching`, which lists an ignored directory as one entry (never one holding a tracked file) and the
  same ignored files otherwise, so the directory moves as a whole, as the text says.
- **Exit code** of a keep failure and of no home directory: 2 (`ExitDirty`), like the other refusals. `/wrap` takes the
  `--force` path only on an error line that starts `Error: unlanded commits on branch`, so a path name inside a keep
  failure's message can't select it.
- **The move** renames between parent directories opened through roots at the worktree and the holding folder, never
  replacing an entry (Linux `RENAME_NOREPLACE`, macOS `RENAME_EXCL`; Windows `FileRenameInformation` relative to the
  destination directory's handle, without replace); other platforms always copy through the roots. A path whose copy completed but whose original was only partly deleted is reported as kept.
- **A holding folder inside the worktree** (links resolved) is refused, since the removal would delete it.
- **Submodules:** their ignored files aren't listed by the superproject's `git status`, so they aren't kept.
- **No home** is checked only when there is something to keep; retention without a config root does nothing.
- **Holding folder mode** `0700` (kept files can be secrets); the folder must be new.
- **A registered worktree whose directory is gone** has nothing to keep; the removal goes on as without the flag.
- **Git's own refusal after the keep** (K10): the agreed text keeps files only once no check can refuse; git can
  still refuse (a locked worktree), so cg reverses the move rather than leave the worktree without its files.
- **Read-only directories** get owner write permission where cg deletes them (the copy fallback's original, an
  expired holding folder), so a kept module cache can be moved and pruned.
