# Spec — an older cg doesn't rewrite a newer workspace

See [analysis.md](analysis.md). One pull request, no plan.

## Terms

- **Plain version:** `X.Y.Z`, with or without a leading `v`, and nothing after it.
- **The workspace's version:** `frameworkVersion` in `.cg/manifest.json`. Without a manifest, or when it is empty there, `version`
  in `.cg.json`.

## Rules

- **R1** cg is **older** when its version and the workspace's version are both plain and cg's is lower. It is also older when
  `version` in `.cg.json` is plain and higher than cg's plain version, whatever the manifest says.
- **R2** Otherwise the order is **unknown** when cg's version or the workspace's version isn't plain: `dev`, a pre-release, a build
  from source, an empty or an unreadable one. An odd `version` in `.cg.json` beside a plain one in the manifest doesn't count.
- **R3** One function decides this and answers older, same, newer or unknown. It reads and writes nothing.

### `cg sync --apply`

- **R4** Older: it refuses and changes no file of the workspace: no content, manifest, `.cg.json`, `settings.json`, git hooks,
  `.gitignore`, `.gitattributes` or line endings. The error names both versions and says how to update cg. The exit code is the one
  for a usage error. No flag gets around it.
- **R5** Unknown: it refuses in the same way, but names the flag `--unreleased`. With the flag it applies as today. The message
  says why cg asks, so that nobody takes it for a fault: which side has no release version (this cg, or the cg that last wrote
  the workspace), that cg therefore can't tell which of the two is newer, and that nothing was changed. When it is the workspace's
  side and cg's own version is plain, it adds that this is asked once: after this sync the workspace has a release version again.
- **R6** The check comes after cg has its lock and has read the files again, so a sync that ran meanwhile counts.
- **R7** `version` in `.cg.json` is written only when cg's version is plain, and never lowered.
- **R8** `--unreleased` without `--apply` is a usage error.

### `cg sync` (report)

- **R9** Older: it prints both versions, says that this cg is older than the workspace and that nothing can be synced until it is
  updated, and how to do that. It lists no items and names no `--apply`. The exit code stays 0.
- **R10** Unknown: the report is as today, and gives the same reason as R5 and says that `--apply` needs `--unreleased`. Its last
  line names the command with the flag.

### `cg init --force`

- **R11** Older: it refuses like R4, before it writes or fetches anything, and before the wizard asks its questions. It looks again
  once it has its lock.
- **R12** Unknown: it goes on as today. `--force` is already the explicit flag, and a manifest that can't be read is something it
  repairs.

### `/cg-sync`

- **R13** The command tells Claude to stop when the report says that cg is older, and to tell the user to update it. It never adds
  `--unreleased` on its own: it says why cg asks, and the user decides.

Versions from the workspace's files are neutralised before they are printed.

## Docs

- `docs/workspace-sync.md`: a section on this rule, the flag, and `cg init --force`.
- The help text of `cg sync` and `cg init`.

## Known limits

- A cg from before this change has no guard, so it still rewrites a newer workspace.
- A build from source needs the flag on every `--apply`, and so does the first released cg after it, once. The
  message says so (R5).
- With `--unreleased`, or with `cg init --force` from a build that isn't plain, older content can still be written. cg can't tell.
- After `--unreleased` with a build from source, the manifest records that build, while `.cg.json` keeps the last plain version.

## Acceptance criteria

- **A1** An older cg's `sync --apply` fails and leaves every file of a newer workspace byte-identical, with and without
  `--unreleased`. The error has both versions and the way to update. (R1, R4)
- **A2** The same and a newer version apply as today and record cg's version in both files. (R1, R7)
- **A3** `dev`, a pre-release, a build from source and an unparseable or empty version, on either side: `--apply` changes nothing
  and names the flag; with the flag it applies. The message names the right side, and says "once" only when that is true: the next
  `--apply` of a plain version then needs no flag. (R2, R5)
- **A4** A newer plain `version` in `.cg.json` beside an older manifest: refused. An odd one there beside a plain manifest: applied.
  (R1, R2)
- **A5** With the flag, a build from source leaves `version` in `.cg.json` as it was. (R7)
- **A6** A workspace that becomes newer while `sync --apply` or `init --force` waits for the lock is refused. (R6, R11)
- **A7** The report of an older cg has the notice and no items, and exits with 0. With an unknown order it has the items and the
  flag. (R9, R10)
- **A8** An older cg's `init --force` changes no file and fetches nothing. With an unknown order it re-initialises. A manifest that
  can't be read doesn't stop it. (R11, R12)
- **A9** `--unreleased` without `--apply` fails as a usage error. (R8)
- **A10** Control characters in a recorded version aren't printed. The tests pass on Linux, macOS and Windows.
