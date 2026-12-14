# Spec — validate extension entries, ledgers and share repo URLs when cg loads them (#406)

Implements the recommendation of [analysis.md](analysis.md) (items 1–5). Each scenario is one behaviour and maps to
at least one test. Written against `main` at `fea81a1`.

Amended by the owner's answers A1–A4
(https://github.com/mnemcik/consigliere/issues/406#issuecomment-7691779399), found by the author's own review: S1
(A1), L4 (A2), L5 (A3) and the workspace path term (A4, with the condition that the check runs on the exact value cg
removes).

Amended by the owner's answer A5
(https://github.com/mnemcik/consigliere/issues/406#issuecomment-7692219061): the install form's file name has one
source (the install file name term, H1, H2).

## Terms

- **Valid name:** a string that matches the extension name pattern `^[a-z0-9-]+$` (`nameRe`), the rule a manifest's
  name, section ids, gitignore ids and binaries already meet when written. One exported function,
  `extension.ValidName`, tests it.
- **Workspace path:** a recorded path that is inside the workspace both as `CleanSubdir` reads it (trimmed) and
  as it is recorded, which is the value cg joins to the workspace root and removes (A4): non-empty; `CleanSubdir`
  gives a non-empty result; the recorded value itself, with either separator and cleaned but not trimmed, is
  relative (no root, no drive or UNC prefix) and has no `..` leaving the workspace; and no segment of it, with
  trailing spaces and dots removed (as Windows resolves a path), is empty, `.` or `..`. `./x`, `a/./b` and
  `" notes/x.md"` are workspace paths; `/x`, `C:\x`, `..`, `../x`, `a/../../x`, `""`, `x/.. `, `...` are not.
- **Install form** (A2): the form an install writes for a hook wrapper, `.claude/hooks/<name>-<file>`, and for a
  git-hook script, `.cg/git-hooks/<hook>.d/<name>-<file>`, where `<name>` is the ledger's name, `<hook>` is a
  valid name and `<file>` is an install file name.
- **Install file name** (A5): a `<file>` that is one path component (no `/` or `\`), is not made only of dots and
  spaces, and makes `<name>-<file>` a workspace path. The load check (L4) and `Manifest.Validate` (H2) apply this
  one rule.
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
  the keys of `files`, `pending[].dest`, `indexRows[].file`; and a `hooks[].wrapper` or `gitHooks[]` entry that
  isn't in its install form (A2).
- **L5** on load, checks each skill entry's name and that each of its files is inside that skill's directory (as
  `validLedgerSkills` does); the refusal of a skill target this cg doesn't know stays in the skill operations
  (install, update, remove of skills, `cg init`'s skill checks), where it is today (A3).
- **L6** Each error names the ledger file relative to the workspace, the field and the value (neutralised), and ends
  with the fix `restore .cg/ext/<name>.json from git, or correct or delete that entry in it, then run the command
  again` (the wording `ledgerFix` uses for skills).
- **L7** Callers handle a refused ledger as they handle an unreadable one today; no caller acts on any part of it.
  `reverseIndexRows` keeps its own skip for a direct caller.
- **L8** A ledger cg wrote (every field from a validated manifest) loads unchanged; a missing ledger is still
  `(nil, nil)`.

## Hook destinations (H) (A5)

- **H1** one function builds the install file name of a hook wrapper or git-hook script: the base name of the
  path as `CleanSubdir` cleans it, in slash form (`hooks\a.sh` → `a.sh` on every OS; `a/b/..` → `a`). The
  manifest's duplicate-destination checks, install, update and the trusted git-hook scripts all build the
  destination with it.
- **H2** `Manifest.Validate` refuses a hook wrapper or git-hook script whose install file name isn't an install
  file name (for example one made only of dots and spaces, such as `...`).
- **H3** a ledger an older cg wrote with the raw base name (for example `.claude/hooks/<name>- a.sh`) still loads
  when that name is an install file name. A ledger with a backslash in a recorded hook file name stays refused by
  L4; none is known.

## Manifest identity (M)

- **M1** `verifiedManifest` returns an error `its manifest names extension %q, not %q` when the validated manifest's
  name differs from the entry's; the launcher and the extension's commands are then not verified, as for an
  unreadable manifest (`cg start` warns and skips; dispatch reports the command as unverified with the existing
  fix text).

## Share (S)

- **S1** `ShareConfig.Validate` refuses an audience whose `repo` contains a control character anywhere, or
  whitespace between a `scheme://` and the next `/` (where a URL's userinfo is): `share: audience %q: a repo URL
  cannot contain control characters, or whitespace before its path` (A1).
- **S2** Any other repo is accepted as today, including a local path or a `file://` URL with spaces
  (`/Users/me/My Drive/share.git`, `C:\Users\Jane Doe\share`, `file:///Volumes/My Drive/s.git`).

## Option-like values (T)

- **T1** `cg extension resolve --merge` with an unclean merge, for an extension named `-x` and for a pending
  destination starting with `-`, prints no command (the existing no-command text). A plain name and destination
  still get the `cg extension diff` command.
- **T2** The land confirmation text after an unverifiable push, for a landing branch starting with `-`, gives no
  command; a plain branch still gets the `git fetch … && git merge-base …` command.

## Not changed

- What cg writes: install, update and remove write the same `.cg.json` entries and ledgers, except a hook
  wrapper or git-hook script whose raw base name differs from its install file name (H1): an install or update
  now writes it at the install file name.
- Output neutralisation (#405) stays; this adds no output filter.
- Links at recorded paths: whether a workspace path resolves through a symlink is the writers' concern
  (`nofollow`), not this item's.

## Documentation

`docs/` text that describes the ledger or `cg extension remove` is updated where it would contradict E5 or L1–L7
(listed in the PR description); no template or note changes.
