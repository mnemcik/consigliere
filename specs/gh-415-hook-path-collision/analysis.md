# Analysis — two extensions can share a hook install path (#415)

Issue: https://github.com/mnemcik/consigliere/issues/415 (Bug, Medium, S; triage agreed in
https://github.com/mnemcik/consigliere/issues/415#issuecomment-7842800219). Split out of #413.

Written against `main` at `3f4815a` (v2.6.1). Code references are to that commit.

## Problem (validated)

A hook wrapper installs to `.claude/hooks/<name>-<file>` (`hookDestRel`, `internal/extension/apply.go`) and a git-hook
script to `.cg/git-hooks/<hook>.d/<name>-<file>` (`gitHookDestRel`). Extension names may contain `-`, and so may file
names, so the path doesn't say where the name ends: `.claude/hooks/a-b-x.sh` is extension `a`'s `b-x.sh` and extension
`a-b`'s `x.sh`. The comments on `hookDestRel` and `applyHooks` say such paths never collide; they can.

Reproduced with the built `cg` in a container, with `a` (wrapper and post-commit script `b-x.sh`, event `Stop`) and
`a-b` (wrapper and script `x.sh`, event `SessionStart`):

| Step | Result |
|---|---|
| `cg extension install` of `a`, then of `a-b` | both succeed, with no warning; both files now hold `a-b`'s content, and `a`'s `Stop` registration is gone from `settings.json` |
| `cg extension remove a` | deletes both files, though `a-b` is still installed and its ledger still records them; its hooks no longer run |

From the code, three places act on a path without asking whether another extension has it too:

1. **Install, update and `cg init`** (`ApplyWith`, `applyHooks`): write the file and replace every registration of its
   path. Commands and skills are already checked across extensions before anything is applied (`checkCommands`,
   `checkSkills`); hooks are not.
2. **Remove, and the clean-up of files a new version drops** (`Reverse`): delete and unregister every hook path the
   ledger lists.
3. **Git-hook approval** (`TrustedGitHookScripts`, `internal/extension/githooks.go`): merges each extension's paths into
   one map, later entries over earlier ones. So one extension's *legacy* path (the raw file name an older cg used,
   #406 A5) can replace another's *current* one, whose script then goes unapproved
   (https://github.com/mnemcik/consigliere/issues/415#issuecomment-7694307222).

No two extensions in the public registry have names that prefix each other today, so this needs a direct install or a
future registry entry.

## Recommendation

One rule, applied in all three places: **a hook install path belongs to one installed extension.**

- **Refuse a second owner.** Install, update and `cg init` check the hook paths of the whole resulting set before
  applying anything, as they do for commands and skills, and refuse with both extensions named.
- **Never delete another's path.** `Reverse` keeps a path another installed extension's ledger records.
- **Approve current paths first.** Git-hook approval sets every extension's current paths, then adds legacy paths only
  where no extension has a current one.

The first makes the state impossible to reach. The other two are needed for workspaces already in it, for a file name
that moves between two extensions in one update, and for legacy paths.

### Alternatives considered

- **A separator that can't be in a name** (`a-b.x.sh`; names are `[a-z0-9-]+`). It removes the ambiguity at its root and
  lets both extensions be installed. Not recommended, because of what it costs every workspace for a rare case:
  - every installed hook file is renamed on the next update, in the workspace's git history and in `settings.json`;
  - cg since 2.5.13 refuses a ledger whose hook paths aren't in today's form (#406 L4), so a workspace updated on one
    machine would have its ledgers refused by an older cg on another;
  - paths in the old form stay valid until each extension is updated, so the ownership rule is needed anyway.
- **Refuse extension names that prefix each other.** Simple, but it refuses pairs that never collide (`tmux` and
  `tmux-status` with ordinary file names).
- **Check in `Reverse` only.** The second install would still overwrite the first one's file.

## Impact on workspaces

None for a workspace without a shared path: no file, path, ledger or template changes. Two extensions that collide can
no longer be installed together; the author of one has to rename a file. In a workspace where two already collide,
`update` of either, `update` of all, and a `cg init` that restores either are refused until one of them is removed. That
is how conflicting commands and skills behave today. The check never blocks `remove`.

## Acceptance criteria

See [spec.md](spec.md): C1–C5 (the check), K1–K3 (keeping another's path), T1–T2 (approval), D1 (docs).

## Size

S, as triaged. No plan needed.

## Open decisions for the owner

1. Agree refusing the second extension (recommended) rather than changing the separator in every install path.
