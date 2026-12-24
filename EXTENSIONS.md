# Authoring a Consigliere extension

This guide shows how to write an extension for the `cg` framework. It is the
tutorial; the authoritative spec is [`docs/extensions.md`](docs/extensions.md).

An **extension** is an independent git repo that adds workspace- or
domain-specific behaviour to a Consigliere workspace — credential rules, backlog
standards, a digest workflow, a drafting persona — without forking the framework
or hand-editing `CLAUDE.md`. The framework ships the mechanism; your extension
ships the content.

## TL;DR

1. Create a repo with a `cg-extension.json` at its root.
2. Put your contribution payloads in `fragments/`, `notes/`, `hooks/`,
   `templates/`, and/or `bin/`.
3. Tag a release (`v0.1.0`).
4. Install it: `cg extension install https://github.com/you/cg-ext-foo`.
5. (Optional) PR your entry into `mnemcik/cg-extensions-registry` so users can
   `cg extension install cg/foo` by fully-qualified name (the public catalogue is
   the built-in `cg` registry; private registries get their own alias).

## Repository layout

```
cg-extension.json          # manifest (required, repo root)
fragments/                 # CLAUDE.md section bodies (claude-md-sections)
  <id>.md
notes/                     # notes copied into the workspace (notes)
  <file>.md
hooks/                     # bash hook wrappers (hooks)
  <file>.sh
templates/                 # templates copied into the workspace (templates)
  <path>
bin/                       # binaries serving your commands (commands)
  <binary>
README.md
LICENSE
```

You only need the directories your manifest actually references.

## The manifest

`cg-extension.json` (manifest **schema** version 2):

```json
{
  "manifest": 2,
  "name": "foo",
  "version": "0.1.0",
  "description": "One-line summary shown in cg extension list and the registry",
  "contributes": {
    "claude-md-sections": [
      { "id": "foo-rules", "path": "fragments/foo-rules.md" }
    ],
    "notes": [
      { "src": "notes/foo-workflow.md", "dest": "notes/foo-workflow.md" }
    ],
    "hooks": [
      { "event": "SessionStart", "wrapper": "hooks/foo-gate.sh", "command": "cg-foo gate" }
    ],
    "commands": [
      { "command": "foo", "binary": "cg-foo" },
      { "command": "foo sync", "binary": "cg-foo" }
    ],
    "templates": [
      { "src": "templates/foo.md", "dest": "templates/foo.md" }
    ]
  }
}
```

### Rules for `name`

`name` is load-bearing — it's the install name, the `.cg.json` key, the clone
directory and the `ext:<name>:section` marker namespace. It needn't match your
commands or binaries. It must be lowercase `[a-z0-9-]+` and unique in the registry. Pick it once;
changing it later is a breaking change for installed users.

The name `cg`, and names that start with `cg-`, are for cg's own extensions: cg
refuses them from any repository but its own, and from a fork of it too, so a
fork has to rename its copies. A skill whose name starts with `cg-` is refused
in the same way. A folder on your own machine is allowed, so a local test
doesn't show the refusal. Your commands and binaries may start with `cg-`
([details](docs/extensions.md#reserved-names)).

cg renames an installed extension only when it is one of cg's own that gets its
`cg-` name ([details](docs/extensions.md#cgs-own-extensions-get-a-cg--name)).
When yours changes its name, `cg extension update` stops for your users until they
remove the old one and install the new one.

### Every contribution key is optional

Declare only what your extension actually provides. A pure-rules extension might
only set `claude-md-sections` and `notes`; a tool extension might only set
`commands`.

A manifest that declares `commands` or `skills`, or sets `matcher` or `if` on a
hook, needs `"manifest": 2`. One without them may stay on `"manifest": 1`. The old
`subcommands` key is no longer read: move to `commands` and `"manifest": 2`
(cg 2.0 and later).

If the extension needs a cg release newer than its `manifest` version implies,
say so with `"requires": { "cg": "2.1" }`: cg 2.0 and later then refuse to
install it, or run its commands, on an older cg, and tell the user to update
([details](docs/extensions.md#requiring-a-cg-version)).

## Contribution points

### `claude-md-sections` — add rules to CLAUDE.md

Each `{ id, path }` inserts the body of `path` into the user's `CLAUDE.md`,
wrapped in extension-owned sentinels:

```
<!-- ext:foo:section:start=foo-rules -->
…contents of fragments/foo-rules.md…
<!-- ext:foo:section:end=foo-rules -->
```

This namespace is separate from the framework's `cg:section` and the user's
`user:section` blocks, so `cg sync` never touches your section and you can never
clobber a framework rule. On `cg extension update` the body is replaced in
place; on `remove` the whole block is deleted.

**Keep fragments small and pointer-style.** The always-loaded `CLAUDE.md` costs
tokens on every session. Put the trigger + one-line headline in the fragment and
the detail in a note (see below) — the same load-on-demand discipline the
framework uses.

### `notes` — ship reference material

Each `{ src, dest }` copies a file from your repo into the workspace. By
convention `dest` lives under `notes/`. If the workspace has a `notes/INDEX.md`,
`cg` adds a pointer row inside an `ext:foo`-marked region so `remove` is exact.
`dest` can't be in `.claude/hooks/`, `.cg/` or `.git/`, or be
`.claude/settings.json`, `.claude/settings.local.json`, `.cg.json` or a file
another installed extension has. The `.claude/` and `.git/` places are refused
in every subfolder too.

### `hooks` — wire Claude Code hooks

Each `{ event, wrapper, command }` installs your bash `wrapper` into
`.claude/hooks/` as `<name>-<file>` and registers it for `event` (e.g. `SessionStart`,
`UserPromptSubmit`) in `.claude/settings.json`. The registration is an additive
merge — existing hooks and user customizations survive. Your wrapper should
`exec` one of your binaries and degrade to a no-op when the binary is
missing, matching framework hook style:

```bash
#!/usr/bin/env bash
command -v cg-foo >/dev/null 2>&1 || exit 0
exec cg-foo gate "$@"
```

To run a hook only for some tool calls, add Claude Code's `matcher` and `if`
to the entry (needs `"manifest": 2`). cg writes them into `settings.json` as
they are; see the [hooks reference](https://code.claude.com/docs/en/hooks) for
what they match. `if` holds one permission rule and works only on the tool
events (`PreToolUse`, `PostToolUse`, `PostToolUseFailure`, `PermissionRequest`,
`PermissionDenied`, `PreSkillShellCommand`). For two rules, list two entries
with the same wrapper; it is installed once:

```json
"hooks": [
  { "event": "PreToolUse",   "matcher": "Bash", "if": "Bash(gh pr *)",
    "wrapper": "hooks/pr-guard.sh", "command": "cg-pr guard" },
  { "event": "PreToolUse",   "matcher": "Bash", "if": "Bash(gh api *)",
    "wrapper": "hooks/pr-guard.sh", "command": "cg-pr guard" },
  { "event": "SessionStart", "matcher": "compact|clear",
    "wrapper": "hooks/pr-reminder.sh", "command": "cg-pr remind" }
]
```

cg refuses two entries that are the same in event, matcher, `if` and wrapper,
and two different wrappers with the same file name. It writes no other handler
field, such as `timeout`.

### `commands` — ship `cg foo …` commands

Each `{ command, binary }` declares that `cg <command> …` runs your
`bin/<binary>`. A command is one or more lowercase words (`[a-z0-9][a-z0-9-]*`:
a letter or digit first) separated by single spaces; the first word is its
namespace. Your binary
receives every argument after the namespace word, so `cg foo sync --dry-run`
runs `bin/cg-foo sync --dry-run`, and `CG_COMMAND` in its environment says which
declared command cg matched (`foo sync`). One binary may serve several
commands.

Your binary is also told which workspace served it, `CG_EXTENSION_WORKSPACE`,
and gets the session's `CG_WORKSPACE` unchanged. Use them rather than the
current directory: in a session started with `cg`, your command also runs from
other directories, such as an external repository the session works in. See
[Which workspace serves](docs/extensions.md#which-workspace-serves). A command
that writes into the workspace follows the order in
[Writers: where to write](docs/extensions.md#writers-where-to-write), starting
with `CG_SESSION_WORKTREE`.

Declare every command your binary handles, not just the namespace: agents grant
permissions by the typed command (`Bash(cg foo sync *)`), and cg only runs a
command some extension declares. Declare the bare namespace (`foo`) too if
`cg foo`, `cg foo --help` or `cg foo --flag sync` should reach your binary:
matching stops at the first argument that starts with `-`.

Pick names by the rule in
[`docs/extensions.md`](docs/extensions.md#naming): a subject namespace is
vendor-neutral and may be shared with other extensions (`cg pr merge` from one,
`cg pr watch` from another); vendor-specific commands use the vendor's namespace
(`cg coderabbit approve`).

cg owns the command tree. Install refuses your extension, before changing
anything, if another installed extension declares the same command or one nested
with it (`pr` against `pr merge`), or if your namespace is a built-in `cg`
command (`start`, `extension`, `help`, …): built-ins always take precedence, so
you cannot shadow the framework. If a later `cg` adds a built-in in a namespace
you already use, your installed commands stay installed through updates, with a
warning (they can't run while the built-in exists), but you can't add new ones
there: move them to another namespace.

Build your binary for the platforms you support and commit it to `bin/`, or ship
it via your release assets (a future manifest version may fetch release
binaries; the current one expects `bin/`).

### `launcher` — wrap how the AI session starts

One `{ binary, args? }` entry makes `cg start` (and bare `cg` in a workspace) run
`bin/<binary> <args…> -- <agent…>` instead of the agent from `session.agent`.
Your binary receives the agent command after `--` and should `exec` it, for
example inside tmux. Only one installed extension per workspace may contribute a
launcher; with two, `cg start` refuses and names them. cg runs the binary only
when your manifest declares it (not just the workspace's ledger). Not supported
on Windows yet ([#239](https://github.com/mnemcik/consigliere/issues/239)).
Workspaces that installed your extension with an older cg get the launcher after
upgrading cg and running `cg extension update <name>`, which also moves your
extension to its latest version.

### `templates` — ship workspace files

Each `{ src, dest }` copies a file to any workspace path, conventionally under
`templates/`. Same copy semantics and limits on `dest` as notes, without the INDEX pointer: the copy
is the workspace's once installed. Don't ship a skill this way; use `skills`.

### `skills` — ship agent skills (manifest v2)

Each `{ src, executables? }` ships the directory `src`, which holds `SKILL.md` in
the [Agent Skills](https://agentskills.io/specification) format, as a skill named
after the directory (1–64 characters of `[a-z0-9-]`, no leading, trailing or
double hyphen). Every file below `src` is installed; list the ones that must be
executable, relative to `src`, in `executables`.

```json
"manifest": 2,
"contributes": {
  "skills": [{ "src": "skills/github-digest", "executables": ["gh-repo-watch.py"] }]
}
```

cg manages the installed copy: it replaces it on every update, and a workspace
customises a skill only through `SKILL.local.md` beside your `SKILL.md`. So
**every skill's `SKILL.md` carries this block, word for word, near its top**
(cg warns at install when it is missing or reworded, naming your repository):

```markdown
<!-- cg:skill-local:start=v1 -->
If a file named `SKILL.local.md` exists in this skill's directory, read it as well: its rules add to this skill's,
and replace them where the two conflict.
<!-- cg:skill-local:end=v1 -->
```

Start from the template
[`docs/templates/extension-skill/SKILL.md`](docs/templates/extension-skill/SKILL.md):
copy the folder, then rename the folder and the frontmatter `name` together (they
must match). Also:

- Refer to your skill's own files relative to the skill directory
  (`${CLAUDE_SKILL_DIR}` in Claude Code), never by a workspace path: the skill
  may be installed under `.claude/skills/` or `.agents/skills/`.
- Don't ship `SKILL.local.md` or symbolic links; cg refuses both.
- Reviewers: check `allowed-tools` in the frontmatter, which in Claude Code lets
  the agent run those tools without asking.
- There is no separate pre-publish check: `cg extension install <path>` on a
  local checkout runs every check cg makes.

## Versioning

Use semver for `version`. For a single-repo extension, `cg extension update`
pulls the latest tag (or the default branch if you publish no tags) and re-applies
contributions. Treat a `name` change, a removed contribution, or a renamed
section `id` as a major bump. cg's own extensions getting their `cg-` names is not
one: `cg extension update` carries that over.

(Co-located extensions version differently — see below.)

## Co-locating extensions in one repo (monorepo)

You can keep several extensions in one repo, each in its own subdirectory,
instead of a repo apiece — handy when you maintain a few related extensions:

```text
cg-extensions/
  1password/
    cg-extension.json
    fragments/ notes/ …
  team-backlog/
    cg-extension.json
    notes/ …
```

Each subdir is a complete extension (its own `cg-extension.json` + payloads).
Install one directly with `--path`:

```console
cg extension install https://github.com/you/cg-extensions --path 1password
```

To make it installable by name, give its registry entry a `path` pointing at the
subdir (and a `manifestUrl` that includes the subdir):

```json
{
  "name": "1password",
  "description": "…",
  "repo": "https://github.com/you/cg-extensions",
  "path": "1password",
  "latestVersion": "0.1.0",
  "manifestUrl": "https://raw.githubusercontent.com/you/cg-extensions/main/1password/cg-extension.json"
}
```

Co-located extensions install, update, and remove independently of each other.
One caveat on **versioning**: a single-repo extension is updated to its latest
git tag, but a whole-repo tag can't identify one co-located extension's version,
so a subdir extension is updated by tracking the repo's default branch and
reading the manifest's own `version`. **Bump the `version` in the subdir's
`cg-extension.json`** to publish a new version of a co-located extension; don't
rely on a repo-wide tag.

## Publishing to the registry

Direct install works without the registry (root or subdir):

```
cg extension install https://github.com/you/cg-ext-foo
cg extension install https://github.com/you/cg-extensions --path foo
```

To let users install by fully-qualified name (`cg extension install cg/foo`),
open a PR against
[`mnemcik/cg-extensions-registry`](https://github.com/mnemcik/cg-extensions-registry)
adding your entry to `index.json`. (For a private/internal registry, host your
own `index.json` repo and have users add it to `.cg.json` `registries` under
their own alias — installs are always `<alias>/<name>`.)

```json
{
  "name": "foo",
  "description": "…",
  "repo": "https://github.com/you/cg-ext-foo",
  "latestVersion": "0.1.0",
  "manifestUrl": "https://raw.githubusercontent.com/you/cg-ext-foo/main/cg-extension.json"
}
```

The registry is curated by PR. v1 does **not** sign or verify extensions —
installing an extension runs its contributions against your workspace, so only
install extensions you trust.

## Testing locally

Point `cg extension install` at a local clone (a `file://` URL or a path) and
verify each contribution applied, then `cg extension remove foo` and confirm the
workspace is clean. To test over a copy installed from its published address, add
`--switch-source`: cg doesn't replace an extension with one from another source
unasked. The framework ships an end-to-end fixture extension you can
use as a reference for the expected layout.
