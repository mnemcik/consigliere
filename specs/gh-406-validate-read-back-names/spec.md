# Spec — validate extension entries, ledgers and share repo URLs when cg loads them (#406)

Implements the recommendation of [analysis.md](analysis.md) (items 1–5). Each scenario is one behaviour and maps to
at least one test. Written against `main` at `fea81a1`.

## Terms

- **Valid name:** a string that matches the extension name pattern `^[a-z0-9-]+$` (`nameRe`), the rule a manifest's
  name, section ids, gitignore ids and binaries already meet when written. One exported function,
  `extension.ValidName`, tests it.
- **Workspace path:** a recorded path that is non-empty, has no leading or trailing whitespace, and passes
  `CleanSubdir` to a non-empty result: relative, either separator, no `..` leaving the workspace. `./x` and `a/./b`
  are workspace paths; `/x`, `C:\x`, `..`, `../x`, `a/../../x`, `""`, `" x"` are not.
- **Refused entry:** an extension entry in `.cg.json` whose name isn't a valid name.
- **Refused ledger:** a ledger `LoadLedger` returns an error for under L1–L4.

## Entry names (E)

- **E1** `LedgerPath`, `CloneDir`, `SourceRoot`, `BlobContent` and `--purge` never build a path from an invalid name.
  `SourceRoot` returns `""` for a refused entry without a valid commit; every caller treats `""` as "no source".
  `verifiedManifest` refuses a refused entry before it builds any path, with the error of E2.
- **E2** `cg start`: a refused entry is skipped with the warning `cg start: extension <name>: its name in .cg.json
  isn't a valid extension name ([a-z0-9-]); correct the entry or remove it with cg extension remove; starting the
  agent without it` (name neutralised), as other broken launchers are skipped today.
- **E3** Extension command dispatch, and the command and skill checks of install, update and `cg init`'s restore:
  a refused entry stops the command with an error naming the entry and the same fix, as an unreadable ledger does
  today.
- **E4** `cg extension list` shows a refused entry with the error in place of its ledger details (as a ledger error
  is shown today), text and `--json`.
- **E5** `cg extension remove <name>` of a refused entry removes the entry from `.cg.json`, reads no ledger and
  deletes no file or directory, and prints `Removed <name> from .cg.json; its name isn't a valid extension name, so
  cg read and deleted nothing else`. `--purge` adds nothing for it.
- **E6** `cg extension pending` and `resolve` skip a refused entry (pending) or refuse it (resolve, with the fix).
- **E7** A valid name behaves exactly as today in every command above.

## Ledgers (L)

`LoadLedger(root, name)`:

- **L1** refuses an invalid `name` before reading anything: error `extension name %q isn't a valid extension name`.
- **L2** after parsing, refuses a ledger whose `name` differs from `name`: error naming `.cg/ext/<name>.json`, the
  name inside, and the fix.
- **L3** refuses a ledger with a section id (`claudeMdSections`), gitignore id (`gitignore`), command binary
  (`commands[].binary`) or launcher binary (`launcher[].binary`) that isn't a valid name.
- **L4** refuses a ledger with a recorded path that isn't a workspace path: each of `notes[]`, `templates[]`,
  `hooks[].wrapper`, `gitHooks[]`, the keys of `files`, `pending[].dest`, `indexRows[].file`.
- **L5** keeps the skill check (`validLedgerSkills`) as it is, now also run on load.
- **L6** Each error names the ledger file relative to the workspace, the field and the value (neutralised), and ends
  with the fix `restore .cg/ext/<name>.json from git, or correct or delete that entry in it, then run the command
  again` (the wording `ledgerFix` uses for skills).
- **L7** Callers handle a refused ledger as they handle an unreadable one today; no caller acts on any part of it.
  `reverseIndexRows` keeps its own skip for a direct caller.
- **L8** A ledger cg wrote (every field from a validated manifest) loads unchanged; a missing ledger is still
  `(nil, nil)`.

## Manifest identity (M)

- **M1** `verifiedManifest` returns an error `its manifest names extension %q, not %q` when the validated manifest's
  name differs from the entry's; the launcher and the extension's commands are then not verified, as for an
  unreadable manifest (`cg start` warns and skips; dispatch reports the command as unverified with the existing
  fix text).

## Share (S)

- **S1** `ShareConfig.Validate` refuses an audience whose `repo` contains whitespace (space, tab, line break) or a
  control character: `share: audience %q: a repo URL cannot contain whitespace or control characters`.
- **S2** A repo URL without them is accepted as today.

## Option-like values (T)

- **T1** `cg extension resolve --merge` with an unclean merge, for an extension named `-x` and for a pending
  destination starting with `-`, prints no command (the existing no-command text). A plain name and destination
  still get the `cg extension diff` command.
- **T2** The land confirmation text after an unverifiable push, for a landing branch starting with `-`, gives no
  command; a plain branch still gets the `git fetch … && git merge-base …` command.

## Not changed

- What cg writes: install, update and remove write the same `.cg.json` entries and ledgers.
- Output neutralisation (#405) stays; this adds no output filter.
- Links at recorded paths: whether a workspace path resolves through a symlink is the writers' concern
  (`nofollow`), not this item's.

## Documentation

`docs/` text that describes the ledger or `cg extension remove` is updated where it would contradict E5 or L1–L7
(listed in the PR description); no template or note changes.
