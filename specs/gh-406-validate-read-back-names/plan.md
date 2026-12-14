# Plan — #406

One PR, one milestone. Order chosen so each step builds and passes its tests.

1. **Checks in `internal/extension`.** `ValidName` (next to `nameRe`); `validWorkspacePath`; `(*Ledger).validate(name)`
   running L2–L5 (reusing `validLedgerSkills` and its fix wording); `LoadLedger` runs L1 before reading and
   `validate` after parsing. Guards in `CloneDir` callers: `SourceRoot` (E1), `BlobContent`. Unit tests for every
   rule and both sides of it (`ledger_test.go`, `paths_test.go`, `store_test.go`, `ownership_test.go`).
2. **Manifest identity and entry names in `cmd`.** `verifiedManifest` refuses a refused entry (E1) and a manifest of
   another name (M1). Entry handling at the use sites: `cg start` (E2), dispatch and install/update/init checks
   (E3), `cg extension list` (E4), `remove` (E5), `pending`/`resolve` (E6). Command-level tests in a temp
   workspace with `XDG_CONFIG_HOME` and `HOME` in temp dirs, as the existing extension tests do.
3. **Share rule** in `ShareConfig.Validate` (S1, S2), tests in `internal/workspace`.
4. **Option-like tests** for `cg extension resolve` (T1) and the land confirmation text (T2).
5. **Docs** that describe the ledger or remove, where they'd contradict the change.

Tests run with `make check` locally and in a Linux container, and on the pushed branch with
`gh workflow run ci.yml --ref fix-validate-read-back-names` (Windows: path rules with `\` and drive letters).
