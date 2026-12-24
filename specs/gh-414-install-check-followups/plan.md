# Plan: #414

Three pull requests, one after the other, each complete on its own with its tests and documentation. All change
`internal/extension/`, so they don't run in parallel. The first has the only point that breaks an extension in normal
use (A3).

| PR | Holds | Closes |
|---|---|---|
| 1 | A1 to A8, and B5 for A1 and A2 | #321; comment on #319 |
| 2 | C1 to C4 | none (part of #414) |
| 3 | B1 to B4, and B5 for B1 and B2 | #414 |

## PR 1: one comparison

- Hook paths move to the two comparisons in `dest.go`: `mayHave` where cg refuses (`CheckHooks`, git-hook approval),
  `has` where it keeps or deletes (`KeepOthersFiles`, `OrphanLedger`). `sameInstallPath`, `containsInstallPath`,
  `hooksNameFile` and `winName` go away. The form an unreadable ledger is matched by (`hookInstallForm`,
  `gitHookInstallForm`) is compared by `destKey` there; loading a ledger still compares it exactly.
- `foldName` normalises to NFC before and after folding case (`golang.org/x/text`, already a dependency).
- A3 and A4 are one step, before anything is planned. It matches the new destinations with the old ledger by
  `destKey(CleanDest(…))`, an exact match first, leaves out the pairs A3 doesn't count as renames, and gives the old
  ledger the new names, in every list and in `Files` and the legacy bases. `applyOptionsFor` is the place, since both
  the check before the run and the run itself get the old ledger there. Planning, comparing with what was installed,
  and finding dropped files then see no rename. It notes the old hook names, so that their registrations are removed
  too.
- The renames on disk happen after the plan is accepted and before the first write. The snapshot records them, so a
  rollback undoes them. A directory entry is renamed only when none has the exact name, and it is the same file without
  following a link.
- Renames within skill files keep the code they have (`renameFrom`). The step covers a skill file only when it was, or
  becomes, a note or template.
- A1 goes in `destChecker.checkManifest`, and for skill files in `planSkills`, which knows them. Two files of one skill
  are compared by their path within it, so targets that link to each other don't count.
- Tests: each case with names that differ by case, run on all three systems, with the expected result chosen by whether
  the test folder's file system tells the names apart. End-to-end `cg extension update` tests for A3 and A4, with a
  note that is unchanged, changed, edited and deleted, and one with a step that fails after the rename.

## PR 2: readers

- `managedNotes` calls `extension.LoadLedger` for each entry in `.cg.json` with a valid name, and compares by
  `destKey(CleanDest(…))`. `internal/extension` doesn't import `internal/migrate`, so there is no cycle.
- `LegacyBases("")` returns nil, and the guard in `applyOptionsFor` goes away.
- `inSkillNamedDir` looks at every match.

## PR 3: names

- One function checks the names in a destination. `checkManifest` and `planSkills` call it for every kind, not
  `destChecker.check`, which `cg extension resolve` uses too (B5). It uses the device-name and control-character rules
  of `internal/session`, exported for it.
- B3 goes in `check` for skill files and in `checkSkillDelete`: where the skill file leads, compared with the
  `SKILL.local.md` entry itself, not followed.
- Tests: a hard link stands in for a short name on every system; a Windows test uses a real short name and is skipped
  with a reason where the volume makes none.

Each PR runs `make check`, and CI on the pushed branch before it is opened, since the behaviour differs by system.
