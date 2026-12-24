# Plan: #440

Size **L**, four pull requests in three repositories, one after the other. Nothing starts before #414's last pull
request is merged. #367 is merged only after step 3.

| Step | Repository | Holds |
|---|---|---|
| 1 | consigliere | A, B, D2, D3, and their documentation |
| 2 | consigliere | C, D1, and their documentation |
| 3 | | A minor cg release with both, then a wait of 7 days (S1 in the spec) |
| 4 | cg-extensions | E1 to E4, after the trial below |
| 5 | cg-extensions-registry | E5, right after step 4 |

Step 5 closes #440; the others say "Part of #440". Both cg pull requests are complete on their own. If a release goes
out between them, nothing breaks, since no extension has a new name yet.

## The design: names are settled once

Today the three checked commands each compare names in their own way: update compares the manifest's name with the entry,
install doesn't compare the source, and `cg init` skips the name check for an entry without a commit. Every later step
then looks things up by the manifest's name.

One step replaces this. `settleNames` (new file `cmd/extension_names.go`) runs in all three commands as soon as the
manifests are loaded, before the first check. For each manifest it finds the entry it replaces, decides whether it is
new, the same or a rename, and refuses by A1, B1 and C5. The name check in `loadValidManifest` moves there.
What it returns is the list of entries as they will be, in which a renamed one has its new name and remembers the old
one (`Was`, a field of `workspace.ExtensionRef` that isn't written to `.cg.json`).

The settled list is separate from the loaded configuration. After each extension, only its own entry in the
configuration is replaced and saved, and then `Was` is cleared in the list. So a later failure never records a new name
for an extension that isn't renamed yet, and the checks for shared files read the new ledger from then on.

This is what #471 does for renamed files (`SettleRenames`): after that step, no later one sees a rename. The analysis put
the rule in `checkDestinations`; it moves here because the checks for commands and skills run before that one and look
extensions up by name.

- **One reader.** `extension.EntryLedger(root, entry)` loads an installed extension's ledger under `Was` and returns it
  with the new name; hook paths and index markers stay as they are on disk. `SourceRoot`, `verifiedManifest` and
  `previousSource` take the entry already and use `Was` for the name they expect. Every caller of `LoadLedger` for an
  installed extension moves to `EntryLedger`. For a new install, which has no entry, it reads by the
  manifest's name, as today. A test that reads the source, like `TestGitRunsOnlyThroughGitx`, fails when
  another file calls `LoadLedger`.
- **The rule** is in `internal/extension/names.go`: `Reserved(name)`, `CgSource(repo)` and `SameSource(a, b)`. An address
  is matched by one strict pattern for each form, not cleaned up first, so whatever the pattern doesn't know isn't cg's.
  The list of cg's addresses is there, with a comment that a new one has to be released before the repository moves
  (#295).
- **A5** extends the check in `checkSkills` for cg's own skill names.

## Applying a rename

- **Markers.** In `ApplyWith`, after its snapshot and beside `renameOnDisk`, the markers recorded in the old ledger are
  changed to the new name in place, on disk and in the old ledger in memory, also in a notes index that `.cg.json` no
  longer names. The normal update of the blocks then finds them, and the normal removal finds what was dropped. Markers
  that already have the new name are left, so a second run after a cut-off works.
- **Hooks.** The old ledger keeps the old hook paths, so the existing code for dropped files removes them and their
  registrations.
- **One undo (C6).** Today `ApplyWith` undoes only its own writes. Removing what the new version dropped, saving the
  ledger and saving `.cg.json` come after it, and a failure there leaves a half-done update. The snapshot stays open until
  `.cg.json` is saved, and also covers every file the old ledger records, both ledgers and `.cg.json`. This is one path
  for install, update and restore. It solves the part of #449 about updates. `reinstallMissingExtensions` gets the
  configuration and saves it after each extension; today `cg init` saves once at the end, and not after an error.
- **Order (C7).** The files, the new ledger, `.cg.json`, and last the old ledger is deleted. So the entry in `.cg.json`
  always has its own ledger. An unfinished rename needs no record of its own: every step gives the same result when it
  runs again. `settleNames` deletes a left-over old ledger, and `remove` calls the same function for it.
- **Git hooks.** `ensureGitHooks` also runs when a later extension of the run fails, once one was recorded. Otherwise the
  scripts of a finished rename wouldn't run until the next session starts.
- **`.cg.json`.** A new `ReplaceExtension` changes the entry in place; `UpsertExtension` would add it at the end.

## Tests

- Table tests for A2, A3 and B3 with accepted and refused spellings, the refused ones including addresses that two URL
  parsers read differently.
- Each scenario of A, B and C in the three commands, with extensions from a local folder. For cg's repository, the tests
  replace the list of addresses.
- C6: an error after each write of a rename and of a plain update, one test case for each write, comparing the whole
  workspace with its state before; the same for the second of two extensions in update and in `cg init`.
  C7: the same places, but stopping without the undo, then running again, and a new `x`
  from someone else installed while the old ledger is still there.
- C2 and C3 with CRLF files, with text before and after each block, with another extension's blocks between, and with a
  notes index that has moved.
- All of it runs on Linux, macOS and Windows. `make check`, and CI on the pushed branch before each pull request opens.
- In cg-extensions, the test suites run as they are, plus E2.

## The trial, before step 4 merges

In a copy of a real workspace, in a temporary folder, with its own home folder, `XDG_CONFIG_HOME` unset and a git name and
e-mail set there, so that cg's configuration and store are its own, using the released cg:

1. Before anything else, make the copy harmless: remove its git remotes, and unset `bundle-backup.dest` and every other
   git setting that points outside the copy. The backup hook would otherwise write into the real backup on the first
   commit. Then run `cg init --force`, because the new home has none of the extensions' sources, and commit.
2. Clone cg-extensions locally. For each installed extension:
   `cg extension install <clone> --path <folder> --ref main --switch-source`. This moves it to the local clone, still
   with its old name. Commit, and keep a second copy of this state.
3. Check out the branch of step 4 in the clone, and run `cg extension update`.
4. Check C2 to C4 and C8 in the git diff, that every command answers, that the hooks run in a new session, and that a
   second `cg extension update` changes nothing.
5. In the second copy, run `cg extension update` with a cg from before the release, and compare its message with the
   documentation.

The result goes on the pull request without any content of the workspace. The path was tried with today's cg up to the
rename: moving to the local clone works, and the update then stops with the error the analysis describes.

## Risks

- **Older cg.** After step 4, `cg extension update` stops for everyone whose cg is older than step 3, for all extensions,
  until cg is updated. That is why the wait is there. Until then, fixes in the 14 extensions reach only updated cgs.
- **Order of git hooks.** Scripts of one git hook run in the order of their file names, so cg's extensions can move
  before or after someone else's script. Among themselves their order stays.
- **Two branches.** When one branch has the rename and another changes the extensions under their old names, `.cg.json`
  conflicts. The documentation says to commit the rename by itself first.
- **An open session** looks for the old hook files until it is restarted (C8).

## Review

Each pull request gets the author's independent review with a security look: the rule decides whom cg trusts with a name,
and the rename writes files at paths taken from ledgers that a cloned workspace can plant.
