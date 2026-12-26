# Analysis: leftovers with links when extensions are updated (#504)

Size **M**, not S as triaged. Written against `main` at `6b1c4f5`. All three problems are valid and were reproduced
there. Two of them are wider than reported.

## The problems

**1. A dropped file stays without a notice.** `OrphanLedger` in `internal/extension/apply.go` takes a dropped note or
template for still shipped when it leads to a file of the new version. That is right when both paths are the same entry in
the same folder. It is wrong for a link, which has an entry of its own that stays. Hook wrappers and git-hook scripts go
the same way. A rename by letter case between two linked names is lost earlier, in `SettleRenames`: the record moves to the
new name, so nothing knows the old one.

**2. An extension is named that never had the file.** `othersWith` in `internal/extension/hookpaths.go` also asks only
where a path leads. An extension that has just the file at the other end of the link counts as having the dropped one. This
happens:

- to notes and templates too, not only to skill files;
- on `cg extension remove` as well;
- also when no third extension records the file. The message then tells the user to update an extension that has nothing
  to do with it.

**3. A rename by letter case with new content is refused.** With a skill installed for two targets, and one target's
folder a link to the other's, each file has two paths. `planSkills` in `internal/extension/skills.go` plans it as two files,
and only one of them gets the old name's record.

The same cause has a worse effect that the issue doesn't mention, seen on macOS and Linux, without any rename: **when the user
edited such a skill file and committed the edit, every update stops** with "changed while cg was running; run the command
again", and running it again doesn't help. cg writes the file through the first path, and then takes its own write for
another program's. A deleted skill file does the same. And when the second target is added later, an update with new content is
refused as in the issue.

## The common cause

cg asks "do these two paths lead to one file?" where it needs to ask "are they the same directory entry?". #472 added that
question (`hasEntry`), but only for skill files that lead to a file of the same extension.

## Recommendation

One rule in one place, for every kind of file:

1. One function decides, for a file that an update or a remove no longer needs, whether it stays, whose it is, and what
   the user is told. It replaces four separate checks.
2. A skill file that has two paths through a linked target folder is planned and written once, and recorded under both.

A trial of this, not committed, passes the new tests, all tests of `internal/extension`, and the extension tests of `cmd`
on macOS and Linux, and compiles for Windows. In six files it adds about 140 lines of code and removes as many, and it adds
one file of about 120 lines. The tests are extra.

## Alternatives

- **Three small corrections**, as the triage assumed (size S): a notice in `OrphanLedger`, a filter in `othersWith`, and
  the missing record in `planSkills`. About 40 lines (an estimate; not tried). Not recommended: it adds a fifth place that
  answers the same question, and each review so far found the next place that answered it differently (#414, #472, this
  issue). It also leaves the stopped update after a committed edit.
- **Delete the link instead of keeping it.** Rejected in #472: when the other file is itself a link to the dropped one,
  deleting loses content.
- **Refuse two targets whose folders are linked.** The documentation allows a linked skills folder.

## Risks

- **One more file is deleted.** On Linux, a note is renamed by letter case and gets new content, and the user had
  made the new name a hard link to the old one. Writing the new version separates them. The old one is then an
  ordinary dropped note: deleted when it is as cg wrote it, kept and named when the user edited it. Today it stays without
  a word. The same already happens without the link.
- The change touches the code that decides what is deleted, so the existing tests for shared and linked files matter. All of
  them pass; the ones that call `KeepOthersFiles` only needed its new parameter.

## Related issues

Searched: the titles of all open issues, and of those closed since 26 September 2026, in consigliere, cg-extensions and
cg-extensions-registry; the text of all issues in consigliere, cg-extensions and claude-marketplace for hard links, linked
skills, skill targets, kept files and the "changed while cg was running" message; and the files of the open pull requests in
consigliere. Not searched: the titles in claude-marketplace, and the issue text in cg-extensions-registry.

| Issue | In common | What happens to it |
|---|---|---|
| #472 (closed) | Introduced the rule this change extends to every kind of file. | Its results stay. |
| #414 (closed) | Its rules decide which names are one file. | They stay as they are. |
| #452 (open) | Files that extensions share; its point 4 is a kept file listed twice when target folders are linked. | Point 4 is solved here. The other points stay there. |
| #319 (open) | Skill files renamed by letter case, and linked target folders. | Stays its own item: its points are the undo, the check for uncommitted edits, and refusals with a wrong reason. |
| #476, #494 (open) | The same "changed while cg was running" check, and the undo. | Stay their own items. The check itself doesn't change. |
| #488 (open) | A dropped skill file that cg refuses to delete. | Stays its own item. |
| #511 (open) | Hooks that are links. | Stays its own item: it is about the hooks in `.git/hooks`, not an extension's files. |

Of the open pull requests, only #525 shares a file, `docs/extensions.md`, in another section.
