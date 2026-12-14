# Analysis — validate what cg reads back from `.cg.json` and the extension ledgers (#406)

Issue: https://github.com/mnemcik/consigliere/issues/406 (Bug, Medium, M; triage agreed in
https://github.com/mnemcik/consigliere/issues/406#issuecomment-7681551415). Follow-up from #405.

Written against `main` at `fea81a1` (v2.5.11). Code references are to that commit.

## Problem (validated)

cg checks an extension's name, and everything an install records, when it writes them: the manifest is validated
(`Manifest.Validate`, `internal/extension/manifest.go:203`), its name must match `nameRe` (`^[a-z0-9-]+$`,
`manifest.go:45`), and the ledger is written from that validated manifest. That rule has applied since the first
install command (#49), so every entry and ledger cg itself wrote meets it.

When cg reads these values back, most are used without that check:

- **Extension names in `.cg.json`** (`Config.Extensions[].Name`, `internal/workspace/workspace.go:98`). They reach
  file paths: the ledger path (`LedgerPath`, `internal/extension/ledger.go:89`, whose comment says the name "must be
  a validated extension name"), the legacy clone directory (`CloneDir`, `internal/extension/paths.go:86`, same
  comment) and through it `SourceRoot` (`store.go:75`) for an entry without a recorded commit, `BlobContent`
  (`ownership.go:163`) and `cg extension remove --purge` (`cmd/extension.go:960`). Fourteen call sites take a name or
  an entry into these paths; none checks the name first.
- **The ledger's own name** (`Ledger.Name`). `LoadLedger` reads `.cg/ext/<name>.json` and never compares the name
  inside with the file's; `Save` writes to the path built from the name inside.
- **Paths a ledger records** for the files an install wrote: `notes`, `templates`, `hooks[].wrapper`, `gitHooks`,
  the keys of `files`, `pending[].dest`. `Reverse` (`internal/extension/apply.go:303`), which `cg extension remove`
  and update run, joins them to the workspace root and acts on them as they are.
- **The manifest read for an entry.** `verifiedManifest` (`cmd/extension_commands.go:28`), which decides whether a
  launcher (`cmd/start.go:263`) or an extension command (`cmd/external.go:805`) runs, validates the manifest it
  finds but doesn't check that it is the manifest of the entry it was read for (its name equals the entry's name).

Already checked when read back, and so not part of the gap: a ledger's skill entries (`validLedgerSkills`,
`internal/extension/skills.go:906`: skill names, targets, and that each file is inside its skill's directory),
`indexRows[].file` (`CleanSubdir` in `reverseIndexRows`, `indexrows.go:125`), an entry's `path` (`CleanSubdir` in
`verifiedManifest`) and `commit` (`ValidCommit`), and `cg extension resolve`'s destination (taken from the typed
path through `workspaceRel` and only matched against the ledger). The commands and launcher a ledger records run
only when the verified manifest declares the same entry.

So a name or a path edited by hand, written by another tool, or arriving in the workspace's files, goes into cg's
paths and file operations as it is. #405 made cg neutralise such values where it prints them; it didn't change where
they are used.

### The two smaller points from the issue's comments

- **Tests for option-like values** (comment 1). `nameRe` allows a leading `-`, so an extension name like `-x` is
  valid, and a pending destination or a landing branch (`.cg.json` `worktree.landingBranch`) can start with `-`
  too. The `session.CommandArg` checks that keep such values out of a suggested command, in `cg extension resolve`'s
  overlap error (`cmd/extension_resolve.go:315`) and in the land confirmation text (`internal/worktree/land.go:356`),
  have no test with an option-like value.
- **Share URL redaction** (comment 2). `RedactURL` hides a repo URL's userinfo with `userinfoRe`
  (`internal/share/manifest.go:88`), which stops at whitespace. A share audience's `repo` whose userinfo holds a
  space, tab or line break isn't redacted in cg's errors, and nothing refuses such a URL when the share block is
  read (`ShareConfig.Validate`, `internal/workspace/share.go:114`, run by `cmd/share.go:147`).

## Recommendation

Apply the write-time rules when the values are loaded, refuse what fails them with a message naming the value and
the fix, and use nothing that failed:

1. **Entry names.** An extension entry in `.cg.json` whose name doesn't match the extension name pattern is
   refused wherever cg would use it in a path: cg reads no ledger, clone or tree for it. Commands that go over all
   entries report it (a warning where they skip broken extensions today, an error where they stop on them today), so
   the rest of the workspace keeps working where it does today. `cg extension remove <name>` stays the way out: for
   such an entry it removes only the `.cg.json` entry and says that it touched nothing else.
2. **Ledgers.** `LoadLedger` refuses an invalid name before reading, and after reading refuses a ledger that fails
   the rules a write meets: its `name` equals the name it was loaded for; section and gitignore ids, and command and
   launcher binaries, match the pattern; every recorded path (`notes`, `templates`, `hooks[].wrapper`, `gitHooks`,
   `files` keys, `pending[].dest`, `indexRows[].file`) is a relative path inside the workspace; skill entries keep
   their current check. A refused ledger takes the path an unreadable ledger takes today: the same callers, the same
   kind of message, with the value and the fix (restore it from git, or correct or delete the entry).
3. **Manifest identity.** `verifiedManifest` also requires the manifest's name to equal the entry's name; otherwise
   the entry is reported as not verified, like a manifest that can't be read.
4. **Share repo URLs.** `ShareConfig.Validate` refuses an audience `repo` that holds whitespace or a control
   character, so such a URL never reaches git or an error message.
5. **Tests** for the two `CommandArg` sites with option-like values.

Calls within this: one exported name check (`extension.ValidName`) next to `nameRe`, and one ledger check
(`Ledger.validate`) next to `validLedgerSkills`, so each rule has one place. Path containment uses `CleanSubdir`,
the rule `.cg.json` `path` and index rows already use; a recorded spelling like `./notes/x.md` stays valid (the
ledger keeps a manifest's spelling, `OrphanLedger`'s comment), while an absolute path, a `..` that leaves the
workspace, an empty path or one with leading or trailing whitespace is refused.

### Alternatives considered

- **Refuse the whole `.cg.json` at `workspace.Detect`** when any entry is invalid. One place, but every cg command
  in the workspace would stop, including `cg extension remove`, the fix itself; the owner would have to hand-edit
  the file. Rejected.
- **Skip invalid entries silently.** Keeps everything running, but a broken entry would look installed in some
  commands and absent in others, with no message. Rejected.
- **Keep checking at each use site** (as #405 did for output). The gap exists because each new use site has to
  remember the check; load-time validation closes it for future callers too. Rejected.
- **Split the share-URL refusal into its own item** (the triage left this open). It is a two-line rule plus a test,
  of the same kind (validate a value when the configuration is read), so it fits here; if the owner prefers, it
  moves to its own issue without changing the rest.

## Impact on workspaces

- A workspace whose `.cg.json` and ledgers cg wrote is unaffected: they already meet every rule.
- A workspace with a hand-edited entry or ledger that breaks a rule now gets a message naming the value and the fix
  where cg used the value before. The commands keep working for the other extensions where they already skip broken
  ones (`cg start`, `cg extension list`); the ones that stop on an unreadable ledger today (extension command
  dispatch, install and update's command checks, `cg init`'s restore) stop on a refused one too.
- A share audience whose `repo` holds whitespace is refused by the share commands.
- No template, note or `CLAUDE.md` change; nothing shows as drifted on `cg sync`.

## Acceptance criteria

1. No path cg builds from an extension name (ledger, legacy clone, tree selection, purge) is built from a name that
   fails the extension name pattern; each such entry is reported with the fix.
2. `cg extension remove <name>` of an entry with an invalid name removes the entry from `.cg.json`, reads and deletes
   nothing else, and says so.
3. `LoadLedger` refuses an invalid name, a ledger whose name differs from its file's, an id or binary that fails the
   pattern, and any recorded path that isn't a relative path inside the workspace; every caller handles the refusal
   as it handles an unreadable ledger.
4. A launcher or extension command runs only when the manifest read for its entry carries the entry's name.
5. `ShareConfig.Validate` refuses an audience `repo` with whitespace or a control character.
6. Tests cover each rule, including a ledger name that differs from its file, each recorded path kind, and the two
   `CommandArg` sites with option-like values; `make check` passes on Linux, macOS and Windows.

## Size

**M** (one milestone): one name check, one ledger check, the entry-name handling at the use sites, the manifest
identity check, one share rule, tests. Confirms the triage estimate.

## Open decisions for the owner

1. **Approach:** load-time validation as recommended (items 1–5).
2. **Invalid entry handling:** refuse per entry where it would be used, with `cg extension remove` as the way out
   (recommended), rather than refusing the whole `.cg.json`.
3. **Share URL:** include the whitespace refusal here (recommended) or move it to its own issue.
