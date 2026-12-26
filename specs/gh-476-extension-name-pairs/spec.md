# Spec: names that are one file, and an undo that takes back another program's edit (#476)

See [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against `main` at `a038f46`.

## Rules

- **R1** Wherever cg compares the names of files that extensions install, two names that differ only by full Unicode case
  folding count as one, on every system: `straße.md` and `strasse.md`, or a name with the ligature `ﬁ` and the same name
  with `fi`. Names that count as one today still do. A folder inside a skill that a new version renames this way keeps its
  old name on disk and in git, as today, and cg prints no `git mv` command for it.
- **R2** When an install, update or restore stops at the step that gives files their new names on disk, because another
  program changed one of them or because a rename fails, cg takes back the renames it made and changes no file's content.
  The error is the same as today, and names a file whose old name couldn't be put back. The step covers notes, templates,
  hook wrappers and git-hook scripts; skill files get their names later, and their undo stays as it is.

## Not changed

- What cg does with two names that count as one: it refuses them within one extension, and follows a rename.
- The undo after any later step (#494).
- How cg compares git refs, and project and area names.

## Documentation

`docs/extensions.md`: "Install destinations" says that letters such as `ß` and `ss` count as the same; "An update that
fails or is cut off" says what R2 leaves alone.

## Acceptance criteria

- **AC1** (R1) `ß`/`ss`, `ẞ`/`ß`, `ﬁ`/`fi` and `ŉ`/`ʼn` compare as one, and the pairs that existing tests keep apart stay
  apart. Names with several marks in another order still compare as one: U+03B1 U+0345 U+0301 and
  U+03AC U+0345. A test over all Unicode characters
  shows that names equal under today's rule or under full case folding are equal.
- **AC2** (R1) An extension that ships `straße.md` and `strasse.md` as notes is refused on every system, before anything
  is written.
- **AC3** (R1) An update that renames a note from `strasse.md` to `straße.md` keeps the user's edit under the new name where
  the disk takes both as one file (skipped elsewhere). There, an update that renames a skill file the same way
  prints a `git mv` command that works, and its text doesn't say that only the case changed. One that renames a folder
  inside a skill prints none, and git still has each file once after everything is committed.
- **AC4** (R2) Another program replaces a file after cg copied it and before cg renames it. cg stops, the file holds the
  other program's content, and a file renamed earlier in the same step has its old name again. The same when the second
  rename fails instead: another program's edit made since the copy stays. Both run where the disk ignores letter case.
- **AC5** All existing tests pass unchanged on Linux, macOS and Windows.
