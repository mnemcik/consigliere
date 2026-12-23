---
title: "Analysis — reserved names for cg's own extensions"
created: 2026-12-24
item: "https://github.com/mnemcik/consigliere/issues/440"
depth: full
change_size: L
verdict: needs clarification
---

# Analysis — reserved names for cg's own extensions (#440)

Written against `main` at `1d954cc` (after v2.8.0), cg-extensions `c9daada` and cg-extensions-registry `cb64473`.
"Run" means tried with a cg built from that commit, in a throwaway workspace on macOS.

## Question

cg's own extensions have plain names such as `tmux` and `shopping`. Nothing marks those names as cg's, so another
extension can use the same name, cg has no rule to refuse it by, and a user can't tell whose extension it is.

*Whether* is settled: the owner decided that cg claims a prefix, enforces it, refuses extensions that might conflict,
and renames the existing extensions
(https://github.com/mnemcik/consigliere/issues/423#issuecomment-7941501364). This analysis is about *how*.

## Current state

**Two kinds of name.** They matter for the whole design:

| Name | Example | Where it is used |
|---|---|---|
| Catalogue name | `tmux` in `cg extension install cg/tmux` | only to find the entry in the registry `cg` |
| Installed name | the `name` in the extension's manifest | everywhere in a workspace |

The first already has a namespace, the `cg/` in front of it. The second has none, and it is the one that can clash. cg
doesn't require the two to be equal: a catalogue entry `demo` whose manifest says `cg-demo` installs as `cg-demo` (run).

**Where the installed name ends up:** the entry in `.cg.json`, the ledger `.cg/ext/<name>.json`, the hook files
`.claude/hooks/<name>-<file>` and `.cg/git-hooks/<hook>.d/<name>-<file>`, and the markers around the extension's text
in `CLAUDE.md`, `.gitignore` and the notes index. Commands (`cg shop`), skills, notes and templates have names and paths
of their own, which don't contain it.

**What is checked today:**

- A name has to match `[a-z0-9-]+` (`internal/extension/manifest.go:51`). No name is reserved.
- Two *installed* extensions can't share a command, a skill, a hook file, a note or a template. The second install is
  refused, naming both (`cmd/extension_commands.go`, `cmd/extension_skills.go`, `cmd/extension_hooks.go`).
- cg doesn't compare sources when a name is already installed. Installing an extension with the same name from another
  repository replaces the first one (run). `docs/extensions.md:1106` leaves this case open.
- The registry takes entries from anyone, by pull request. So `cg/<name>` says that an extension is in cg's catalogue,
  not that it is cg's own.

**What a rename does today** (run): if an extension's manifest gets a new name, `cg extension update` stops with
`names "cg-demo", but .cg.json records "demo"` (`cmd/extension.go:632`). It updates nothing, the other extensions
included. What is installed keeps working. If the folder in the repository is renamed too, cg doesn't find the manifest
at all, because `.cg.json` records the folder.

So the rename needs a cg release first.

**What refers to an extension's own name.** All 14 extensions in cg-extensions are cg's own and are in the registry.
Their code mostly uses command names. These places use the installed name:

- `gh-account-resolver`: its text in `CLAUDE.md` and its tests name its hook file, and its `gh` link points at that file.
- The notes that `1password`, `obsidian` and `spec-driven` copy into the workspace, for example in an update command.
- The READMEs.

cg-extensions' CI requires a manifest's name to equal its folder.

**Recon checked:** cg's extension code and docs; the manifests, scripts and CI of cg-extensions; the registry's index,
schemas and README; the specs of #414 and #415. The plugin marketplace doesn't use extension names. No external tool
was looked for: this is cg's own naming rule. Not checked: extensions outside the registry that already use a `cg-`
name (there is no list of them), and Windows (nothing was run there).

## Related issues

**Searched 2026-12-23** in consigliere, cg-extensions, cg-extensions-registry and claude-marketplace: the titles of all
issues, open and closed (180, 71, 2 and 92); the text and comments of all of them for *reserved, prefix, namespace,
extension name, rename, cg extension install/update/remove, first-party, official, clash, collide*; and the links from
#440, #423 and #415. Trackers not visible here: not searched.

| Issue | In common | What happens to it |
|---|---|---|
| [#414](https://github.com/mnemcik/consigliere/issues/414) (open; spec waits for agreement) | The same install checks. Its handling of renamed *files* is close to what renamed *extensions* need. | Stays its own item and goes first. The new checks go beside its checks and follow its rule: what is already installed keeps working. |
| [#415](https://github.com/mnemcik/consigliere/issues/415) (closed) | Refuses two extensions with one hook file. | Its outcome stands. The prefix makes such a clash with one of cg's extensions impossible instead of only refused. |
| [#367](https://github.com/mnemcik/consigliere/pull/367) (open pull request, on hold; for [#343](https://github.com/mnemcik/consigliere/issues/343)) | A breaking change. Merged first, it makes this release a major one. | Stays its own item, and also waits until the cg release of this item is out (decision 8). |
| [#201](https://github.com/mnemcik/consigliere/issues/201) (open) | Nothing tells a user that an extension has an update, so nothing tells them about the rename. | Stays its own item. The rename doesn't wait for it: the old names keep working. |
| [#236](https://github.com/mnemcik/consigliere/issues/236), [#373](https://github.com/mnemcik/consigliere/issues/373) (open) | One extension will name another. | Stay their own items. They use installed names, so `cg-reminders`. |
| [#295](https://github.com/mnemcik/consigliere/issues/295) (open) | Moving the repositories to an organisation changes the address that cg accepts as its own. | Stays its own item. cg can hold several addresses as its own and treats them as one source, so the move breaks nothing, as long as a cg that knows the new address is out first. |
| [#266](https://github.com/mnemcik/consigliere/issues/266), [cg-extensions#45](https://github.com/mnemcik/cg-extensions/issues/45), [cg-extensions#46](https://github.com/mnemcik/cg-extensions/issues/46) (open) | Planned new extensions of cg. | Stay their own items. They start with the prefix, for example `cg-pr-workflow`. |
| [cg-extensions#112](https://github.com/mnemcik/cg-extensions/issues/112) (open) | Where an extension's text sits in `CLAUDE.md`. | Stays its own item. A rename leaves the text where it is, so it doesn't make this worse. |
| [cg-extensions#33](https://github.com/mnemcik/cg-extensions/issues/33), [#73](https://github.com/mnemcik/cg-extensions/issues/73), [#114](https://github.com/mnemcik/cg-extensions/issues/114) (open) | The registry's copy of each version, which the rename changes for all 14. | Stay their own items. The rename brings all 14 entries up to date once. |
| [cg-extensions-registry#40](https://github.com/mnemcik/cg-extensions-registry/issues/40), [cg-extensions#77](https://github.com/mnemcik/cg-extensions/issues/77) (open) | Where the name rule is checked outside cg. | Stay their own items. Until #40 is done, the registry's rule is checked in review. |
| [claude-marketplace#45](https://github.com/mnemcik/claude-marketplace/issues/45) (open) | A catalogue name that moves to another owner. | Stays its own item. If the catalogue's `tmux` pointed to someone else's plain `tmux`, cg wouldn't notice on a first install, so that stays with the registry's review. |

**Looked at, left out:** #321, #446, #449, #452 (the same files, other faults); #433 and #437 (they rename the user's
projects and areas, not extensions); #281 (unused copies in the store); #309 (which workspaces cg trusts).

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes | No name is reserved; the same name from another source replaces the first (run) |
| Is the expected behaviour right? | Yes | The owner's direction, above |
| Is it still current? | Yes | Checked at `1d954cc`; #415 covers only hook files |
| Is it the right problem? | Yes, for the installed name. The catalogue name already has a namespace. | "Two kinds of name", above |

**Verdict:** valid.

## Options

### Recommended — `cg-` belongs to cg, and `cg extension update` does the rename

1. **The rule.** The names `cg` and `cg-…` belong to cg. cg accepts an extension with such a name only from cg's own
   repository, whose addresses are built into cg. It also accepts one from a folder on the user's own machine (a path or
   `file://`), because that is how extensions are developed and tested. Install, update and `cg init` check it in the
   step all three already share (`checkDestinations`). Skill names starting with `cg-` are reserved too, since cg's own
   `/cg-init` and `/cg-sync` use them. They are handled as the names of cg's own skills are today: a new one is
   refused, one that is already installed gives a warning. As today, this is
   about skills installed for Claude Code.
2. **One source per name.** An installed name isn't taken over silently by another repository. cg refuses, unless the
   user asks for the switch with a new option, `--switch-source`. With it, the switch works as today and keeps the
   user's edits. This protects every extension, not only cg's.
3. **The new names.** Every installed name gets `cg-` in front: `cg-tmux`, `cg-shopping`, `cg-1password`. What people
   type stays: `cg extension install cg/tmux`, `cg shop`, `/github-digest`. The folders in cg-extensions stay too, since
   `.cg.json` records them.
4. **The migration.** When an installed extension comes from a source that may use the prefix (cg's repository or a
   local folder), and the manifest in the same place now says `cg-` plus the installed name, `cg extension update`
   moves it to the new name. No separate command and no new manifest field are needed. Notes and templates stay where they are, with the user's edits, and the text in `CLAUDE.md` keeps its place.
   Until someone updates, the old name keeps working. Any other change of name is refused, as today.

Order: #414, then the two parts in cg (the rule, the rename), a cg release, then the 14 extensions together and the
registry. The cg release has to come before #367, a breaking change, is merged, or it becomes a major one (decision 8). The
renamed manifests are version 2 and state that cg version in `requires.cg`, so every older cg refuses to
install them instead of adding a second copy.

- **Trade-off:** a one-time change in every workspace, visible in git: renamed hook files and markers, and new text in
  the few notes that contain the name. Someone who edited one of those notes has to settle the difference with
  `cg extension resolve`.
- **Wrong choice when:** extensions from others already use `cg-` names widely. None in the registry does.
- **Rabbit holes:**
  - An older cg can't follow the rename. Its update stops with the unclear message above until cg is updated. cg
    installed with `install.sh` updates itself within about a day of use, but only to a minor release (decision 8).
    Homebrew users update by hand.
  - A session that is open during the update still points at the old hook files until it is restarted. For
    `gh-account-resolver` that means `gh` runs without choosing the account. The update has to say so.
  - Repository addresses have several spellings (https, ssh, with or without `.git`). They have to compare as one. An
    ssh host alias from the user's own configuration can't be recognised as cg's.

### Alternative — the same rule, with the old folders kept as a bridge (runner-up)

- **What:** the renamed extensions get new folders. Each old folder keeps its last version and points to the new one.
- **Trade-off:** an older cg's update keeps working instead of stopping. In exchange, 14 frozen copies have to stay in
  the repository, and someone has to decide when they go.
- **Wrong choice when:** most users' cg updates itself.
- **Rabbit holes:** the frozen copies get no fixes, including security fixes.
- **Wins instead if:** many workspaces stay on an old cg for long, for example because the rule ships in a major
  release, which cg never installs by itself.

### Alternative — renames for every extension

- **What:** as recommended, but a manifest lists its earlier names in a new field, so anyone's extension can be renamed.
- **Trade-off:** useful to other authors, but nobody has asked for it, and it adds a manifest field to document and keep.
- **Wrong choice when:** only cg's own extensions need a rename, as now. It can be added later without undoing anything.
- **Wins instead if:** an extension by someone else needs a new name soon.

### Alternative — reserve the names without a prefix

- **What:** cg carries a list of its extensions' names and refuses them from anywhere else. No rename.
- **Trade-off:** the smallest change, but each new extension needs a cg release before its name is safe, and a user
  still can't tell from a name whose extension it is.
- **Wrong choice when:** the name should show whose it is, which is what the owner asked for.
- **Wins instead if:** the rename turns out to cost more than it brings.

Doing nothing isn't credible: each new workspace makes the rename harder.

### What can still clash

The prefix makes clashes in names, hook files, ledgers and markers impossible. Commands (`cg shop`), the skill
`/github-digest`, and the paths of notes and templates keep their plain names. If someone else's extension has one of
those and is installed first, cg refuses to install its own one and names both, as today (decision 4).

## Acceptance criteria

**The rule**

- WHEN an extension named `cg` or `cg-…` is installed, updated or restored by `cg init` from a repository that isn't
  cg's, a fork included, THEN cg refuses before anything changes, and names the extension and the rule. `--force` and
  `--switch-source` don't change that.
- WHEN an extension from such a repository brings a new skill named `cg-…`, THEN install and update refuse. WHEN the
  installed version already has that skill, or `cg init` restores it, THEN cg only warns, as it does today for the names
  of cg's own skills.
- WHEN the source is cg's own repository, at any of its addresses in an https or ssh spelling, or a folder on this
  machine, THEN it is accepted.
- WHEN an extension from elsewhere that has such a name is already installed, THEN its commands and hooks keep working,
  it can be removed, and the other extensions can be updated by name. `cg extension update` for all, and `cg init` on a
  machine where that extension is missing, refuse and say which one is in the way.
- WHEN an extension is installed under a name that is already installed from another source, THEN cg refuses, names both
  sources and mentions `--switch-source`. WHEN that option is given, THEN the new source replaces the old one and the
  user's edited notes and templates are kept. Two addresses of cg's own repository count as one source.

**The rename**

- WHEN `cg extension update` finds that the manifest of an extension from cg's repository or a local folder now has
  `cg-` plus the installed name, THEN afterwards only the new name is in `.cg.json`, the ledger, the hook files, the hook
  registrations and the markers, and each hook is registered once. Its git hooks are approved as after any update.
- WHEN the user edited or deleted one of its notes or templates, THEN the rules for an update without a rename apply.
- WHEN its text stands between other text in `CLAUDE.md`, `.gitignore` or the notes index, THEN it stays there.
- WHEN a manifest has any other new name, or the extension is from another repository, THEN cg refuses, as today.
- WHEN `cg-x` is installed while `x` from the same source and folder is still installed, THEN cg renames that one and
  doesn't install a second.
- WHEN an old version named `x` is installed while `cg-x` from the same source and folder is installed, THEN cg refuses.
- WHEN the new name is already taken by another installed extension, THEN cg refuses before anything changes.
- WHEN the rename fails, THEN the old installation still works. WHEN it is cut off, THEN running it again finishes it.
- WHEN a rename is done, THEN cg says what the extension is called now and to restart open sessions.
- WHEN a command is given `x`, and only `cg-x` is installed, THEN the error gives the new name.

**The extensions and the registry**

- WHEN `cg extension install cg/tmux` runs after the rename, THEN it installs `cg-tmux`, and the summary shows
  `cg/tmux` as the source.
- WHEN someone runs `cg extension install cg/cg-tmux`, THEN the error says to use `cg/tmux`.
- WHEN a manifest in cg-extensions isn't named `cg-` plus its folder, THEN its CI fails.
- WHEN a catalogue entry is named `cg` or `cg-…`, THEN the registry's schema refuses it.
- WHEN a cg that is too old installs a renamed extension, THEN it refuses and says that a newer cg is needed.
- WHEN one of the 14 ships text with its own installed name in it, THEN that text has the new name.

**Documentation:** `docs/extensions.md` (what a name is, the open point about equal names), `EXTENSIONS.md` (the
reserved prefix, and that these renames aren't major versions), the READMEs of cg-extensions and the registry, and the
description of `name` in the registry's schema.

**Unchanged:** commands, skill names, the paths of notes and templates, extensions without the prefix, and workspaces
that don't update.

**Change size:** L: a new rule and a migration in cg, and changes in three repositories, in about four pull requests;
confirmed.

## Hidden constraints

- **Reversibility:** the prefix is hard to change once workspaces have it. The rule can be loosened later at no cost;
  tightening it later would hit extensions people already use.
- **Breaking:** only for someone else's extension that is already named `cg-…`. None is known.
- **Several machines:** cg has to be updated on every machine that shares a workspace before the workspace is renamed.
  On a machine with an older cg, the commands, launcher and git hooks of a renamed extension don't run until cg is
  updated and `cg init` has run there. For example, `bundle-backup` makes no backups in that time.
- **What the rule doesn't promise:** a name isn't a signature. The rule says which repository an extension comes from.
  Extensions still aren't signed.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Which option | The recommended one: `cg-` belongs to cg, and `cg extension update` does the rename | open |
| 2 | The prefix | `cg-`: short, and it matches the command and `cg/` in the catalogue. `consigliere-` is clearer but long in every file name. | open |
| 3 | Who may use it | Only cg's own repository, plus folders on the user's own machine for development. An extension by someone else keeps a plain name, also in cg's catalogue, and a fork has to rename its copies. | open |
| 4 | What the prefix covers | Extension names, and new skills whose name starts with `cg-`. Commands, existing skills, notes and templates keep their plain names and stay first come, first served ("What can still clash"). Reserving them would need a list in cg that grows with each extension. | open |
| 5 | The same name from another source | Refuse for every extension, unless the user asks for the switch with `--switch-source` | open |
| 6 | What users type | Unchanged: `cg/tmux`, `cg shop`, `/github-digest`. Only the installed name changes, so it is `cg extension remove cg-tmux`. | open |
| 7 | When the 14 are renamed | All together. Before the merge, a trial in a copy of a real workspace, updating from a local clone of the branch. | open |
| 8 | Minor or major release | Minor. No known extension breaks, and a major release isn't installed by itself, so most workspaces would stay on a cg that can't follow the rename. So #367, which is on hold, also waits for this release. | open |

## Review

Three rounds by an independent reviewer that hadn't seen the work, with the lenses builder check, claim check, missed
option, hidden constraints, governing rules, acceptance criteria and related issues. It read code and texts and ran
nothing.

| Round | Version (content hash) | Findings | Result |
|---|---|---|---|
| 1 | `3a08efb` | 10 should-fix, 3 nits | All fixed. One made the design simpler: no new manifest field. |
| 2 | `67b73b0` | 3 should-fix, 1 nit | All fixed |
| 3 | `182cfc1` | 2 should-fix, 1 nit | All fixed: git hooks on a machine with an older cg, the order with #367, one row on related issues |

The fixes of round 3 weren't reviewed again, because reviews stop after three rounds. Not verified: Windows, the
behaviours marked "run" (tried once, by the author), and whether extensions outside the registry use `cg-` names.

## Verdict

Needs clarification: the direction is clear and the design is ready for a spec once the decisions above are made.

## Q→A log

- 2026-12-22 — Q: should cg's extensions get a prefix? → A: yes: claim it, enforce it, refuse what might conflict, and
  rename the existing extensions (https://github.com/mnemcik/consigliere/issues/423#issuecomment-7941501364).
