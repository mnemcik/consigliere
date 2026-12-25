# Spec: two leftovers when extensions are updated (#472)

See [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against `main` at `7a50b05`.

## Rules

- **R1** When an update drops a skill file that is a hard link or a symbolic link to a file the extension still has (a
  note, a template or a skill file), or that such a file links to, cg leaves it on disk and no longer records it, as
  today. It now prints one notice that names the file and the file it was linked to, and says that cg didn't delete it
  and no longer manages it.
- **R2** cg prints no such notice when both paths are the same entry in the same folder, for example through a linked
  skill folder or after a rename by letter case. Nothing is left behind then.
- **R3** cg names the file only once in a run, also when the whole skill is dropped.
- **R4** An update may rename a note or template that two extensions share, and that the user deleted, also when the
  other extension already records the new name. "Rename" means what A3 of #414 means. The note stays deleted.
- **R5** R4 doesn't apply when a file with the new name exists, or when the other extension records both names. Then
  the check decides as today.

## Not changed

- Which files cg deletes, keeps or refuses to delete.
- The format of cg's records, and the check for two extensions that never shared the note.

## Documentation

`docs/extensions.md`, "Install destinations": the notice of R1, and that extensions sharing a note can be updated
together or one after the other.

## Acceptance criteria

- **AC1** (R1, R3) Tests with a hard link to a template, to one whose content changes in the same update, and to another
  skill file; with a symbolic link to a template; and with a template that is itself a symbolic link to the skill
  file. Two of them drop the whole skill. In each, the file stays, isn't
  recorded, and is named in exactly one notice.
- **AC2** (R2) The tests with linked skill folders and renames by letter case find no such notice.
- **AC3** (R4) A test with the real commands: two extensions share a deleted note and both rename it. Updating both at
  once, the first and then the second, and the reverse all work. Both record the new name, and the note stays deleted.
- **AC4** (R5) The check refuses the rename when the other extension's file with the new name exists and is a separate
  file, and when the other extension records both names.
- **AC5** All tests pass on Linux, macOS and Windows. The one existing expectation that changes is in
  `TestCheckFilesOwnRenameOfADeletedNote`: the other extension has the new name and no file exists.
