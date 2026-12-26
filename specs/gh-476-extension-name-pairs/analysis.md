# Analysis: names that are one file, and an undo that takes back another program's edit (#476)

Checked against `main` at `a038f46`. Both points of the issue are valid. Size **S**.

## 1. `ß` and `ss`

**Cause.** `foldName` (`internal/extension/dest.go`) folds letter by letter: it upper-cases and then lower-cases each one.
A letter that folds to several, such as `ß` to `ss`, stays as it is. Unicode calls the version that covers these
*full case folding*, and APFS uses it.

**Evidence** (macOS, APFS, temporary folders):

- An extension with the notes `straße.md` and `strasse.md` installs without an error, and leaves one file.
- For every printable character from U+0080 to U+1FFFF, and those `foldName` ignores, a file was created with that
  character in its name and looked up under its folded, lower-case, upper-case and decomposed form. APFS found several
  that `foldName` tells apart: `ß`, `ẞ`, the ligatures `ﬀ` to `ﬆ`, the Armenian ligatures, `ŉ`, `ẚ` and `և`.
  With full case folding added as in option A, none was left, and no pair that counts as one today came apart.

**Who else uses it.** `destKey`, built on `foldName`, is what the check for two files of one extension, the check against
other extensions, the reserved places, renames, the approval of older git-hook paths and the lookup of shipped notes in
`cg migrate` compare. Changing `foldName` corrects them all. Before cg deletes a file, it also asks the disk whether two
names are one file, so a coarser comparison deletes nothing more. One place compares by `strings.EqualFold` instead: a
folder inside a skill that the new version renames (`planSkills` in `internal/extension/skills.go`). It stays so. For a
folder renamed by letter case, cg prints a `git mv` command and leaves the folder's name on disk, which works because git
ignores case there. Git doesn't take `ß` and `ss` as one: after such a command it sees the folder on disk as a second,
untracked one, and the next commit of everything has both. Tried on macOS.

**Options.**

- **A, recommended:** add `cases.Fold` of `golang.org/x/text` inside `foldName`, between decomposing the name and today's
  folding. Before the decomposing, it would tell apart some names with several marks that count as one today. The module
  is already a dependency.
- **B:** a list of the special letters in cg. It has to be kept by hand, and gains nothing.
- **C:** ask the disk only. The answer would then differ by system; #414 decided that it is the same everywhere.

**Cost of A.** On Linux and Windows the two names are two files, and cg still counts them as one. Letter case already works
that way on Linux. The effects, all needing two such names:

- An extension that ships both is refused. One that is already installed keeps working and can be removed, but can't be
  updated until its author renames a file, and an update of all extensions stops at it before changing anything.
- When a new version renames `strasse.md` to `straße.md` and the user had deleted the old one, the new one counts as deleted
  too and isn't installed. If the user has a file of their own under the new name, cg keeps it and reports the
  extension's version as pending, instead of refusing the update. If that file is an exact copy of the old version, cg
  updates it.
- Two extensions, one with `strasse.md` and the other with `straße.md` in one folder, can't be installed together.
- `cg migrate` leaves out a note of the user's own when an extension has one under the other name.

None of them deletes a file or overwrites the user's own content.

## 2. "changed while cg was running" puts the old content back

**Cause.** `ApplyWith` (`internal/extension/apply.go`) copies the files it may change, then renames files on disk
(`renameOnDisk`), then writes. When `renameOnDisk` finds that another program replaced a file, `ApplyWith` runs the full undo.
That compares each file with its copy and writes the copy back over the other program's content.

**Evidence.** A test that replaces the file between the copy and the rename ends with "changed while cg was running", and
the file holds the old content.

At that point the run has written no content. All it can have done is rename files.

**Options.**

- **A, recommended:** when the rename step fails, take back only the renames.
- **B:** make every undo recognise what the run itself wrote, and leave the rest. That is point 2 of #494: it covers the whole
  run and needs its own design. A stays right with it.

## Related issues

Searched: the titles of all open issues, and of those closed since 2026-09-27, in `mnemcik/consigliere`,
`mnemcik/cg-extensions` and `mnemcik/cg-extensions-registry`; and the text of all issues in the three for these subjects.

| Issue | In common | What happens to it |
|---|---|---|
| #494, point 2 | An undo overwrites another program's edit, at any moment of the run | Stays open. This change covers only the time before cg's first write. |
| #499 (closed) | Its lock keeps other cg commands out during a run | Nothing to do. What is left here is other programs, such as an editor. |
| #319 and #452, point 1 | After a failed update, a skill file can keep its new spelling | Stay open. Skill files are renamed in a later step, which this change doesn't touch. |
| #414 (closed) | Decided which names are one file, the same on every system | Its rule stays; this completes it. |

`internal/gitx` and `internal/namecheck` have comparisons of their own, for git refs and for project and area names. They
aren't about files an extension installs, and stay as they are.
