# Analysis: follow-ups from the install checks (#414)

Issue: https://github.com/mnemcik/consigliere/issues/414 (Bug, Medium, M). Follow-ups from the reviews of #413.

Written against `main` at `f1964c4` (after v2.7.0). Code references are to that commit. #444, #451 and #458 changed the
install checks after most of these points were filed, so each was checked again.

## Where each point stands today

"Run" means a test against that commit on macOS; "read" means from the code only.

| Point | Today | How checked |
|---|---|---|
| 1. A recorded path in `.git/` | Handled separately, not part of this spec. | |
| 2. A second ledger reader | Open. `managedNotes` (`internal/migrate/migrate.go`) accepts a ledger the loader refuses. It also misses a note recorded as `./notes/x.md`, so `cg migrate` would convert an extension's note. | run |
| 3. Empty previous source | Open in one place. Install and update guard against it; `cg extension remove` doesn't, and `LegacyBases("")` reads a manifest in the current folder. | run |
| 4. Windows aliases of `SKILL.local.md` | Open. Destinations are now resolved to their long names, but nothing compares them with `SKILL.local.md`. Device names are accepted. | names and a hard link: run; short names: read |
| 5. Hook destinations compared as exact strings | Open, and worse than filed (below). | run |
| 6. `inSkillNamedDir` splits at the first match | Open. | run |
| 7. Control characters in install names | Open, for hooks, git hooks, notes, templates and skill files. | run |

### What point 5 leads to

- One extension with `hooks/A.sh` and `other/a.sh`: on macOS there is one file afterwards, with the second script's
  content, and both hooks run it. No error.
- **An update that renames a hook only by letter case deletes it.** From `A.sh` to `a.sh` on macOS: cg writes the new
  file, then removes the old name as dropped, which is the same file. `settings.json` still registers the hook, but the
  file is gone. Git-hook scripts behave the same, and so does a note whose content didn't change.
- Two extensions whose hook files differ only by case aren't reported as a conflict.

The second and third weren't in the issue.

## Cause

cg asks two different questions about two paths, and they need different answers:

- **May these be one file somewhere?** Asked before refusing. It has to say yes for names that only some file systems
  treat as one, so that an extension is accepted or refused the same way on every system.
- **Are these one file here?** Asked before keeping or deleting. It has to look at the disk: on Linux `A.sh` and `a.sh`
  are two files, and the old one should go.

#451 gave notes, templates and skill files one function for each question (`mayHave` and `has` in
`internal/extension/dest.go`). Hook paths still use an older comparison for both (`sameInstallPath`), and so does the
step that decides what an update dropped, which compares text.

The other points have a similar shape: a rule exists, but one kind of file or one reader goes around it.

| Rule | Where it exists | What goes around it |
|---|---|---|
| A ledger is checked when it is loaded | `LoadLedger` | `managedNotes` |
| Which names a file may have | separate checks per kind | control characters, device names |

## Recommendation

Bring every kind of file under the rules that exist, instead of adding a check at each reported place:

1. **One comparison per question**, for every kind of file. `sameInstallPath` goes away. A rename that only changes
   letter case is settled once, before the update is planned, so that no later step has to know about it.
2. **One name rule**, in the check every destination already passes before anything is written.
3. **One ledger reader**, `LoadLedger`.

New refusals go in the destination check, not in `Manifest.Validate`. `Validate` also runs when cg starts an installed
extension's commands and approves its git hooks, so a stricter rule there would switch off an extension that works
today.

### Alternatives considered

- **Fix each reported line.** Smaller, but it leaves the third comparison in place. #415 and #451 each fixed one kind
  of file, which is how these gaps were left.
- **Refuse names that differ only by case on macOS and Windows only.** Then an extension that installs on its author's
  Linux machine breaks for others. cg already compares notes, templates and skill files without regard to case
  everywhere.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-24 in `consigliere`, `cg-extensions`,
`cg-extensions-registry` and the plugin marketplace; the text of all `consigliere` issues for the terms of this item;
and the issues linked from #413, #444, #451 and #458. The text of issues in the other repositories wasn't searched.

| Issue | In common | What happens to it |
|---|---|---|
| #321 (open) | Point 1 is point 5 here. Point 2, backslash paths, is done since #413: every destination is built by one function. | Solved here; closed by the pull request for part A. |
| #319 (open) | One of its points: a manifest can list one destination twice in different spellings. | That point is solved here (A1). The rest stays its own item. |
| #446 (open) | Same files. A missing test and a Windows case of an unreadable ledger. | Stays its own item. |
| #452 (open) | Its point 1: a failed update can leave a file under its new spelling. | Stays its own item. For skill files, this spec leaves it as it is; the renames it adds are undone on a failure (A4). |
| #449 (open) | A removal that fails partway leaves half of it done. | Stays its own item. The new checks here run before anything changes. |
| #364 (open) | The list of Windows device names. | Stays its own item. This uses that list, so a change to it applies here too. |
| #440 (open) | Clashes between extensions. | Stays its own item. |
| #406, #415 (closed) | The rules this builds on. | Their outcome stands. #415 left names that differ by case to #321. |

Open pull requests: none changes `internal/extension/`. #462 changes `cmd/migrate.go`, but not `internal/migrate/`.

## Size

**M**, as triaged: three pull requests, each small ([plan.md](plan.md)).
