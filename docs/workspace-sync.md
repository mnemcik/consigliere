# Workspace Content Sync

How a Consigliere workspace's **content** (the `CLAUDE.md` rules, framework
notes, and the skills, slash commands, hook wrappers and status line under
`.claude/`) is upgraded in place when the framework ships new or changed content —
without manual copy-paste, and without clobbering the user's own customizations.

> **Status:** foundation landed (manifest + ownership contract). The `cg sync`
> command and `/cg-sync` skill are in progress. This document is the contract
> they build against.

## Two kinds of "update" — don't confuse them

| Concern | Command | What it changes | Owner |
|---|---|---|---|
| Replace the `cg` **binary** with a newer release | `cg update` | the executable on `$PATH` | release pipeline |
| Reconcile a workspace's **content** with the framework | `cg sync` | `CLAUDE.md` sections, framework notes and framework `.claude/` files in the workspace | this subsystem |

They are sequential — self-update the binary, then sync the workspace — but
independent. The verbs are kept disjoint on purpose. Where it is safe, cg does the
second step [by itself](#the-automatic-update) after the first.

## Ownership contract: two zones

Every `CLAUDE.md` is split into framework-owned and user-owned zones, delimited
by HTML-comment sentinels:

- **`<!-- cg:section:start=ID -->` … `<!-- cg:section:end=ID -->`** — **framework-owned.**
  `cg sync` may rewrite these. Users should not edit them; an edit is *detected*
  (see drift, below) and surfaced — never silently kept or silently overwritten.
- **`<!-- user:section:start=ID -->` … `<!-- user:section:end=ID -->`** — **user-owned.**
  `cg sync` never reads or writes these. This is where your own rules, Purpose,
  area tags, and custom conventions live. **If you want to change framework
  behavior, put your override in a `user:section` — never edit a `cg:section`.**

Framework **notes** (`notes/<topic>.md` shipped by the framework) are
framework-owned too, but a whole file can't carry an in-band sentinel, so their
ownership is recorded in the manifest rather than in the file.

The same goes for the framework's **`.claude/` files**: the slash commands
(`.claude/commands/`), the skills (`.claude/skills/`), the hook wrappers
(`.claude/hooks/`) and `.claude/statusline.sh`. `cmd/init.go`'s
`frameworkClaudeFiles` is the single list; `cg init` installs it and `cg sync`
reconciles it. `.claude/settings.json` and `.claude/cg/session-gate.md` are
**user-owned** — written once by `cg init`, never by `cg sync`. Hooks an
extension installs are the extension's, not the framework's, and are not
tracked here either.

## The manifest

`cg init` writes `.cg/manifest.json` recording every framework-managed artifact
and a content hash of what `cg` last wrote, plus the framework version. It is
**durable, committed workspace state** (not gitignored): it must survive a
re-clone so `cg sync` can reconcile after the binary self-updates.

```json
{
  "schemaVersion": 1,
  "frameworkVersion": "1.2.0",
  "sections": {
    "session-start": { "hash": "<sha256-hex>" },
    "memory-policy": { "hash": "<sha256-hex>" }
  },
  "notes": {}
}
```

- **`sections`** — keyed by `cg:section` id. The hash is the SHA-256 of the
  section's *inner* content (the bytes between the start and end markers, with
  surrounding newlines trimmed).
- **`notes`** — keyed by workspace-relative note path (forward-slash), with the
  SHA-256 of the note's content. `cg init` copies every framework note shipped
  in the embed tree into the workspace's `notes/` directory and registers it
  here automatically, so each record always has a backing file. Empty today —
  the framework ships no notes yet; the load-on-demand work populates the embed
  tree and these records light up with no further `cg init` changes.
- **`files`** — keyed by workspace-relative path under `.claude/`, with the
  SHA-256 of the **whole** file. Unlike notes, frontmatter is included: a
  skill's `name:` and `description:` are framework content. `cg init` records a
  file only when what is on disk equals what it ships. Absent from manifests
  written before cg tracked these files — see *Adopting untracked files* below.
- **`schemaVersion`** — bumped only on an incompatible manifest format change.
  Adding `files` is not one: older binaries read the manifest fine, but one that
  rewrites it drops the `files` key. Nothing is lost by that: the next sync on a
  newer binary recovers the records the same way it adopts untracked files.

## How `cg sync` uses it

`cg sync` classifies every managed artifact by comparing three content hashes —
on disk, manifest-recorded (what `cg` last wrote), and framework (what this
binary ships). The hashes ignore line endings, so a CRLF checkout of a file cg
wrote (see [Line endings](#line-endings)) still counts as cg's:

- **up-to-date** — on-disk content already equals the framework's. Nothing to do.
- **updatable** — on-disk content equals what `cg` recorded and the framework has
  since changed it. The user never touched it, so it is safe to auto-update.
- **drifted** — on-disk content matches neither. The user edited a framework
  artifact: **never clobbered.** Reported for a manual / skill-driven decision.
  Also: an artifact the framework ships but the manifest never recorded, where
  a *different* file already sits on disk. cg cannot prove it wrote those bytes.
- **new** — a managed artifact the current framework adds, absent on disk or
  already byte-identical. Inserted, and recorded.
- **removed** — recorded but no longer shipped. Flagged (not deleted).
- **missing** — recorded but gone from disk. Flagged.

After an apply, every **up-to-date** artifact's record points at the framework
content too. That matters when a drift is resolved by taking the framework copy
by hand: the next framework change then reads as updatable, not as drift again.

Without flags, `cg sync` is a **dry run**: it prints a grouped report and writes
nothing. With **`--apply`** it writes the safe changes — updates *updatable*
sections in place (preserving sentinels), notes (whole-file, keeping any
workspace frontmatter) and `.claude/` files (whole-file, with the mode `cg init`
installs them with), inserts *new* ones, updates the manifest hashes for what it wrote, and bumps the recorded
framework version. Drifted, removed, and missing artifacts are never modified;
they are reported. Apply is idempotent. An older cg [never applies](#when-cg-is-older-than-the-workspace).

### When cg is older than the workspace

A workspace used on two machines can meet an older cg on one of them. To its
hashes, the newer content looks like content it may update, so `cg sync` compares
versions first: its own with the manifest's `frameworkVersion` (with `version` in
`.cg.json` when the manifest has none, or when the one there is higher).

| This cg is | `cg sync` | `cg sync --apply` |
|---|---|---|
| the same or newer | the report | applies |
| older | says so and lists nothing | refuses, and changes nothing |
| unknown | the report, with a note | asks for `--unreleased` |

- **Older:** update cg, then sync. No flag gets around it. `cg init --force`
  refuses too, since it would write the same older content, and so does `cg init`
  when only `.cg/manifest.json` is left of a workspace. So an older cg can't
  restore a cloned workspace's extensions until it is updated.
- **Unknown:** one of the two has no release version: `dev`, a pre-release, or a
  build from source, whose version is the last tag and what came after it
  (`v2.15.2-1-g7859ad4`). cg can't tell which is newer. If yours is, run
  `cg sync --apply --unreleased`. A released cg asks this only once: its sync
  records a release version again. A build from source asks every time.
  `cg init --force` doesn't ask, because `--force` is already such a flag, and
  neither does `cg init` in a folder with only the manifest left.

`cg sync --apply` only ever sets `version` in `.cg.json` to a release version, and
never replaces a higher release version. `cg init` records whatever version it has, `dev` included.
A cg from before this check has none, and still rewrites a newer workspace.

### The automatic update

After cg itself was updated, the next session start brings a workspace's content to
the new version by itself: `cg session pull-latest` starts a run in the background that
does what `cg sync --apply` does, as one commit on the landing branch. The session
start waits up to 5 seconds for it, then goes on. Someone who reads a shared
workspace's history finds the commits by their title, `chore: update cg's instructions to
v<version>`, and the trailer `Cg-Auto-Sync: v<version>`.

**What it changes:** the *updatable* and *new* artifacts, the manifest, `version` in
`.cg.json`, and cg's block in `.gitattributes` when that is missing or old. Nothing else:
parts you edited stay, and so do `.claude/settings.json` and `.gitignore`. The commit is
made from git's objects, without a worktree or a branch, and is signed when git signs
commits. It lands as the workspace lands, locally or by a push.

**What you see:** one line at the first session start whose main checkout has the commit,
with how many parts you edited and how many hooks aren't wired. Claude also gets the
commit, and the sections of `CLAUDE.md` that changed, to compare once with your own rules.

**It only offers the update** (Claude is asked to propose `/cg-sync`) when:

- it is another major version;
- the workspace lands through pull requests, by the `.cg.json` on its landing branch;
- the workspace isn't in git, or its landing branch has no commit;
- the manifest, `.cg.json` or a file cg manages is on disk but not on the landing
  branch, for example because git ignores `.claude/`.

In the first three cases it also offers the update when it can't compare the files, such as a
`CLAUDE.md` that can't be read, because it can't tell then that nothing is pending.

**It changes nothing, says why once and tries again at each session start** when:

- the landing branch has commits that `origin` doesn't have;
- a file it would change has changes that aren't committed, or a file git doesn't track is
  where a new one goes, in the main checkout or in another one of the landing branch;
- a file it would change is, or is below, a symbolic link or a submodule;
- on Windows, any file that cg ships is a link to another machine, also one you put there
  yourself: session start doesn't follow it, because a lookup there can take long (`cg sync`
  does);
- git stores a file it reads in another form (the attributes `filter` or
  `working-tree-encoding`);
- cg can't tell where the main checkout is, as in a submodule or with a separate git folder;
- signing, `origin` or the landing fails.

With an older cg it says so at each start, and changes nothing. It does nothing when cg has no
release version, when nothing but the version number differs, and in a bare repository. It also
does nothing while the landing branch's `.cg.json` has another `worktree.landingStrategy` or
`worktree.landingBranch` than the main checkout's: the update comes once that has the new settings.

Of the files that a sync compares or changes, cg reads no device, no pipe and nothing over
16 MiB, here and in `cg sync`. A note, skill or hook that is one counts as edited. The sync fails when `.cg.json`, the manifest,
`CLAUDE.md` or `.gitattributes` is one, and `cg sync` also when `.claude/settings.json` is
one or `.gitignore` is too big.

**To switch it off** for everyone who shares the workspace, set this in `.cg.json`. Any value
other than `true` switches it off.

```json
"sync": { "auto": false }
```

On one machine, set `CONSIGLIERE_NO_AUTO_SYNC=1`. `cg sync` and `/cg-sync` work as before.
A cg up to 2.16.1 doesn't know the setting, and drops it when it saves `.cg.json`, as some
`cg extension` commands do. In a shared workspace a colleague's older cg can so switch the
update on again; the variable isn't affected.

**To take an update back,** run `git revert <commit>` first, then switch the update off, or the
next session start makes it again. Both touch `.cg.json`, hence the order.

**When it takes effect.** A session reads `CLAUDE.md` and loads skills and hooks when it
starts, so the session that brings the update can still have the old ones. If the run goes on
after the wait and a section changes, Claude is told to read `CLAUDE.md` again.

### Adopting untracked files

A workspace initialised before cg tracked `.claude/` files has none of them in
its manifest. The first `cg sync --apply` sorts each one by what is on disk:

| On disk | Status | Apply |
|---|---|---|
| absent | new | installs it and records it (how a skill that shipped after `cg init` arrives) |
| identical to what the binary ships | new | records it; the bytes do not change |
| identical to a version an earlier cg release shipped | updatable | updates it to the current version |
| anything else | drifted | leaves it alone and unrecorded; resolve it by hand |

The middle case is what makes this work for an old workspace: its files are
mostly older shipped versions, unedited. cg knows them from
`cmd/claude_file_history_gen.go`, the SHA-256 of every version of every
`.claude/` file in every release, generated from the git tags by
`go generate ./cmd`. `TestClaudeFileHistoryCoversEmbed` fails if a file changes
without regenerating it.

A workspace that declined the Claude Code integration at `cg init` (the
wizard's slash-command question) has none of the files and no records. `cg
sync` reads that as "not wanted" and does not install them. It counts as opted
in once a file is recorded, or once one of the files on disk is a version cg
shipped. A file of your own at one of these paths, such as a `statusline.sh` you
wrote, does not opt you in to the rest.

### Hooks need wiring

A hook wrapper only runs if `.claude/settings.json` calls
it, and `settings.json` is yours, so `cg sync` never edits it. A hook that a
later cg release adds is installed by sync but does nothing until you add it to
`settings.json`. A hook cg stops shipping is reported as `removed`, and
`settings.json` keeps calling it until you take it out. Skills and slash
commands need no wiring: Claude Code picks them up from their directories.
`cg sync` (the dry run and `--apply`) names each framework hook wrapper that no
command in `settings.json` calls, on every run while it stays unwired, also when
that is deliberate.

The repo-gate (`.claude/hooks/repo-gate.sh`, see
[Repositories outside a workspace](cg-subcommands.md#repositories-outside-a-workspace))
came after many workspaces were set up. To wire it, add this group to the
`PreToolUse` array of `.claude/settings.json`, next to the `Bash` entry:

```json
{
  "matcher": "Write|Edit|NotebookEdit",
  "hooks": [
    { "type": "command", "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/repo-gate.sh", "timeout": 5 }
  ]
}
```

Its Bash half and the push-policy gate's coverage of `cg worktree land` run in
the existing `external-repo-push-policy.sh` entry and need no wiring.

### Line endings

Git for Windows checks text files out with CRLF line endings by default
(`core.autocrlf`). cg handles that in two ways:

- **Content comparisons ignore line endings.** A CRLF copy of an unedited file
  is still recognised as cg's. When `cg sync --apply` updates a section of a
  CRLF `CLAUDE.md`, the file stays CRLF.
- **Shell scripts are checked out with LF**, because a script with CRLF line
  endings doesn't run. `cg init` and `cg sync --apply` keep this block in the
  workspace's `.gitattributes`. Lines outside it are yours, and your other files
  keep whatever line endings your git gives them.

  ```gitattributes
  # cg:gitattributes:start
  # Managed by cg: shell scripts need LF line endings to run, on every OS.
  *.sh text eol=lf
  .cg/git-hooks/** text=auto eol=lf
  # cg:gitattributes:end
  ```

  The git-hooks line uses `text=auto`, so a binary hook there is left alone.

  A checkout made before the block existed keeps its CRLF scripts until git
  checks them out again, so `cg sync --apply` also converts tracked scripts it
  finds with CRLF (the dry run lists them). Only the line endings change. A
  script whose content is otherwise the committed one is re-added, because git
  goes on reporting it as modified otherwise. A script that was committed with
  CRLF is staged with LF, as `git add --renormalize` would. A script you have
  edited is left unstaged. Commit the `.gitattributes` change so other checkouts get it.
  An extension installed before cg 1.27 that has not been updated since
  approves its git hooks from its old CRLF clone, so after the conversion
  `cg sync` and every session start warn that those hooks will not run.
  `cg extension update <name>` moves it to the store and approves them again.
  In `.gitattributes` a later matching line wins, so a line of yours below the
  block that sets other line endings for scripts overrides it.

### Machine-local settings

`cg sync` adds `.cg.local.json` to the workspace's `.gitignore` when no line
there names it already (`.cg.local.json` or `/.cg.local.json`): the file holds
one person's settings on one machine and is never committed. `cg init` adds the
line to new workspaces; the dry run lists it for older ones and `--apply` adds
it. A `.gitignore` that is a symbolic link, isn't a regular file, or that cg may
not write, is left alone, with a warning to add the line by hand. See [Machine-local settings](cg-subcommands.md#machine-local-settings-cglocaljson).

The optional `/cg-sync` Claude skill reads the report plus the user's
`user:section` rules to flag *semantic* contradictions (a new framework rule
that conflicts with a user rule) for a decision — the part hashing can't do.

Drift handling is hash-classification + leave-and-report to start; a
stored-baseline 3-way merge is a possible later upgrade. Both use this same
manifest + ownership contract, so the upgrade is non-breaking.
