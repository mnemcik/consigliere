# Analysis: two leftovers when extensions are updated (#472)

Size **S**. Written against `main` at `7a50b05`. Both problems are valid and were reproduced there with tests.

## Problem 1: a linked skill file stays without a notice

An update drops a skill file. In the workspace that file is a hard link or a symbolic link to a file the extension still
has. cg leaves it on disk, removes it from its record, and says nothing.

**Cause.** `planSkills` in `internal/extension/skills.go` skips a dropped file that leads to a note or template of the new
version (`at.has(copies, dest)`), or to one of its skill files (`sameFileAs`). The skip exists for one case: both paths
are the same entry in the same folder, for example when `.claude/skills` is a link to `.agents/skills`. Then there is
nothing to delete and nothing to report. A link with an entry of its own takes the same path, although a file is left.

The issue names notes and templates. The test shows the same for a hard link to another file of a skill, so the fix
covers both.

## Problem 2: the second of two updates is refused

Two extensions both record `notes/X.md`, which only an older cg allowed, and the user deleted it. Both new versions
rename it to `notes/x.md`. The first update works. The second stops:

```text
notes/x.md, which "b" ships, holds a file of "a"; remove one of them, or have its author use another path
```

The order doesn't matter, and it fails on macOS too, where both names are one file. Updating both in one run works.

**Cause.** `CheckFiles` in `internal/extension/dest.go` allows the rename only while the other extension still records the
old name. After the first update it records the new one.

## Recommendation

1. **Say that the file stays.** Keep it as today, and print one notice that names it and the file it was linked to. Tell
   the two cases apart with `hasEntry`, which already answers "is this the same entry in the same folder".
2. **Allow the rename also when the other extension already records the new name,** but only while no file has that name.

A local trial of both passes the new tests and the related existing ones on macOS. It changes about 25 lines of code.

## Alternatives

- **Problem 1: delete the link.** Only the extra entry would go, and the note would stay. Not recommended: when the note
  is itself a symbolic link to the skill file, deleting the skill file loses the note's content, so cg would have to tell
  the directions apart. For a symbolic link, cg refuses today to delete it as a managed file.
- **Problem 1: keep recording the file.** The new version doesn't ship it, so the record would be wrong, and every later
  update would meet the same question.
- **Problem 2: record in the first extension that the note was renamed.** That changes the format of the record for a
  case only an older cg can produce.
- **Problem 2: leave it.** Updating both in one run avoids it, but the message tells the user to remove an extension.

## Risk of the second change

The record can't show whether the other extension renamed the note or always had it as `notes/x.md`. In the second case,
which on Linux needs two extensions installed by an older cg and both notes deleted, the update is now accepted and both
record one name. Nothing is written, because a note the user deleted stays deleted, so nothing can be lost. When a file
with the new name exists, the check refuses as before. An existing test
(`TestCheckFilesOwnRenameOfADeletedNote`) expects the refusal for the case without a file; its expectation changes.

## Related issues

Searched: the titles of all open issues, and of those closed since 25 September 2026, in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace; the text of all issues and pull requests in consigliere, cg-extensions
and claude-marketplace for hard links, linked skills, deleted notes and `CheckFiles`; the links on #472; and the open
pull requests in consigliere.

| Issue | In common | What happens to it |
|---|---|---|
| #414 (closed) | Its agreed rules decide which names are one file, and #471 built the code changed here. | Its rules stay as they are. |
| #476 (open) | Same package: how names are compared, and an undo that overwrites another program's edit. | Stays its own item. Neither fix here covers either point. |
| #494 (open) | Same package: what an undo restores. | Stays its own item. Nothing here changes the undo. |
| #452 (open) | Files two extensions share, and messages about kept files. | Stays its own item. Its points have other causes. |
| #319 (open) | Skill files renamed only by letter case. | Stays its own item. |
| #488 (open) | A dropped skill file that cg refuses to delete. | Stays its own item. |

No open pull request changes the files this one would change.
