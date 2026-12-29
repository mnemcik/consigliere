# `cg` extension system — manifest, registry, and `cg extension`

This document is the authoritative design for the Consigliere extension system:
the `cg-extension.json` manifest, the central registry, the `cg extension`
subcommand suite, the contribution points an extension can declare, and how
cg runs the commands extensions declare.

It is the framework-side counterpart to the author-facing
[`EXTENSIONS.md`](../EXTENSIONS.md) guide. When the two disagree, this file is
the spec and `EXTENSIONS.md` is the tutorial; fix the tutorial.

## Why extensions exist

Consigliere is **domain-agnostic** framework scope: generic conventions
(session-start gate, DRY, information propagation, worktree mechanics) ship in
the framework; workspace- or domain-specific behaviour does not. But users still
want to opt into domain rules — 1Password as the credential store, team backlog
standards, a Gmail-digest workflow, a voice/drafting persona — without forking
the framework or hand-editing their `CLAUDE.md` against the next `cg sync`.

Extensions are the pluggable layer for exactly that. Each extension is an
independent git repo declaring, via a manifest, a set of **contributions** it
applies to a workspace on install and reverses on removal. The framework never
inlines any of this; it ships the *mechanism*, not the content.

Decision lineage: `consigliere-gap-analysis` DEC-001 (framework vs. extension
boundary) and DEC-002 (separate repos + central registry + manifest
contributions); project decisions DEC-001 (manifest schema v1) and DEC-002
(install layout + per-workspace ledger).

## Model at a glance

```
  registry repo                  extension repo                 workspace
  (mnemcik/cg-                   (e.g. mnemcik/cg-              (the user's
   extensions-registry)           ext-1password)                knowledge base)
  ┌───────────────┐              ┌──────────────────┐          ┌──────────────────┐
  │ index.json     │  resolve    │ cg-extension.json │  apply   │ CLAUDE.md         │
  │  name → repo   │ ───────────▶│ contributes: {…}  │ ────────▶│  ext:<n>:section… │
  │  + manifestUrl │             │ fragments/        │          │ notes/…           │
  └───────────────┘              │ notes/ hooks/     │          │ .claude/hooks/…   │
                                 │ templates/ bin/   │          │ templates/…       │
                                 └──────────────────┘          │ .cg/ext/<n>.json  │ ◀ ledger
                                                                │ .cg.json          │ ◀ extensions[]
                                                                └──────────────────┘
```

- **Registry** (`mnemcik/cg-extensions-registry`): a JSON index mapping a short
  name to a repo URL + manifest URL. Decoupled from the `cg` release cadence so
  the catalogue can grow without a binary release. A workspace can name several
  registries (public + private) and installs are fully qualified —
  see [Multiple registries](#multiple-registries-fully-qualified-names).
- **Extension repo**: holds `cg-extension.json` plus the contribution payloads.
- **Store**: `cg extension install` fetches the repo into a machine-shared
  store, keyed by repo and commit, and records the installed commit in the
  workspace. See [Install layout](#install-layout-dec-002).
- **Workspace**: contributions are *applied* per-workspace and tracked in a
  per-workspace ledger (`.cg/ext/<name>.json`) + `.cg.json` `extensions[]`.

## Install layout (DEC-002)

The extension source is **per machine**, XDG-compliant, and keyed by **repo and
commit**, so no workspace's install or update can change what another workspace
reads:

```
~/.config/consigliere/extensions/
  mirrors/<key>.git                  # one bare mirror per repo URL: fetches, ref resolution
  trees/<key>@<commit>/              # one exported tree per commit, never modified after it is written
    <path>/                          # the extension's manifest dir (repo root when path is empty)
```

`<key>` is the repo URL's last path segment (at most 40 characters of it) plus 40
hex characters of the URL's SHA-256, which keeps it readable, free of path
traversal, and tied to that one URL. Up to 2.11.0 it had 12 hex characters. cg
still uses a mirror with such a name when the URL recorded in it is the requested
one, and a tree when that mirror also holds the tree's commit. It only reads an
old entry: whenever it has to fetch, it makes a new mirror beside the old one. That
downloads the repo once in full, the first time an install, an update or `cg init`
fetches it; if the download fails, the old entry stays in use as before. An
extension whose old tree can't be checked counts as missing: its commands and git
hooks don't run until `cg init --force` restores it or an update replaces it.
When upstream has dropped the commit and the mirror no longer holds it, run
`cg extension update` instead. A
local repo is recorded and keyed by its absolute, symlink-resolved path. The
mirror fetches only branches and tags, and follows the remote's default branch.
Only a commit that is on a branch or tag, as of the store's last fetch, is installed or restored.
A tree is checked out through a private index into a staging directory and
renamed into place, so a reader never sees a partial one. Each workspace records
the commit it installed in `.cg.json` (`extensions[].commit`): install, update,
`cg init`'s re-install, git-hook approval and command dispatch all
read the tree at that commit. Co-located extensions at one commit share a tree,
and same-named extensions from different repos never meet. Trees are kept when
an extension is removed, since other workspaces may use them; a prune step does
not exist yet.

An entry recorded before the store (no `commit`) reads the legacy name-keyed
clone at `~/.config/consigliere/extensions/<name>/` until its next install or
update records a commit.

A manifest dir looks like this:

```
<tree>/<path>/
  cg-extension.json
  fragments/<id>.md                  # CLAUDE.md section bodies
  notes/<file>.md                    # notes to copy into the workspace
  hooks/<file>.sh                    # hook wrappers (DEC-004 style: exec a binary …)
  templates/<path>                   # templates to copy into the workspace
  bin/<binary>                       # binaries serving the extension's commands
```

`$XDG_CONFIG_HOME` is honoured when set; otherwise `~/.config`. This is the
**same `~/.config/consigliere` root** that `cg`'s auto-update state already uses
(`internal/autoupdate.StateDir`) — extensions deliberately do not introduce a
second config tree (project DEC-002, 2026-06-14).

What was *applied to a given workspace* is recorded **in that workspace**, not in
the store, because one tree may back several workspaces:

```
<workspace>/.cg/ext/<name>.json      # install ledger: exactly what this workspace got
<workspace>/.cg.json                 # extensions[] entry (re-install on cg init)
```

This refines the project todo's original `~/.config/consigliere/extensions/<name>/.install-log.json`
placement: the ledger must be per-workspace so `cg extension remove` reverses the
right workspace, and so two workspaces sharing one tree don't fight over one
log. See DEC-002.

## Manifest schema v2 (`cg-extension.json`)

Lives at the root of every extension repo. The schema is intentionally minimal;
the `"manifest"` integer versions the schema itself for forward compatibility.
It forbids cross-extension dependencies (declare none).

Version 2 adds [`commands`](#extension-commands), [`skills`](#extension-skills)
and the `matcher` and `if` filters on [`hooks`](#contribution-points) entries. A
manifest that declares commands or skills, or sets a filter, must say
`"manifest": 2`; a version 1 manifest without them still installs, so an
extension that uses none of them needn't change. cg 1.x
refuses a version 2 manifest with "unsupported manifest schema version". From
cg 2.0, that refusal also says the manifest needs a newer cg and how to update
it.
Version 1's `subcommands` key is gone: cg ignores it like any unknown key, so
an extension that still uses it contributes no command until it moves to
`commands`.

```json
{
  "manifest": 2,
  "name": "1password",
  "version": "0.1.0",
  "description": "1Password as authoritative credential store",
  "contributes": {
    "claude-md-sections": [
      { "id": "credentials-1password", "path": "fragments/credentials.md" }
    ],
    "notes": [
      { "src": "notes/credentials-policy.md", "dest": "notes/credentials-policy.md",
        "index": "how to handle credentials through 1Password" }
    ],
    "hooks": [
      { "event": "SessionStart", "wrapper": "hooks/credentials-gate.sh", "command": "cg-1password gate" }
    ],
    "commands": [
      { "command": "secret get", "binary": "cg-1password" },
      { "command": "secret put", "binary": "cg-1password" }
    ],
    "templates": [
      { "src": "templates/credential-request.md", "dest": "templates/credential-request.md" }
    ],
    "git-hooks": [
      { "hook": "post-commit", "script": "git-hooks/check.sh" }
    ],
    "gitignore": [
      { "id": "1password-cache", "path": "fragments/gitignore" }
    ]
  }
}
```

### Field reference

| Field | Type | Required | Meaning |
|-------|------|----------|---------|
| `manifest` | int | yes | Manifest **schema** version: `2`, or `1` for a manifest without `commands` and without hook filters. `cg` refuses a manifest whose `manifest` it doesn't understand. |
| `name` | string | yes | Short, lowercase, `[a-z0-9-]+`. The install name, the `.cg.json` key, the legacy clone directory and the `ext:<name>:section` namespace. Must be unique in the registry. It needn't match a command or a binary. |
| `version` | string | yes | Extension semver. Recorded in `.cg.json`; compared on `cg extension update`. |
| `description` | string | yes | One line, shown in `cg extension list` and the registry. |
| `requires` | object | no | What the extension needs. Its one key, `cg`, is the lowest cg release the extension works with: `MAJOR`, `MAJOR.MINOR` or `MAJOR.MINOR.PATCH` (`2.1` means `2.1.0`), no leading `v`, no leading zeros, no suffix. Allowed in v1 and v2 manifests. See [Requiring a cg version](#requiring-a-cg-version). |
| `contributes` | object | yes | The contribution points (all eight keys below). Each is an array; an empty/absent array means "contributes nothing of this type". |

### Requiring a cg version

```json
"manifest": 2,
"name": "shopping",
"requires": { "cg": "2.1.0" },
```

Set `requires.cg` when the extension depends on something a given cg release
brought: a cg fix it relies on, or a contribution point an older cg ignores by
design (such as `gitignore` or `launcher`) that the extension can't work
without. Leave it out otherwise. A v2 manifest already implies cg 2.0, since
an older cg refuses it, so `"cg": "2"` adds nothing to one.

`requires.cg` doesn't replace a `manifest` version bump: a new field that an
older cg must not ignore still needs a new `manifest` version, because a cg
from before `requires.cg` ignores the key: cg 2.0 and later check it, and an
older cg installs the extension as if the key weren't there.

When the running cg is older than `requires.cg`:

- `cg extension install`, `cg extension update` and `cg init` (re-installing a
  missing extension) refuse before applying anything, naming every such
  extension of the run: `extension "<name>" needs cg <version> or newer; this is
  cg <running>. Update cg (cg update upgrade, or brew upgrade --cask cg), then
  run this again.` `--force` doesn't skip the check. `update` checks every
  extension it updates, including one already at its latest version, because
  an update re-applies it. `cg init` checks only those it re-installs.
- An extension already installed (from a pulled `.cg.json`, or by a newer cg on
  a shared store) keeps its commands for the [ownership
  check](#ownership-checked-before-anything-is-applied), but its
  [commands](#dispatch) stop with the same reason and hint instead of running,
  `cg start` skips its launcher with a warning, and `cg extension list` shows a
  `needs cg <version> or newer` line (`requirementUnmet` in `--json`). Its git
  hooks keep running, and its skills stay installed and keep counting for the
  skill-name check.

A development build (`dev`, or a version without `MAJOR.MINOR.PATCH`) skips
the check. A release candidate or a `git describe` build counts as its
release: `v2.1.0-4-gabc1234` meets `2.1.0`. The registry schema accepts
`requires.cg` with the same pattern.

### Contribution points

1. **`claude-md-sections`** — `[{ id, path }]`. Inserts the body of `path` into
   the workspace `CLAUDE.md` as an extension-owned section, delimited by
   `<!-- ext:<name>:section:start=<id> -->` / `<!-- ext:<name>:section:end=<id> -->`.
   This namespace is distinct from framework `cg:section` and user `user:section`
   blocks, so `cg sync` (which parses only `cg:section`) never touches extension
   fragments — and an extension can never clobber a framework section.
   Re-install/update replaces the section body in place; remove deletes the block.

2. **`notes`** — `[{ src, dest, index? }]`. Copies `src` (relative to the
   extension repo) to `dest` (workspace-relative, conventionally under
   `notes/`). A copied note is the user's to edit: see
   [Files you change](#files-you-change). The notes are also listed in the
   workspace notes index: see [Notes index rows](#notes-index-rows). Where it
   may go is limited: see [Install destinations](#install-destinations).

3. **`hooks`** — `[{ event, wrapper, command, matcher?, if? }]`. Installs the
   bash wrapper at `wrapper` into `.claude/hooks/<name>-<base>` (`<base>` is the
   file name of the cleaned path, with `/` or `\` as separator; a file name of
   only dots and spaces is refused), registers it
   for `event` in `.claude/settings.json` (additive merge — never clobbers
   existing hooks or user padding), and the wrapper `exec`s `command` (typically
   one of the extension's binaries).
   Mirrors framework hook style (DEC-004): user-readable, degrades to a no-op
   when the binary is absent.
   - **Filters (manifest v2).** `matcher` and `if` are optional strings that cg
     writes as Claude Code's own fields: `matcher` on the matcher group, `if`
     on the handler. Their meaning is Claude Code's; see the
     [hooks reference](https://code.claude.com/docs/en/hooks). An empty string
     is the same as leaving the field out. cg doesn't check `matcher`. It
     refuses `if` on an event where Claude Code doesn't evaluate it; the events
     where it does are `PreToolUse`, `PostToolUse`, `PostToolUseFailure`,
     `PermissionRequest`, `PermissionDenied` and `PreSkillShellCommand`,
     compared exactly. cg writes no other handler field (`onFailure`,
     `timeout`, …): other keys in an entry are ignored.
   - **One wrapper, several entries.** `if` holds one permission rule, so a
     hook that needs two rules lists two entries with the same `wrapper`. The
     wrapper is installed once, and each entry gets its own matcher group, in
     the manifest's order. cg refuses two entries with the same event,
     matcher, `if` and wrapper (an omitted matcher and `"*"` count as the
     same), and two different wrappers with the same file name, since both
     would install to the same path.
   - **Install and update** remove every earlier registration of the
     extension's wrappers, in any event, before registering the current
     entries, so a changed or dropped filter takes effect. A hand edit to one
     of these groups in `settings.json` is replaced.
   - **One owner per path.** Extension names and file names may both contain
     `-`, so two extensions can have the same install path: `b-x.sh` of `a` and
     `x.sh` of `a-b` both install to `.claude/hooks/a-b-x.sh`. `cg extension
     install`, `cg extension update` and `cg init` (re-installing a missing
     extension) refuse, before applying anything, a path that another installed
     extension, or another one in the same run, has. The error lists every such
     path with both extensions. `--force` doesn't skip the check, and identical
     content doesn't either. An installed extension whose ledger can't be read
     counts as having every path of its form. A file name may move from one
     extension to another in one update. A path that another installed
     extension also has (from a workspace an older cg set up) is kept when an
     extension is removed or drops the file: cg leaves the file and its
     registration, and says to run `cg extension update <other>`, because the
     file may hold the wrong extension's version. When that other extension
     may not have the path, because its ledger can't be read, cg also says how
     to delete the file if it turns out not to. Two paths that are one file only
     on some systems, such as `X.sh` and `x.sh`, are refused on every system, but
     kept only where they really are one file: see
     [Install destinations](#install-destinations).

4. **`commands`** — `[{ command, binary }]` (manifest v2). Each entry declares
   that `cg <command> …` runs the extension's `bin/<binary>`. A command is one
   or more words, each `[a-z0-9][a-z0-9-]*` (a letter or digit first: a word
   starting with `-` could never be typed), separated by single spaces (`live run`,
   `coderabbit approve`); its first word is its **namespace**. `binary` is any
   `[a-z0-9-]+` file in `bin/`, and one binary may serve several commands. The
   binary is recorded in the ledger, **not** copied into the workspace. cg owns
   the command tree: see [Extension commands](#extension-commands) for the
   rules install enforces and how a typed command finds its program. Not
   supported on Windows yet
   ([#239](https://github.com/mnemcik/consigliere/issues/239)).

5. **`templates`** — `[{ src, dest }]`. Copies a file to any workspace path
   (conventionally under `templates/`), with the same copy semantics as notes,
   including [Files you change](#files-you-change), without the index rows. A
   copied template is the user's once installed. It is no longer the way to
   ship a skill: use `skills`, which cg keeps managed.

6. **`skills`** — `[{ src, executables? }]` (manifest v2). Ships the
   directory `src` (holding `SKILL.md`, in the
   [Agent Skills](https://agentskills.io/specification) format) as a skill
   named after its base name. Every file below `src` is installed; the files
   `executables` lists, relative to `src`, are installed `0755`, every other one
   `0644`. See [Extension skills](#extension-skills).

7. **`git-hooks`** — `[{ hook, script }]`. Copies the executable `script` to
   `.cg/git-hooks/<hook>.d/<name>-<base>` in the workspace (`<base>` as for
   `hooks`, and refused or kept in the same way when another extension has the
   path: see **One owner per path** there), where it is
   versioned like any other file. `hook` is a client-side git hook:
   `pre-commit`, `prepare-commit-msg`, `commit-msg`, `post-commit`,
   `post-checkout`, `post-merge`, `post-rewrite`, `pre-push` or `pre-rebase`.
   What runs the scripts is a cg dispatcher at `.git/hooks/<hook>`, which
   gives each script the hook's arguments and stdin (a script without the
   execute bit runs through `sh`) and exits non-zero if any script did,
   which only matters for `pre-*` hooks. It needs no temporary folder: it keeps
   the stdin in memory and passes it to each script through a pipe. As with a
   plain git hook, git waits for a background process that a script starts and
   that keeps this stdin open while more than about 64 KB of it is unread; start
   such a process with `</dev/null`. The dispatcher lives in the shared git dir,
   so commits in every worktree run it, and it reads the scripts from the main
   worktree: a script added in a session worktree takes effect once it has
   landed.
   - **Trust.** Git never versions hooks, so that a pull or a checkout cannot
     make code run. Versioned scripts would undo that, so a script runs only
     when it is *approved*: its content must match the same script in the
     store's tree at the commit `.cg.json` records for that extension. That is
     a commit of the recorded repo that is on one of its branches or tags (the
     store fetches nothing else, so fork refs such as `refs/pull/*` never
     qualify). A recorded commit can still arrive by pull, so `cg init`
     restores code the `.cg.json` names, not only code installed by hand on
     this machine. cg writes the approved scripts (path and git
     blob id) to `cg-hooks.allow` in the git dir, which is not versioned. The
     dispatcher runs only listed scripts whose content still matches, and
     warns about any other; cg reports unapproved scripts too. A script that
     arrives by pull or checkout therefore does not run until `cg extension
     install` or `update` approves it, unless the tree for that exact commit is
     already on this machine (below), and on a new machine scripts start running
     once `cg init` or `cg extension install` has fetched it. The list has one
     script per line, so a script with a control character in its name is never
     approved. In a workspace whose own path has one, no script is, and cg
     installs no hook and removes the ones it installed.
     Approval follows `.cg.json`, and trees are shared by every workspace on the
     machine. So a `.cg.json` entry, including one that arrives by pull,
     approves the scripts of a commit already in the store for another
     workspace, without an install in this one.
   - **Reconciling.** `.git/hooks` is not versioned, so cg installs or removes
     dispatchers to match the approved scripts on `cg extension
     install|update|remove`, `cg init`, `cg sync --apply` and every session
     start (`cg session pull-latest`, which reports problems as a session
     message).
     One cg run at a time does this. Another one waits up to 5 seconds for its
     turn; if it doesn't get it, it leaves the hooks as they are and says so,
     and the next session start checks them again. Where cg can't use its lock
     (`cg-hooks.lock` in the git dir), it goes on without one, and warns when
     it changed something: two cg runs at the same moment can then still lose
     a hook of your own.
     When cg can't find out what it needs, because a `git` command or a read
     fails, it installs and removes no hook and warns with the error: a script
     that couldn't be checked is not taken for one that isn't approved. When
     only the hook file itself can't be read, cg leaves that hook alone and
     does the others.
   - A hook file that existed before cg is moved to `<hook>.pre-cg`, runs
     first, and is restored when the last approved script for that hook goes.
     A hook that is a symbolic link to another hook keeps running your code,
     whichever of the two cg takes over. Like every kept hook, it is started
     under the name of the file it is kept as: a script that two hooks share
     through a link and that looks at its own name can see `pre-commit.pre-cg`
     when git started `pre-push`. Use a copy of the script instead of a link
     then. If such a script starts itself again and again, cg stops it after 10
     nested runs with a message and exit code 1 (it counts in the environment
     variable `CG_LINKED_HOOKS`). A kept link that leads back to its own hook holds no code, so cg
     deletes it instead of restoring it.
   - When `core.hooksPath` is set, cg installs and approves nothing and warns,
     rather than write into a directory that may be versioned or shared. It
     still takes scripts whose approval ended off the approved list, also when
     it ended because the extension's tree is missing on this machine. Once
     `core.hooksPath` is unset, the next run approves what it can again.
   - Requires git 2.31 or later (`rev-parse --path-format`).

8. **`gitignore`** — `[{ id, path }]`. Inserts the lines in `path` into the
   workspace `.gitignore` as an extension-owned block, delimited by
   `# ext:<name>:gitignore:start=<id>` / `# ext:<name>:gitignore:end=<id>`
   (comments, so git ignores the markers). It works like `claude-md-sections`:
   `.gitignore` is created if there is none, re-install/update replaces the
   block in place, and remove deletes it. Remove also deletes a `.gitignore`
   left holding nothing but whitespace, so an install that created the file
   leaves no trace (this also removes a `.gitignore` the user had left empty
   before the install). Lines outside the block are kept; the only edits outside it are a final newline added to a file that lacks one, and the one blank line put before the block, which remove takes away again. Markers are
   matched as whole lines, so an id that is a prefix of another (`cache`,
   `cache-v2`) never matches the longer one.
   A cg older than this contribution point ignores the key: it doesn't write the
   block, and it doesn't know about a block a newer cg wrote, so its `remove`
   leaves that block behind.

9. **`launcher`** — `[{ binary, args? }]`, at most one entry. Makes
   `cg start` (and bare `cg` in a workspace) run `bin/<binary> <args…> --
   <agent argv…> <user args…>` instead of the agent (`session.agent`) directly;
   the binary is expected to exec the agent itself, e.g. inside a terminal
   multiplexer:

   ```json
   "launcher": [{ "binary": "cg-tmux", "args": ["launch"] }]
   ```

   Like `commands` it touches no workspace files and is recorded in the
   ledger. Because the ledger is committed in the workspace, `cg start` doesn't
   trust it alone: it runs a launcher only when the extension's own manifest,
   in its tree at the recorded commit, validates, carries the extension's name
   and declares the same entry, and the binary exists there. Otherwise it warns, naming the extension, and
   starts the agent directly; `cg init` restores a missing tree. When two
   installed extensions contribute a launcher, `cg start` refuses and names
   them (bare `cg` prints help instead), and a launcher that fails to start is
   named in the error. Not supported on Windows yet
   ([#239](https://github.com/mnemcik/consigliere/issues/239)).

   A cg older than this contribution point ignores the key, so the extension
   still installs and `cg` keeps its older behaviour; it records no launcher in
   the ledger either. After upgrading cg, run `cg extension update <name>` to
   get the launcher. That also moves the extension to its latest version.

## `cg extension` subcommand suite

| Command | Behaviour |
|---------|-----------|
| `cg extension install <registry>/<name>` | Resolve `<name>` in the **named** registry `<registry>` (from `.cg.json` `registries`; the built-in `cg` alias is the public catalogue) → fetch `repo` into the store and export the tree for the resolved commit → read manifest → apply all contributions → write ledger + `.cg.json` entry, including the commit. **Names are always fully qualified** — a bare name is rejected, so the source is unambiguous (no first-match search, no [dependency confusion](#multiple-registries-fully-qualified-names)). |
| `cg extension install … --force` | Overwrite existing files the extension ships that no ledger records as its own. Without it, install refuses, before changing anything, when such a file differs from the extension's version. See [Files you change](#files-you-change). |
| `cg extension install … --switch-source` | Replace an installed extension with the one of the same name from this source. Without it, install refuses a name that is installed from another source. See [One source for each name](#one-source-for-each-name). |
| `cg extension install <repo-url>` | Skip the registry: fetch the URL directly, read its manifest, take `name` from the manifest. Source recorded as `direct`. |
| `cg extension install … --ref <tag\|branch\|commit>` | Install at that ref. Default: the default branch. |
| `cg extension install <repo-url> --path <subdir>` | Install a co-located extension whose manifest lives in `<subdir>` of a monorepo. Direct installs only; registry entries carry their own `path`. See [Co-located extensions](#co-located-extensions-monorepo). |
| `cg extension list [--json]` | List installed extensions for the current workspace: name, version, source, repo (with its credentials hidden; see [Credentials in repo and registry URLs](#credentials-in-repo-and-registry-urls)), and the commands each declares. A command whose namespace is a built-in is flagged: it can't run, because the built-in wins. An extension that [needs a newer cg](#requiring-a-cg-version) is flagged too. |
| `cg extension remove <name> [--purge]` | Reverse every contribution recorded in the workspace ledger (delete the `ext:<name>:section` block, copied notes/templates that are still as cg wrote them, hook wrapper + settings entry, git-hook scripts and any dispatcher left with nothing to run, the notes index block), except a hook path another installed extension also has ([kept](#contribution-points)), drop the `.cg.json` entry, delete the ledger. The store's trees are shared, so they stay; `--purge` deletes only a legacy name-keyed clone. For an entry whose name isn't a valid extension name, it drops only the `.cg.json` entry and reads and deletes nothing else. |
| `cg extension update [<name>]` | Move a **single-repo** extension to its latest tag (or its default branch when untagged), record the new commit, then re-apply contributions (replace-in-place). A **co-located** (subdir) extension instead tracks the default branch and versions from its manifest — see [Co-located extensions](#co-located-extensions-monorepo). No `<name>` updates all installed extensions. Copied notes and templates you changed are kept: see [Files you change](#files-you-change). Every target's new version is fetched and its [commands checked](#extension-commands), with the extensions not being updated, before any target is applied; so are its [hook paths](#contribution-points) and its [skills](#extension-skills), including uncommitted edits to managed skill files across all targets. |
| `cg extension pending [--json]` | List copied files that both you and the extension changed, which update left as yours. |
| `cg extension diff <name> <file>` | For a pending file, show the extension's change and yours, each against what cg installed, and whether a three-way merge is clean. |
| `cg extension resolve <name> <file> --merge\|--keep\|--take` | Settle a pending file: merge the extension's change into yours (refused unless the merge is clean), keep yours, or take the extension's. Each makes the extension's version the new baseline. |

**Every workspace file is written atomically.** Install, update, remove and rollback write each file (copied notes, templates, hook wrappers, git-hook scripts, `CLAUDE.md`, `.gitignore`, `settings.json`, the ledger, `.cg.json`) to a temp file in the same directory and rename it into place. A hook or shim run by a parallel session therefore sees the old file or the new one, never a half-written one. A failed write leaves the previous file intact. Copied files get a fixed mode (`0644`, or `0755` for hook and git-hook scripts); `CLAUDE.md`, `.gitignore`, `settings.json`, the ledger and `.cg.json` keep the mode they have, and a new one gets `0644` regardless of the umask. A file without its owner write bit is refused rather than replaced. This checks the mode bits, not access rights, so it also refuses root, and it doesn't catch a writable-looking file owned by someone else. A symlink is followed, so its target is replaced and the link survives. For an extension's files that holds only [inside the workspace](#install-destinations), and hook wrappers and git-hook scripts may not be links at all. Hard links to a replaced file keep the old content.

### One command at a time

`cg extension install`, `update`, `remove` and `resolve`, `cg init`, `cg sync --apply` and `cg migrate --apply` change
the same files as a [rename of projects and areas](renaming-projects-and-areas.md), which can start by itself at session
start. So in a workspace that is a git repository, they take turns:

- A command that finds another one at work says that it waits. After 60 seconds it ends with exit code 4 and has changed
  nothing: run it again later. The lock ends with the command that has it, also when that is killed, so there is never
  a file to delete.
- `cg worktree land` takes part while it moves the main checkout. A land onto the local landing branch waits like the
  commands, and after 60 seconds nothing has landed. A land that pushes waits only after the push, for up to 10 seconds.
  Then it leaves the checkout as it is, says how to bring it up to date, and has succeeded. A land through a pull request
  never waits.
- The pull at session start doesn't wait. It is skipped, says so, and the next session start tries again.
- When the lock can't be taken, for example because the `.git` folder isn't writable, the command warns that it isn't
  protected and does its work. So does a command in a git hook that another cg command set off, when that one has the
  lock: it would wait for a command that waits for the hook. A land that pushes leaves the checkout as it is there.

Commands that only read, such as `cg extension list`, never wait.

### Names and sources

An extension has two names. The **installed name** is the `name` in its manifest:
the one in `.cg.json`, the ledger, the hook files and the markers, and the one
`cg extension update`, `remove`, `diff` and `resolve` take. The **catalogue
name** is the part after the alias in `cg extension install cg/tmux`, and only
finds the entry in the registry. The two can differ.

Install, update and `cg init` (re-installing a missing extension) check the
names of the whole run as soon as they have read the manifests, before applying
anything. Neither `--force` nor `--switch-source` skips the check of reserved
names.

#### Reserved names

`cg`, and every name that starts with `cg-`, is for cg's own extensions. cg
refuses an extension with such an installed name unless it comes from

- cg's own repository, `https://github.com/mnemcik/cg-extensions`. It is
  recognised at that address, at
  `ssh://git@github.com/mnemcik/cg-extensions` and at
  `git@github.com:mnemcik/cg-extensions`, each with or without `.git` and a
  final `/`, in any letter case, with or without the default port in the URL
  forms, and with a user name or token in the https form. No other address
  counts: not `http://`, not an ssh host alias from your own configuration, not
  a fork; or
- a folder on this machine, which is how extensions are developed: an absolute
  path (`install` makes a relative one absolute), or a `file://` address without
  a host or with `localhost`, without `..` in it. A path that starts with two slashes or
  backslashes is a network share, and doesn't count. Neither does a file, such
  as a git bundle.

Replacing cg's catalogue with `CONSIGLIERE_EXTENSIONS_REGISTRY` changes none of
this. The rule says which repository an extension comes from; extensions still
aren't signed.

An extension that was installed before cg had this rule, and breaks it, keeps
working: its commands, launcher and hooks run, its pending files can be
resolved, and it can be removed. Updating it is refused, and so are
`cg extension update` for all extensions (name the others one by one) and
`cg init` on a machine that doesn't have its source. `cg extension remove
<name>` settles it.

New **skills** whose name starts with `cg-` are reserved in the same way: see
[Extension skills](#extension-skills). Commands, notes and templates are not:
the first extension that has one keeps it. That goes for a note or template
whose destination is in a skills or commands directory too.

#### One source for each name

`cg extension install` refuses an extension whose name is already installed from
another source, and names both. With `--switch-source` the new source replaces
the old one, and files are treated as in an install from the same source, so
notes and templates you changed are kept. The option does nothing when there is
no other source to switch from.

Two sources are the same when they are one repository on one host (https or
ssh, any user name, the default port or none, with or without `.git` and a final
`/`; the letter case of the path counts, except for cg's own repository, and an
ssh path that starts with `~`, or with `/` after `host:`, counts as written), or one
folder on this machine, or two addresses of cg's repository. Anything else has
to be the same text. The folder inside the repository doesn't count, so an
extension can move within its repository.

#### cg's own extensions get a cg- name

An extension of cg's own that you installed as `x` becomes `cg-x` when its new
version has that name. Nothing changes until you update: `x` keeps working.
`cg extension update`, an install of the new version, and `cg init` for an entry
without a commit then rename it, when the new version comes from the same source
and folder as `x`, and that source may use the name ([Reserved
names](#reserved-names)). Catalogue names stay: `cg extension install cg/x`
still installs it, and `cg extension update`, `remove`, `diff` and `resolve` take
`cg-x`. Given `x`, they name `cg-x`.

After the rename only the new name is in `.cg.json`, the ledger, the hook and
git-hook files, `.claude/settings.json` and the markers. The text between the
markers stays where it stands in `CLAUDE.md`, `.gitignore` and the notes index.
Notes, templates and skills keep their paths, and your changes to them are
treated as in any update. The extension's commands, its own settings and its
state don't change.

What to do about it:

- **Restart open agent sessions** in the workspace. They still look for the old
  hook files. cg says so at the end of the run.
- **Update cg first on every machine that shares the workspace.** An older cg
  doesn't know the rename: its `cg extension update` stops, for all extensions,
  until cg is updated.
- **Commit the rename by itself**, before anyone else changes the extensions of
  the same workspace on another branch. Otherwise `.cg.json` conflicts.
- **Change your own files that name an old hook file** by hand, such as a
  permission rule for `.claude/hooks/x-gate.sh`.

cg doesn't rename any other extension. It refuses, and changes nothing, when

- a new version has another name in any other way, or comes from a source that may
  not use the name. Remove the extension and install it again to switch;
- `cg-x` is installed as well: remove `x`;
- you install an old version named `x` while `cg-x` from the same source and
  folder is installed;
- one block of text stands under both names in a file: delete one of the two;
- the ledger `.cg/ext/x.json` is missing, so nothing says what to rename: restore
  it from git. When git has no copy, run `cg extension remove x`, delete by hand
  its old texts, its hooks (also their entries in `.claude/settings.json`) and its
  skill files, and install it again. `--force` on that install would also
  overwrite notes you edited;
- `.cg.json` lists `x` twice: delete one of the entries.

#### An update that fails or is cut off

When an install, an update or a restore by `cg init` fails, cg puts every file of
that extension back, so the version you had keeps working. The error names any
file it couldn't put back, for example on a full disk: restore those from git, and
delete the ones it calls new. When it stops while it
[gives files their new names](#renamed-files), before it has written anything, it
takes back only the renames, so what another program changed meanwhile stays. This
doesn't cover skill files, which cg renames later. Extensions that the same run already finished stay,
and are recorded. One thing can be missing then: if the failed extension's entry
records a source this run fetched, cg removes that source again. An extension of the run that was applied from the same source stays
recorded, but its commands don't run until you have fixed the failure and run
`cg init --force`.

An install or update that is cut off (the machine stops, the process is killed)
can't put anything back. **Run the same command again before you do anything else
with that extension.** It finishes the work, a rename included, unless its source
has a newer version by then. Until then, a hook or a text can be in the workspace
that no ledger records, and removing the extension or installing it from another
source would leave it there.

A `cg init` that was cut off while it restored extensions is different: a second
one takes an extension whose source is already on the machine for restored, and
doesn't apply it again. Delete the sources of this workspace's extensions first
(their folders under `trees/`, see [Install layout](#install-layout-dec-002)),
then run `cg init --force`. Until that has finished, other workspaces that use the
same source can't run its commands.

### Install destinations

`cg extension install`, `cg extension update` and `cg init` (re-installing a
missing extension) check where every file goes before applying anything, for
every extension of the run. `--force` doesn't skip the check. They refuse:

- **a hook wrapper or git-hook script** whose destination is a symbolic link or
  anything else but a regular file, or lies in a folder that leads outside the
  workspace through a link (on Windows, a junction too). A hooks folder that
  links to another folder of the workspace works, but not one that leads into
  `.git/`, or that `.git/` itself links to. If yours does, replace the link with
  a real folder. Git hooks go through the approved dispatcher
  (see `git-hooks` above), which this doesn't affect.
- **any other file that a link leads outside the workspace**: a note or
  template, and what the install edits: `CLAUDE.md`, `.gitignore`,
  `.claude/settings.json`, the notes index and the ledger. A link that stays
  inside the workspace works, such as `CLAUDE.md` linked to `AGENTS.md`. To
  keep, say, `notes/` in a synced folder, move the real folder into the
  workspace and put the link in the other place.
- **a note, template or skill file** in a reserved place: `.claude/hooks/`,
  `.claude/settings.json`, `.claude/settings.local.json`, `.cg.json`, or
  anywhere in `.cg/` or `.git/`. For a note or template, the `.git/` and
  `.claude/` places count in every subfolder too; for a skill file, only
  `.git/` does. Only `hooks` and `git-hooks` entries put files there. Letter
  case, other spellings of the path and links that lead there count too, and so
  does the place that a link in a subfolder leads to: with `sub/.claude` linked
  to `conf`, a note can't be `conf/settings.json`. To find such links cg reads
  the workspace's folders, without following links. In a folder it can't list,
  it looks only for a `.git` and a `.claude` directly in it, so it doesn't
  recognise a link deeper there.
- **two files of one extension that are one file, or would be on some systems**:
  hook wrappers, git-hook scripts, notes, templates and skill files, in any
  combination, and a note or template inside the folder of one of the extension's
  own skills. Letter case (with `ß` the same as `ss`, and a ligature such as `ﬁ` the
  same as its letters), composed or decomposed Unicode letters, invisible
  formatting characters, trailing spaces and dots, and what follows a colon don't
  count, and links are followed. The answer for two names is the same on every
  system, so an extension that installs for its author installs for everyone. An
  extension installed by an older cg that breaks this keeps working and can be
  removed. Until its author renames the file, updating it is refused, and so is
  `cg init` on a machine that doesn't have the extension's source yet.
- **a file or folder name with a control character**, for any file an extension
  installs, and, for a note, template or skill file, **a name that Windows keeps
  for a device**, such as `nul`, `con.md` or `COM1.txt`. Hook files start with the
  extension's name, so theirs can't be one. The answer is the same on every
  system. An extension that an older cg installed with such a name keeps working,
  as above; only its git-hook scripts with a control character in the name never
  run, since cg doesn't approve them.
- **a skill file that leads to the workspace's own `SKILL.local.md`** of that
  skill, for example by its Windows short name or through a link. A
  `SKILL.local.md` that is itself a link to a skill file is fine.
- **an extension that adds text to `CLAUDE.md`, `.gitignore` or the notes
  index** when that file leads into one of these reserved places, or into the
  `.git/` of a subfolder.
- **an extension whose ledger leads into `.git/`**, also a subfolder's, or one
  with hooks, now or before the update, when `.claude/settings.json` does.
- **a note, template or skill** where another extension's ledger, or another
  extension of the same run, has a note, template or skill file, also when the
  content is identical. Paths are compared by where they lead, and the
  differences between names that don't count above don't count here. A note or template may move
  from one extension to another in one update; if its content changes with the
  move, or it was a skill file, first update the extension that drops it. Two
  extensions that already share a note or template, from an older cg, can still
  be updated and re-installed, together or one after the other. When one of two
  that share any file is removed or drops it, cg keeps the file for the other and
  says so. When another extension's ledger can't be read, a file already at the
  destination counts as possibly its own.

`cg extension update` and `cg extension remove` refuse in the same way, before
changing anything, when a file they would edit or delete leads outside the
workspace, or when `.claude/settings.json`, the ledger or a skill file they would
change leads into `.git/`, or when a skill file they would delete leads to that
skill's `SKILL.local.md`. A hook file that an older cg put in `.git/` can still
be removed.
`cg extension resolve --merge` and `--take` make the checks for
reserved places and for links too; `--keep` leaves the file as it is.

All three refuse when the ledger, which they update, leads outside or into
`.git/`.

A file that an update drops stays when a hard link or a symbolic link makes it one
file with a file the extension still has. This holds for notes, templates, skill
files, hook wrappers and git-hook scripts. cg names both files and no longer manages
the dropped one. The same goes for a file that an update or a remove leaves because
it is one file with another extension's: cg names that file and that extension. An
extension that records the dropped file itself still has it, so there cg says to
update that extension.

A hard link counts only while the two are still one file after the update. Writing a
file separates it from its hard links; cg always writes hook files, and writes any
other file when its content is new. The dropped one is then handled like any
[file the extension no longer ships](#files-you-change). A skill file stays even then,
and so does a hook file whose name changed only by letter case.

A skill can be installed for two targets whose folders are one place, for example
with `.claude/skills` linked to `.agents/skills`. Each of its files is then written,
renamed, deleted and named once, and recorded under both paths.

### Renamed files

When a new version renames a hook wrapper, git-hook script, note or template only
in one of the ways that don't count above, such as `Guide.md` to `guide.md`, the disk
can take both names as one file. macOS and Windows do so for letter case, but for `ß`
and `ss`, or a ligature and its letters, only macOS does. Where they are one file,
`cg extension update` treats it as the same file: your edits to a note or template are kept, one you deleted stays
deleted, and a hook is registered once, under its new name. cg also gives the file its new name on disk,
as it does when the name on disk isn't the recorded one, for example after a clone
in which git kept the old name. Folder names stay as they are. Where git still
tracks the old name, cg prints the `git mv` command to run. If the update fails, the
old name [comes back](#an-update-that-fails-or-is-cut-off).

Elsewhere, such as on Linux, the two names are two files as long as the old one is there: the new one is
installed, and the old one is handled like any
[file the extension no longer ships](#files-you-change). A note or template whose old
file you deleted counts as renamed there too, so it stays deleted. When you
made one of the two names a link to the other, the new name takes over the record, so
your edits are kept, and the old one is a file the extension no longer ships.

### Credentials in repo and registry URLs

A repo or registry URL in `.cg.json` may carry credentials
(`https://user:token@host/repo.git`). cg keeps them in `.cg.json` as written
and hands them to git, but never prints them: `cg extension install`, `update`,
`list` (text and `--json`), registry fetches and every error, git's error
text included, show the URL with its userinfo hidden
(`https://***@host/repo.git`). A URL whose credentials cg can't locate is shown
as `***`, and a repo in git's remote-helper form `<transport>::<address>` as
`<transport>::***`: a remote helper reads its address its own way.

### Git transports

cg clones and fetches only over `https`, `ssh`, `git` and `file` (a local path
included). This holds for every git repository cg reads: extension repos, git
registries, [share repos](share.md) and the workspace's own remote (`cg worktree
create` and `land`, and the session-start pull). Any other transport is refused
before git starts it: plain `http`, and every
[remote helper](https://git-scm.com/docs/gitremote-helpers), whether written
`<transport>::<address>` or as a URL with the helper's name as its scheme.
Otherwise a registry entry could choose which installed helper runs.

The limit also applies where a remote redirects: an `https` repo whose server
redirects to plain `http` is refused. A git hook of yours that runs during a
clone, fetch or checkout by cg (a `post-checkout` in a global `core.hooksPath`,
say) inherits the limit for its own git commands.

To use another transport you trust, allow it by name in your git config:

```bash
git config --global protocol.http.allow always
```

`protocol.<name>.allow` settings you already have are kept, stricter ones
included (`protocol.file.allow never` still refuses local paths), and your
`protocol.allow` still applies to the four transports above, but it doesn't
allow others. cg reads the settings that apply where it runs git, so one that
only another repository gets isn't kept for the four transports: a new clone's
own (an `includeIf` on its path or remote URL, or the `config` in your git
template directory), or a submodule's, when a fetch goes on into submodules.
Git's `GIT_ALLOW_PROTOCOL` environment variable overrides all of
this, as it does for git itself.

### Notes index rows

When the workspace has a notes index, install lists the extension's notes in
it. The index is the file `.cg.json` names under `indexes.notes`, or
`notes/INDEX.md` when it names none. With no index file, nothing is written
and none is created.

The rows go in one block per extension, appended at the end of the index under
their own heading, so removal is exact and extensions never share a block:

```markdown
<!-- ext:1password:index:start -->
## From the 1password extension

- [Credentials & Secrets — 1Password in the Loop](credentials-policy.md) — how to handle credentials through 1Password
<!-- ext:1password:index:end -->
```

- **Link text** is the note's frontmatter `title`, else its first `# ` heading,
  else its file name.
- **Description**, after the dash, is the optional one-line `index` field of
  the note's manifest entry. Without it the row is the link alone.
- **A note the index already links to**, anywhere outside this block, gets no
  row, so a row you placed by hand stays the only one. With every note linked,
  the block is removed. A link counts when it is a markdown inline link
  (`[text](path)`) or a reference definition (`[label]: path`) whose path,
  resolved from the index's directory, is the note. Wikilinks don't count.
- **Broken markers** (a start with no end, or a block that appears twice) make
  install, update and remove stop with an error naming the index, rather than
  guess where the block ends. Fix or delete the markers and run it again.
- **Line endings:** an index whose every line ends in CRLF is written back as
  CRLF. Any other index is edited as it is.
- **A note you changed** is listed as it is on disk, and one you deleted gets
  no row. `cg extension resolve` doesn't touch the index, so after it the row
  catches up on the next update or reinstall.
- The block is cg's: update rewrites it and remove deletes it, so put your own
  rows outside it. The ledger records it under `indexRows`.

Templates get no rows.

### Files you change

Copied notes and templates are yours to edit once installed. The ledger records
the git blob id of the version cg last wrote for each one (`files`), and install,
update and remove compare three versions: that one (the base), what is on disk,
and what the extension ships now.

| On disk vs base | Extension vs base | What cg does |
|---|---|---|
| unchanged | changed | updates the file |
| changed | unchanged | leaves your file alone, silently |
| changed | changed | leaves your file alone and records it as **pending** |
| (no base: not installed by cg) | differs from disk | install refuses without `--force` |

Deleting a copied file is a change too: cg doesn't recreate it, and raises it as
pending if the extension changes it. `remove` deletes a copied file only when it
is still as cg wrote it, and says which ones it kept. A file a new version no
longer ships is treated the same.

Content is compared with line endings normalised to LF, so a CRLF checkout of
the workspace (Git for Windows' default `core.autocrlf`) matches the repo's LF
version, and for a repo that stores LF the ids are its own blob ids on every
machine. If an
extension's repo stores a file with CRLF, `diff`, `--merge` and `--take` can't
read its versions and say so; `--keep` still works.

A ledger from before cg recorded these ids uses the previous version's own files
as the base. That base is exact when the entry records a commit (the store's tree
for it). It is **uncertain** when it comes from a legacy name-keyed clone, which
may have moved since the install: a file that matches neither it nor the new
version is then raised as pending, never kept silently. When there is no base at
all (a legacy entry whose clone is gone), a file that differs from the new
version is raised too, and only `--keep` or `--take` apply.

**Pending files are raised at the next session start.** `cg session pull-latest`
(the framework `SessionStart` hook) adds a one-line notice for the user and
context for Claude, which tells Claude to go through each file with the user:
run `cg extension diff`, recommend merge, keep or take with a reason, and run
`cg extension resolve` with the user's choice. The record is in the workspace
ledger, so it travels with the workspace: an update nobody watched, such as
`cg init` on a new machine, is raised in the next session wherever it runs. The
notice repeats every session until the file is resolved.

Hook wrappers and git-hook scripts are not covered: they are code that must
match the extension's source for the trust model, so cg always owns them.
`claude-md-sections` and `gitignore` blocks are delimited and replaced as a
whole.

### Re-install on fresh clone

`.cg.json` records each installed extension and its commit. For every
`extensions[]` entry whose tree is missing on this machine, `cg init` fetches
**that commit** and re-applies its contributions, so every machine applies the
same content no matter what upstream holds by then. An entry without a commit
is installed from the default branch, and the commit is recorded. Every missing
tree is fetched and the [commands](#extension-commands) of the whole set (the
re-installed extensions and those already present) checked before the first is
applied: on a conflict `cg init` reports every conflict and re-installs none.

## Extension commands

An extension declares the commands it provides in its manifest's
[`commands`](#contribution-points), each served by one of its binaries. cg
owns the command tree, so a typed command maps to exactly one program, and a
permission grant written for a command (`Bash(cg coderabbit approve *)`) only
ever reaches the code of the extension that declared it.

### Naming

- A **subject namespace** is vendor-neutral and may be shared:
  `cg pr merge` and `cg pr watch` can come from different extensions.
- **Vendor-specific commands** use the vendor's namespace:
  `cg coderabbit probe`, `cg coderabbit approve`.
- Neither the namespace nor the binary has to match the extension's name.

### Ownership, checked before anything is applied

`cg extension install`, `cg extension update` and `cg init`'s re-install compare
the incoming manifests' commands with the commands of every other extension
installed in the workspace, and refuse, naming the commands and extensions,
before changing anything, when:

- another extension already declares the same command;
- a command is inside another extension's command, or the reverse: with `pr`
  installed, `pr merge` is refused, and with `pr merge` installed, `pr` is;
- its namespace is a built-in cg command or alias (`start`, `extension`,
  `ext`, `help`, `completion`, …) and the extension doesn't already own it:
  built-ins always win, so it could never run.

Two extensions may declare different commands in one namespace (`pr merge`
and `pr watch`). One extension may nest its own commands (`shop` and
`shop add`). An update that keeps an extension's own commands, or moves a
command from one extension to another in a single `cg extension update`, is
not a conflict. A removed extension's commands are free again.

An installed extension's commands are read from its ledger and counted only
when its manifest, in its tree at the recorded commit, declares the same
command with the same binary and that binary exists. A ledger that can't be
read might declare anything, so install, update and `cg init` refuse incoming
commands until it is restored; and an extension being installed, updated or
restored needs its own ledger readable, so nothing is applied when one isn't.
The ledger is committed in the workspace, so it isn't trusted on its own, just
as for the [launcher](#contribution-points). Another installed extension whose
tree can't be read (missing or damaged in the store) can't have its commands
verified, so install and update refuse before applying anything, naming it and
`cg init --force` as the fix (`cg init` restores missing trees before its own
check), whether or not its ledger lists commands. An update's own targets
don't count: they are fetched first.

A built-in added by a later cg can shadow a command an extension declared
earlier. The extension still **owns** that command: its installed version's
manifest, at the recorded commit, declares it (the ledger alone doesn't count;
a missing binary doesn't end ownership, an unreadable tree owns nothing). An
update that keeps an owned command goes ahead with a warning; one that adds a
new command in the built-in's namespace, or moves the command to another
extension, is refused. `cg init` restores the recorded versions, so it only
warns. The built-in still wins at dispatch, and `cg extension list` flags the
command: it can't run.

### Dispatch

When `cg <words> …` is not a built-in, cg matches the typed words (the leading
arguments after cg's own flags, up to the first one starting with `-`) against
the declared commands of the workspaces it consults, in order (see
[Which workspace serves](#which-workspace-serves)):

1. The first workspace whose ledgers have any command in the typed namespace
   (whether or not it checks out, see 3) decides it; later workspaces and
   `$PATH` aren't consulted for it. The longest declared command the typed words start
   with wins, and its binary runs with every argument after the namespace word,
   as git and gh do: `cg live run --until-pane x` runs `bin/cg-live run
   --until-pane x`. The binary finds the command cg matched in `CG_COMMAND`
   (`live run`, or `live` for a bare-namespace entry).
2. A typed command that matches none of the namespace's declared commands is a
   usage error that lists them. Because matching stops at the first flag,
   `cg live --x run` matches only `live`: an extension that wants a bare
   namespace to reach its binary declares the namespace itself too.
3. Before running a binary, cg re-checks the entry against the extension's
   manifest in its tree at the recorded commit, as above. An entry that fails
   stops dispatch with an error naming the extension and the fix, to run in the
   workspace that served it. For a damaged tree (its manifest can't be read, or
   the binary is gone): remove the extension's store tree if it is still there
   and run `cg init --force` (which restores only a missing tree), or
   `cg extension update <name>`. For a ledger that disagrees with an intact
   manifest: `cg extension update <name>`, which also moves it to its latest
   version (the tree is shared by other workspaces, so it stays). For a legacy
   entry without a recorded commit, remove its clone if it is still there;
   `cg init --force` then reinstalls it from its default branch. For an invalid `path` in `.cg.json`: correct the entry. cg never falls back to another program for it. Two
   ledgers declaring the same command in the namespace (a hand-edited or pulled
   `.cg.json`) stop dispatch too. So does a `.cg.json` or ledger that can't be
   read (it might declare the command; the error names the file to restore),
   and a current directory cg can't determine.
4. When no consulted workspace declares any command in the namespace, cg runs a
   `cg-<namespace>` executable on `$PATH`, if there is one, with the arguments
   after the namespace (a plain name: one with a path separator or a colon is
   never looked up). A spelling the lookup would still match to a declared
   namespace is refused too: another case on macOS and Windows, and on
   Windows trailing dots and spaces and any extension (so `cg shop.v2` and
   `cg shop.` are refused when `shop` is declared). A namespace an extension declares never reaches `$PATH`, whether or not
   the full command matched.

Otherwise cobra's "unknown command" error is shown, with a hint that an
extension's command runs inside the workspace that installed it, and whether
`CG_WORKSPACE` is set. Built-in commands always win over extension commands
and `$PATH` programs. No extension `bin/` directory is added to `$PATH`.

### Which workspace serves

`cg start` (and bare `cg`) starts the session with `CG_WORKSPACE` set to the
absolute workspace root it resolved, a worktree's root when started in one. A
launcher must pass it on into the session it creates (a terminal multiplexer
doesn't by default: `tmux new-session` needs `-e CG_WORKSPACE=…`). Dispatch
reads it (and never rewrites it) to pick the workspaces it consults:

| Where the command runs | Consulted, in order |
|---|---|
| `CG_WORKSPACE` unset | the current directory's workspace, then `$PATH` |
| inside the session's workspace | that workspace |
| inside one of its worktrees (listed by `git worktree list` in the session's workspace) | that worktree, so its own extension changes count |
| inside another workspace, e.g. a cloned repo's | the session's workspace, then the other one, then `$PATH` |
| outside any workspace, e.g. an external repo | the session's workspace, then `$PATH` |

The worktree list is read from the session's workspace only, with git's
repository variables (`GIT_DIR`, `GIT_WORK_TREE`, …) removed, and paths are
compared as the directories themselves (symlinks and, on a case-insensitive
filesystem, letter case don't matter). A listed path counts only while it is
still that worktree: its `.git` must point into the session's repository, so a
directory put where a deleted worktree was doesn't. When the list can't be read
or trusted (no git, the session's workspace isn't the top level of its
repository), the current directory's workspace counts as another workspace. A
`.cg.json` above the current directory that can't be read stops a command only
when the session's workspace doesn't declare its namespace (and always when it
is the session's workspace's or one of its worktrees').

A `CG_WORKSPACE` that is relative, names a directory that doesn't exist (a worktree removed since the
session started), one without a `.cg.json`, or one whose `.cg.json` isn't a
Consigliere workspace's is ignored, and the unknown-command hint says so. One
whose `.cg.json` exists but can't be read or decoded (a directory, a dangling
symlink, on Windows [a link to another network share](cg-subcommands.md#a-cgjson-that-cant-be-read),
an empty file, invalid JSON, `null`, a non-object, a field of the wrong
type) stops dispatch, naming the file, with no fallback to another workspace or
`$PATH`; only inside one of the session's worktrees does that worktree's own
`.cg.json` serve instead.

Because the first workspace that declares a namespace decides it, a cloned
repository's workspace can't answer a command in a namespace the session's
workspace declares, even inside the clone: a grant written for the session's
commands never reaches the clone's code. Two workspaces can't split one
namespace between them; within one workspace, extensions can (`pr merge` and
`pr watch`).

### What the binary is told

| Variable | Set to |
|---|---|
| `CG_COMMAND` | the declared command that matched, e.g. `live run`, or `live` for a bare-namespace entry |
| `CG_EXTENSION_WORKSPACE` | the workspace root that served the command |
| `CG_WORKSPACE` | passed through unchanged: the session's workspace, when set |
| `CG_SESSION_WORKTREE` | the session's worktree, only when the session's workspace serves the command for a directory outside it and its worktrees (see below) |

A program found through the `$PATH` fallback gets none of `CG_COMMAND`,
`CG_EXTENSION_WORKSPACE` and `CG_SESSION_WORKTREE`, even when the caller had
them set. Dispatch never reads these per-run variables.

### Writers: where to write

A binary that writes into the workspace (a list, a note) must not write into
an external repository the session happens to be in, nor, when the session's
workspace serves it for such a directory, into the main checkout. cg tells it
where:

1. `CG_SESSION_WORKTREE`, when set: the session's worktree. Dispatch takes it
   from the session's state file (`worktree`, recorded by `cg worktree create`
   or `cg session set-context --worktree`; the session ID comes from
   `CG_SESSION_ID`, else `CLAUDE_CODE_SESSION_ID`), and only while it is still
   one of the session repo's linked worktrees (`git worktree list` in the
   session's workspace lists it, and it isn't the main checkout; on Windows,
   [not across network shares](cg-subcommands.md#in-another-workspace)). Without such
   a record, a session started in a linked worktree gets that worktree (the
   session's workspace itself); one started in the main checkout gets none.
   That fallback (the linked-worktree test) needs git 2.31 or later (`rev-parse
   --path-format`); with an older git only a recorded worktree is passed on.
2. Else `CG_EXTENSION_WORKSPACE`, when the current directory is inside it.
3. Else, when `CG_EXTENSION_WORKSPACE` is set (the session's workspace served a
   command for an outside directory, with no worktree known), refuse, naming
   `cg worktree create` and `cg session set-context --worktree`.
4. Else (run directly, or through the `$PATH` fallback) the current work tree.

Inside the workspace or one of its worktrees, the current one serves the
command (rule 2): a session that works in a worktree should run its commands
from there.

## Extension skills

A skill an extension ships is **managed by cg**, like a hook: cg writes it,
updates it and removes it, and nobody is expected to edit it in place.

**Where it goes.** `.cg.json` `skills.targets` lists the agent tools skills are
installed for: `claude` (`.claude/skills/<name>/`) and `agents`
(`.agents/skills/<name>/`). Absent means `["claude"]`; `[]` installs no skills
(`cg extension list` shows them as not installed). An unknown target fails
install, update and `cg init`. Changing the targets takes effect on the next
`cg extension update`, which installs each skill under the targets now listed
and deletes its files under the ones no longer listed. cg never writes to the
user-scope directories (`~/.claude/skills/`, `~/.agents/skills/`); when one
holds a skill of the same name, install and update warn that the agent tool may
use that one instead, and `cg extension list` shows it.

**Customising.** A workspace customises a skill through `SKILL.local.md`, a file
next to `SKILL.md` that the workspace owns. Every skill's `SKILL.md` carries a
block telling the agent to read it (see `EXTENSIONS.md`); cg never writes or
deletes `SKILL.local.md`, or any other file in the skill's directory that the
extension doesn't ship. When cg stops installing a skill into a directory that
still holds such files, it names each one (and, for a target change, where the
skill now lives) and leaves it there.

**Edits to managed files.** The ledger records, for each managed file, the
content id of the version cg last wrote. On update:

- a file still as cg wrote it gets the new version (and mode);
- a file that already holds the new version is recorded, whatever happened before;
- a file you changed **and committed** is replaced by the extension's version,
  with one message: your change is in git history, and additions belong in
  `SKILL.local.md`;
- a file you changed and **didn't commit** (staged, unstaged or untracked; also
  one git ignores, flagged assume-unchanged or skip-worktree, or in a workspace
  with no commit or no git) stops the run before anything is written, naming
  each file: commit or discard the change, then run the command again.
  `cg extension remove` does the same.

`cg init --force` restoring an extension on a fresh clone (plain `cg init` stops
at an existing `.cg.json`) leaves an edited file as it is and says the next
`cg extension update` replaces it; it never stops because of one. The exception
is an edited file in the way of the restored layout (the skill now ships a file
where the edited file's directory is): the restore stops before writing and names
it; move it aside and run `cg init --force` again. A restore that stops removes
the trees it fetched for extensions it didn't apply, so running it again
re-installs them at their recorded commits.

**Refused before anything is applied:** a skill whose directory or files can't
be read (no `SKILL.md`, frontmatter without `name` equal to the directory name
or without a `description` of 1–1024 characters, a symbolic link anywhere in the skill (and, in the workspace, a managed skill
file that is itself a symbolic link, also on remove and `cg init --force`), an
`executables` entry naming no file, a shipped `SKILL.local.md`); a skill name
another installed extension ships for a target both install it for; a skill
named after a framework skill or slash command (`wrap`, `cg-sync`, `cg-init`,
`match-project`) for the `claude` target, unless the extension already ships it
there (then a warning, as for a command a later cg made a built-in, and
`cg init` only warns); a skill whose name starts with `cg-`, for the `claude`
target, from a source that may not use [reserved names](#reserved-names), unless
the version installed from the same source already ships it there (then a
warning, as when `cg init` restores it); a note or template inside a skill's directory; an
existing file cg has no record of that differs from the extension's (install
`--force` overwrites it); and a path that resolves, through a symbolic link,
outside the workspace. A skill moving from one extension to another in one
`cg extension update` is refused with the order of updates that applies it,
droppers first; a cycle of moves can't be applied by any order, and the message
names the ways out.

A skill whose `SKILL.md` lacks the local-file block, rewords it or uses a
version cg doesn't know installs with a warning naming the extension's
repository, at the first install and at an update that changes `SKILL.md`.

## `.cg.json` v1.2 additions

Additive and optional; absence = no extensions. Existing fields unchanged.

```jsonc
{
  // … existing type / version / indexes / v1.1 blocks …
  "skills": { "targets": ["claude"] },            // agent tools extension skills install for; absent = ["claude"]
  "registries": {                                 // v1.3: named registries (alias → source)
    "cg": "https://raw.githubusercontent.com/mnemcik/cg-extensions-registry/main/index.json"
  },
  "extensions": [
    {
      "name": "1password",
      "version": "0.1.0",
      "source": "registry",                       // "registry" | "direct"
      "registry": "cg",                           // alias resolved through (registry installs); absent for direct
      "repo": "https://github.com/mnemcik/cg-extensions",
      "path": "1password",                        // optional: subdir for a co-located extension; absent = repo root
      "commit": "51559d0…",                       // full commit installed; absent for entries recorded before the store
      "installed": "2026-06-14T10:00:00Z"
    }
  ]
}
```

## Per-workspace install ledger (`.cg/ext/<name>.json`)

Records exactly what `install` applied so `remove` is exact and `update` can
diff. Not user-edited.

The ledger and the `.cg.json` entries are committed in the workspace, so cg
checks them when it loads them, with the rules an install meets when it writes
them: an entry's name and the ledger's `name` match the extension name pattern
(`[a-z0-9-]+`) and the ledger's file name; section and gitignore ids and
command and launcher binaries match it too; hook `wrapper`s and `gitHooks`
are the paths an install writes (`.claude/hooks/<name>-<file>`,
`.cg/git-hooks/<hook>.d/<name>-<file>`); every other path the ledger records
(`notes`, `templates`, `files`, pending destinations, `indexRows` files, skill
files) is inside the workspace, both as written and as Windows resolves it.
A skill target this cg doesn't know is refused only by the skill operations,
as before. A ledger that fails a rule is refused whole, as an unreadable one
is, with the value and the fix (restore it from git, or correct or delete the
entry). An entry whose name fails is refused wherever cg would use it: no
ledger, clone or tree is read for it, `cg start` skips it with a warning, the
commands that stop on an unreadable ledger stop on it, and
`cg extension remove <name>` drops just the entry.

`cg migrate` leaves the notes an installed extension's ledger records alone, also
when a recorded name differs only in ways that don't count
([Install destinations](#install-destinations)). It stops before changing anything
when such a ledger can't be read or is refused, and names the file. It ignores a
file in `.cg/ext/` that belongs to no extension in `.cg.json`, and an entry whose
name isn't valid.

```jsonc
{
  "name": "1password",
  "version": "0.1.0",
  "claudeMdSections": ["credentials-1password"],
  "notes": ["notes/credentials-policy.md"],
  "hooks": [{ "event": "SessionStart", "wrapper": ".claude/hooks/1password-credentials-gate.sh" }],
  "templates": ["templates/credential-request.md"],
  "commands": [{ "command": "secret get", "binary": "cg-1password" }],
  // one entry per skill: its targets and every managed file (bases in "files")
  "skills": [{ "name": "github-digest", "targets": ["claude"], "files": [".claude/skills/github-digest/SKILL.md"] }],
  "indexRows": [{ "file": "notes/INDEX.md", "marker": "ext:1password:index" }],
  "gitHooks": [".cg/git-hooks/post-commit.d/1password-check.sh"],
  "gitignore": ["1password-cache"],
  // an extension that declares a launcher also gets:
  //   "launcher": [{ "binary": "cg-tmux", "args": ["launch"] }],
  // the git blob id of each copied file as cg last wrote it (see Files you change)
  "files": {
    "notes/credentials-policy.md": "3b18e512dba79e4c8300dd08aeb37f8e728b8dad",
    "templates/credential-request.md": "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391"
  }
  // "pending": [...] appears only while a file is pending
}
```

## Registry repo (`mnemcik/cg-extensions-registry`)

A standalone public repo, deliberately decoupled from `cg`'s release cadence.

```
index.json                       # the catalogue
schema/index.schema.json         # JSON Schema for index.json
schema/cg-extension.schema.json  # JSON Schema for cg-extension.json (manifest v1)
README.md                        # how to add an extension (PR the index)
```

`index.json`:

```json
{
  "$schema": "https://raw.githubusercontent.com/mnemcik/cg-extensions-registry/main/schema/index.schema.json",
  "version": 1,
  "extensions": [
    {
      "name": "1password",
      "description": "1Password as authoritative credential store",
      "repo": "https://github.com/mnemcik/cg-ext-1password",
      "latestVersion": "0.0.0",
      "manifestUrl": "https://raw.githubusercontent.com/mnemcik/cg-ext-1password/main/cg-extension.json"
    }
  ]
}
```

`cg extension install <registry>/<name>` resolves `<registry>` to a source (see
below), fetches that one `index.json`, finds the entry, and clones `repo`.

## Multiple registries, fully-qualified names

A workspace can consult more than one registry — e.g. the public catalogue plus
a private, org-internal one. Registries are **named** in `.cg.json` under
`registries` (a map of alias → source), and installs are **always fully
qualified**:

```jsonc
// .cg.json
"registries": {
  "cg":    "https://raw.githubusercontent.com/mnemcik/cg-extensions-registry/main/index.json",
  "work":  "git@github-work:acme/cg-extensions-registry.git"
}
```

```console
cg extension install cg/1password         # public catalogue
cg extension install work/team-backlog    # private catalogue
```

- **Fully-qualified, never bare.** The alias names exactly one registry, so the
  source is unambiguous. A bare name (`cg extension install 1password`) is a
  hard error. This is deliberate: resolving a bare name across an ordered list
  of registries (first-match-wins) is a **dependency-confusion / name-shadowing**
  vector — a registry earlier in the list could silently supply a different
  extension than intended. Fully-qualified names remove that class of bug and
  any precedence rules along with it.
- **Transport is auto-detected from the source.** A raw HTTPS URL (e.g. a
  `…/index.json`, or any `http(s)://` endpoint) is fetched anonymously. A git
  source (`git@…`, `ssh://…`, or a URL ending in `.git`) is **cloned** and its
  root `index.json` read — over git's own auth, so a **private** registry repo
  works over SSH (e.g. the 1Password SSH agent) exactly like private extension
  *content* does.
- **The built-in `cg` alias** always resolves to the public catalogue and is
  **immutable**: `CONSIGLIERE_EXTENSIONS_REGISTRY` overrides it (a test / fork
  hook), otherwise it is `DefaultRegistryURL` — it is **not** overridable via
  `.cg.json`, so a committed or tampered config can't silently repoint `cg/<name>`
  to another registry. It resolves even in a workspace whose `.cg.json` predates
  the `registries` map; `cg init` also seeds it for visibility. It is a *named*
  registry addressed as `cg/<name>` — not a nameless default that bare names fall
  through to.
- **Unknown alias** is a hard error listing the configured registries. The
  installed-extension record (`.cg.json` `extensions[]`) stores the registry
  alias so `update` / `remove` / re-install re-resolve the same source.

## Co-located extensions (monorepo)

Several extensions can share one git repo, each in its own subdirectory — the
Claude-marketplace shape — so a maintainer with a handful of first-party
extensions doesn't run a repo apiece. The single-repo layout is still fully
supported; co-location is purely additive (gap-analysis DEC-010).

A registry entry addresses a subdir with an optional `path`:

```json
{
  "name": "1password",
  "description": "1Password as authoritative credential store",
  "repo": "https://github.com/mnemcik/cg-extensions",
  "path": "1password",
  "latestVersion": "0.1.0",
  "manifestUrl": "https://raw.githubusercontent.com/mnemcik/cg-extensions/main/1password/cg-extension.json"
}
```

`path` absent ⇒ the manifest is at the repo root (the single-extension default).
For a direct install, the user supplies the subdir explicitly:

```console
cg extension install https://github.com/mnemcik/cg-extensions --path 1password
```

`--path` applies only to direct repo-url installs; a registry name carries its
own `path`. The subdir is validated (relative, no `..` escape) before use.

**Isolation.** Co-located extensions share the repo's mirror and, at the same
commit, one tree; each is read from `<tree>/<path>`. They still install, remove
and update independently, because each `.cg.json` entry records its own commit
and removing one never deletes a tree. The subdir is recorded in `.cg.json`
(`path`) so update and fresh-clone re-install know where each manifest lives.

**Versioning.** A single-repo extension's git tags are its releases, so `update`
moves to the latest tag (or the default branch when untagged). A whole-repo tag
can't map to a single co-located extension's version, so a subdir extension's
`update` instead tracks the repo's **default branch** and takes the version from
the manifest's own `version` field. Bump the manifest `version` in the subdir to
publish a new version of a co-located extension.

## Reuse of existing machinery

The extension system deliberately reuses what `cg sync` already ships, rather
than reinventing it:

- **Section insert/replace/remove** — `internal/manifest` already implements
  `ParseSections` / `ReplaceSection` / `AppendSection` against `cg:section`
  markers. M4 generalizes these to a parameterized marker namespace so the same
  code drives `ext:<name>:section`. The hash helper (`HashContent`) and note
  walker (`NotesFromFS`) carry over for copy + change-detection.
- **Hook wrapper + settings merge** — the `cg init` hook-wiring logic (additive
  `settings.json` merge, wrapper install) is the template for the `hooks`
  contribution point.
- **Anonymous GitHub discovery** — `internal/autoupdate`'s anonymous release
  discovery is the pattern for fetching `index.json` and resolving latest tags.

## Scope boundaries (v1)

Explicitly **out** for v1 (documented here so they aren't silently assumed):

- Cross-extension dependency resolution — manifest declares zero deps.
- Signing / verification of extensions — v1 trusts the user; the registry is
  curated by PR. Noted in `SECURITY.md`.
- `cg extension update --auto` background updates — design only, deferred.
- Marketplace web UI — the JSON registry is the catalogue.

## Open questions deferred to implementation

- How to prune store trees and mirrors no workspace uses any more. Trees are
  shared and `remove` keeps them, so the store only grows (each tree is small:
  a few hundred KB for the `cg-extensions` monorepo).
