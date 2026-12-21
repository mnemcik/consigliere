# Spec — a hook install path belongs to one extension (#415)

Implements the recommendation of [analysis.md](analysis.md). Each scenario is one behaviour and maps to at least one
test. Written against `main` at `3f4815a`. Plan: none (size S).

## Terms

- **Hook path:** the workspace-relative install path of a hook wrapper (`.claude/hooks/<name>-<file>`) or of a git-hook
  script (`.cg/git-hooks/<hook>.d/<name>-<file>`).
- **Installed extension:** one with an entry in the workspace's `.cg.json`.
- **Records:** an installed extension records the hook paths in its ledger. One whose ledger exists but can't be read
  counts as recording every hook path that has the form an install writes for its name (`hookInstallForm`,
  `gitHookInstallForm`). One with no ledger records none.
- **Same path:** as `sameInstallPath` compares them. The check (C) and the keeping (K) use this one comparison. Names
  that differ only by case are #321's, which can then change it in one place.

## The check (C)

- **C1** `cg extension install`, `cg extension update` and `cg init` (when it restores extensions) refuse, before
  anything in the workspace changes, when a hook path of an extension being applied is also a hook path of another
  extension in the resulting set. The resulting set is the new manifest of every extension being applied and, for every
  other installed extension, the hook paths it records.
- **C2** The error lists every conflict once, naming the path and both extensions, in a stable order:

  ```text
  extension hooks conflict, so no extension was applied:
    .claude/hooks/a-b-x.sh is installed by both "a" and "a-b"; remove one of them, or have its author rename the file
  ```

  When the other extension isn't being applied, an update adds: `; if a newer version of "a" drops the file, update it
  first`. When the other extension's ledger can't be read, the line says so and names the ledger file, in place of the
  advice.
- **C3** `--force` doesn't skip the check. Identical file content doesn't either: the path would still have two owners.
- **C4** Not refused: a reinstall or update of an extension over its own paths; extensions whose names prefix each other
  but share no hook path; a conflict between two extensions neither of which is being applied.
- **C5** A file name that moves between two extensions updated in one run (`a` drops `b-x.sh`, `a-b` adds `x.sh`) is
  accepted, and whichever is applied first, the file and registration afterwards are the gaining extension's.

## Keeping another's path (K)

- **K1** When cg reverses an extension's hooks (`cg extension remove`, and the files a new version drops), a hook path
  another installed extension records keeps its file and its registration in `settings.json`. Every other hook path is
  deleted and unregistered as today.
- **K2** For each path kept, cg prints the path and the other extension, and says to run `cg extension update <other>`,
  since the file may hold the removed extension's content. When the other's ledger can't be read, it says to restore
  that ledger first. It prints nothing when the same run also applies the other extension (C5).
- **K3** In a workspace where two extensions already share a path, `cg extension remove` of one followed by
  `cg extension update` of the other leaves the other's file content, registration and git-hook approval as a fresh
  install of it would.

## Git-hook approval (T)

- **T1** `TrustedGitHookScripts` maps every extension's current install paths first. A legacy path (#406 A5) is added
  only when it is no extension's current path, whether or not that script's blob id is known, and only when no earlier
  entry's legacy path took it. The result for one extension is as today.
- **T2** Two extensions that both have the path as a current one (possible only in a workspace that already collides):
  as today, the later entry in `.cg.json` counts.

## Documentation (D)

- **D1** `docs/extensions.md` says, for `hooks` and `git-hooks`, that install, update and `cg init` refuse a path
  another installed extension has, and, for remove, that such a path is kept. The code comments that say paths can't
  collide are corrected.

## Not changed

- Install paths, the ledger format and the manifest rules.
- File names that differ only by case (#321).
- Notes and templates two extensions copy to one destination: they have their own ownership rules.
