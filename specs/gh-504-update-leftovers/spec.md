# Spec: leftovers with links when extensions are updated (#504)

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**. Written against `main` at `6b1c4f5`.

A path **is the same entry** as another when both name one file in one folder, for example through a linked folder, or by
letter case on macOS. A **link** is an entry of its own: a symbolic link or a further hard link.

## Rules

- **R1** When an update no longer ships a file, and that file is a link to one the extension still has, or the other way
  round, cg leaves it on disk, no longer records it, and says so in one notice that names both files. This holds for notes,
  templates, skill files, hook wrappers and git-hook scripts. A hook wrapper's registration goes, as today.
  A hard link counts only while the two are still one file after the update. cg writes a file by replacing it, which
  separates a hard link: always for hook files, and for a note or template when the file that stays gets new content. The
  dropped one is then a file of its own, and the rule for any dropped file of its kind applies, as today. Two exceptions
  stay with the notice even then: a skill file, and a hook file whose name the new version changes only by letter case.
- **R2** A new version renames a note or template only by letter case, or ships a skill file as a note or template under
  such a name, or the reverse. When the user made one of the two names a link to the other, the new name takes over the
  record, and the old name counts as a file that is no longer shipped: R1 applies, or, when the two are separate files
  after the update, the rule for any dropped file of its kind.
- **R3** When an update or a remove keeps a file because of another extension, cg names as having it only the extensions
  that record that same entry, or whose record can't be read. When there is none, and another extension has a file that
  the kept one is a link to, cg prints the notice of R1 and names that file and that extension.
- **R4** A skill is installed for two targets, and one target's folder leads to the other's. Each file then counts as one:
  an update or a remove plans, writes, renames, deletes and reports it once, and records it under both paths. A record under
  either path counts for it. The `git mv` command that cg prints after a rename uses the path that git knows.
- **R5** cg names each file that stays only once in a run.

## Not changed

- Which files cg keeps, deletes or refuses, except as R2 and R4 say.
- The format of cg's records, and the rules of #414 for which names are one file.
- The check that another program changed a file while cg was running.

## Documentation

`docs/extensions.md`, "Install destinations": R1 for every kind of file, the other extension of R3, and R4. "Renamed files":
R2.

## Acceptance criteria

- **AC1** (R1) Tests with a hard link and a symbolic link for a note, and a symbolic link for a hook wrapper and a git-hook
  script. Each stays, isn't recorded, and is named in exactly one notice; the hook's registration is gone. A further test
  with hard links that the update separates, for an unedited note, a hook wrapper and a git-hook script: each dropped one is
  deleted without a notice, as before.
- **AC2** (R2) Tests on a file system that tells letter case apart, for a note, and for a skill file that becomes a note: a
  hard link, a hard link with new content, and a symbolic link in either direction. The new name has the new content without
  a refusal or a pending change, and the old one is either named or gone.
- **AC3** (R3) Tests for a note and a skill file, on update and on remove, with and without a third extension that records
  the file: only that one is named as having it, and otherwise the notice names the linked file and its extension.
- **AC4** (R4) Tests with linked target folders, in both orders of the targets: a file that is renamed by letter case,
  changed, edited and committed, deleted, or dropped. Each update succeeds, has one record per path, and says each thing
  once. The printed `git mv` command works. A further test adds the second target later.
- **AC5** (R5) The tests of #472 for a file that is named once pass unchanged.
- **AC6** All tests pass on Linux, macOS and Windows.
