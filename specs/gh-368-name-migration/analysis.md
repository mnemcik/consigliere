---
title: "Analysis — set-context name rule: migration path for existing non-name project and area names"
created: 2026-12-18
item: "https://github.com/mnemcik/consigliere/issues/368"
depth: full
change_size: M
verdict: proceed
---

# Analysis — set-context name rule: migration path for existing non-name project and area names

## Question

#367 (the write side of #343, held) makes `cg session set-context` refuse a `--project` or `--area` value that
isn't a lower-case slug name. A workspace whose project folders or area files are named otherwise can't claim them,
or resume a paused project, after upgrading to the major release that ships #367. Nothing tells its owner beforehand
which names are affected, or how to rename them. It affects every workspace with such names, and every user who
holds back the major to avoid the break and so misses later fixes.

A "how" item: the owner already decided the rule (#343's agreement) and holds #367 until a migration path exists.
The question is what that path is.

## Current state (evidence)

**What #367 refuses.** `session.ValidName` accepts `^[a-z0-9][a-z0-9._-]*$`, not ending in `.`, at most 64 bytes, no
Windows device name; `CheckClaim` refuses a project that isn't a name and an area that isn't a list of names
(`internal/session/names.go` on branch `gh-343-badge-values-write`, head `6384108`). `WriteContext` and
`set-context` refuse before anything is written (PR #367 description). Its only migration text is the
`BREAKING CHANGE:` footer and one sentence in `docs/cg-subcommands.md` saying such a folder "has to be renamed".

**Where a project or area name lives in a workspace:**

| Place | What cg does with it | Touched by a rename? |
|---|---|---|
| `projects/<name>/`, `areas/<name>.md` | The name *is* the folder or file; `MissingNames` looks them up byte for byte (`names.go`, #367) | yes |
| Project index (`projects/TODO.md`): `Folder` column | `cg match` and `cg status` print `projects/<Folder>/` (`cmd/match.go:149`, `:168`, `:182`) | yes, for a project |
| Project index: `Areas` column | `cg match` scores a prompt against the area slugs in it (`cmd/match.go:90`, `:104`) | yes, for an area |
| `areas/INDEX.md` | the workspace's area table | yes, for an area |
| `areas:` field of every project, idea and note | read by `internal/meta`; `cg tags` takes area slugs from file names (`internal/audit/audit.go:31`) | yes, for an area |
| Markdown links (`../projects/<name>/`, `../../areas/<name>.md`) | not read by cg | yes, or they break |
| `.cg.json` share audiences' project slugs | `ShareConfig.Validate` already refuses a slug that isn't `^[a-z0-9][a-z0-9._-]*$` (`internal/workspace/share.go:66`, `:150`) | only for the edge cases that pattern lets through and `ValidName` doesn't (ends in `.`, over 64 bytes, a device name) |
| Extension data naming a project (for example a `reminders` or `shopping` item's project, both public in cg-extensions) | the extension's, not core's | **assumption (med):** yes; core can't know every extension's format |
| Status line colour lookup `projects/<project>/README.md`, `areas/<area>.md` | from the badge's values (`internal/session/statusline.go:149`, `:154`) | no: an old badge only loses its colour until the session claims again |
| Session worktree `<repo>--<slug>` and branch `<prefix><slug>` | `cg worktree create` and `remove` already refuse a slug that isn't `[a-z0-9][a-z0-9._-]*` (`internal/worktree/worktree.go:25`, `:172`; `remove.go:46`); the resume notice derives the session slug from the branch, not from the project folder (`cmd/session.go:627`) | **no**: every cg-made worktree and branch already has a name-shaped slug |
| Badges (`.claude/session-context/<id>.json`) | per session, overwritten by its next claim; badges with old non-name values stay readable (#363) | no |
| Pause cursor `projects/<name>/resume.md` | found per checkout by folder name (`internal/session/lifecycle.go:112`, `:153`); `pause.IsCursorPath` accepts any folder name (`internal/pause/pause.go:24`) | moves with the folder; the folder lives on the paused, unlanded branch |

So the issue's list overstates one part: worktrees, branches and badges need no rename. It misses others: the index's
`Areas` column, `areas:` fields and extension data.

**Detection today: none for project folders and area files.** No command checks their names: `cg status`, `cg
tags`, `cg match` and `cg migrate` read the same folders without a name check (`cmd/status.go`,
`internal/audit/audit.go`, `cmd/match.go`, `internal/migrate/migrate.go`). The only name checks cg has are on
other values: share slugs (above), the area slug `cg init` writes (`cmd/init.go:28`) and worktree slugs. A user
learns of an affected folder only when a claim fails under the major release.

**What reaches users before the major.** Only `install.sh` installs update themselves, and only to minor and patch
releases; Homebrew and other installs never update on their own (`docs/auto-update.md:55`, `:65-69`). A major is
never installed automatically: the worker records `major-available.json` and every `cg` run prints a notice
pointing at the changelog (`docs/auto-update.md`, "Major-version gate"). So a warning shipped in a 2.x release
reaches every `install.sh` workspace within a day, but a Homebrew user who first upgrades after the major is out
goes straight to it. A check inside `cg update upgrade` would reach only `install.sh` installs
(`cmd/update.go:91-104`) and only majors after the one that ships it.

**The session-start gate** already lists every paused project across all checkouts of the workspace on each prompt
(`internal/session/gate.go:184`, `:237`), by folder name.

**How common such names are: unknown.** The framework says only "named for the project slug (e.g.,
`projects/my-project/`)" and never defines a slug (`templates/workspace/CLAUDE.md:120`,
`templates/notes/project-structure.md:11`, `:72`). **Assumption (med):** most workspaces use kebab-case names, as
the example and `cg worktree create`'s slug rule nudge them to; affected names come from hand-made folders.

**`cg migrate`** is the one workspace-migration command: "Convert item metadata from ## Meta blocks to YAML
frontmatter", a dry run by default, `--apply` on a clean tree, acting on the worktree it runs in
(`cmd/migrate.go:22-60`). Its `--apply` does that conversion, so a name listing in its dry run would invite users to
run `--apply` expecting a rename and get a frontmatter conversion instead.

**Rename mechanics on case-insensitive file systems.** On macOS and Windows defaults, a case-only rename (`Ops` →
`ops`) is a no-op for a plain `mv`; git needs `git mv Ops tmp && git mv tmp ops` or `git mv -f`. **Assumption
(high):** standard git behaviour; to be covered by the rename docs.

**Recon checked:** issue #368 and its triage comment; PR #367 (description, `internal/session/names.go`,
`docs/cg-subcommands.md`, the #343 spec's name rule and Q5); `internal/worktree` (slug rule),
`internal/session/lifecycle.go`, `gate.go`, `statusline.go` and `internal/pause` (pause cursor, paused-project
listing, colour lookup), `cmd/session.go` (set-context, resume notice), `cmd/match.go`, `cmd/status.go`,
`cmd/share.go` and `internal/workspace/share.go`, `cmd/init.go`, `internal/audit`, `cmd/migrate.go`,
`cmd/update.go` and `docs/auto-update.md`; the workspace templates (`CLAUDE.md`, `notes/project-structure.md`,
`notes/area-rules.md`) for a slug definition (none found); the cg-extensions repo for extensions that store project
names (`reminders`, `shopping`; their formats not checked). External tools: nothing applicable; a rename of
cross-referenced Markdown folders is workspace-specific.

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes, on #367's branch: a non-name value is refused and nothing finds or helps rename such names | `CheckClaim` in `names.go` (#367); no name check on project folders or area files anywhere |
| Is the expected behaviour right? | Partly. Detection and rename guidance are right. Renaming worktrees, branches and badges is not needed | `internal/worktree/worktree.go:25`; #363 keeps old badges readable |
| Is it still current? | Yes; #367 is open and held at `6384108` | `gh pr view 367`, 2026-12-18 |
| Is it the right problem? | Yes, with two more cases: a paused project's folder lives on an unlanded branch, and other live sessions may hold unlanded edits under the old name | `lifecycle.go:153` lists paused projects per checkout |

**Verdict:** partly valid (real problem: there is no way to find affected names before upgrading and no rename
procedure covering the index, `areas:` fields, links, extension data, paused worktrees and live sessions;
worktrees, branches and badges need no change).

## Options

### Recommended — find, warn, document; ship before the major and point at it from the refusal

- **What:**
  1. **A read-only listing command**, `cg migrate names` (decision 4): every project folder and area file in every
     checkout of the workspace whose name breaks the rule, with the rule it breaks, a proposed name, and the
     references cg can find: index rows (`Folder` and `Areas` columns), `areas:` fields, Markdown links whose target
     resolves to the folder or file (inline and reference-style, any depth, anchors ignored), `.cg.json` share
     slugs, and the `areas/INDEX.md` rows naming the area. Entries spelled the same in several checkouts are one
     item, listed once with every checkout that holds it; a folder only in another worktree is named with that
     worktree; the paused marker is per checkout (the one holding `resume.md`), and the procedure (item 5) sets
     the order. Other mentions (plain text) are not listed, and it says so. It renames
     nothing. It exits 0 once it has listed, whatever it found; failures use cg's existing exit codes
     (`internal/cgerr/cgerr.go:13`, 1 is a usage error), so a script tells "found" from "failed" by the output, not
     the code.
  2. **Proposed names:** lower-case; each run of characters outside `[a-z0-9._-]` becomes one `-`; cut to 64
     bytes; then leading characters that aren't a letter or digit and trailing `.` and `-` are removed. A proposal
     must pass `ValidName`. No proposal when the result fails it (empty, a device name), equals another entry's
     name in the same checkout, or equals the proposal of another item in that checkout; the listing says why.
     Names are compared byte for byte, as `MissingNames` compares, so `Ops` → `ops` works on a case-insensitive
     file system. When the proposed name already exists only in another checkout, the proposal stands with a note
     naming that checkout (usually the same item, already renamed there and not yet landed or pulled). An item in
     several checkouts gets no proposal when it is blocked in any of them, naming that checkout.
  3. **Claim-time warning in 2.x:** `set-context` keeps accepting a non-name value but prints one warning per such
     value on stderr: it isn't a name, the next major refuses it, run `cg migrate names`, and see the procedure.
  4. **The gate's paused-project notice** marks a paused project whose folder isn't a name, with the same pointer.
  5. **The rename procedure in the docs:** what to change and what not (the table above); rename only when `cg
     active` shows no other live session on the project, then land, and pull it in every other clone; a paused
     project whose folder is also on the landing branch is renamed there first and landed, then in its own
     worktree on the paused branch before it resumes (git takes an identical rename on both sides); the case-only
     rename; extension data left to each
     extension's docs.

  **Order (decision 3):** a 2.x minor release ships 1–5 and is out for a stated time before #367 merges; #367's
  refusal and `BREAKING CHANGE:` text then name `cg migrate names` and the procedure (an amendment on #343), so a
  user who lands on the major without seeing the warning (Homebrew) can still recover: the listing and a rename need
  no claim.
- **Trade-off:** the rename stays manual, so a workspace with many affected names does more work; cg never rewrites
  free-form Markdown. The claim-time warning reaches the agent at the moment it matters, not the human directly.
- **Wrong choice when:** many workspaces have many affected names, so a manual rename is a real burden.
- **Rabbit holes:** finding every reference in free text: list only structural references and say so; extension data
  formats: out of core; link resolution through links on disk: read through none (`internal/nofollow`).

### Alternative — automated rename (runner-up)

- **What:** as recommended, plus an `--apply` on the listing command that renames the folder or file with git and
  rewrites the structural references it listed, on a clean tree, as one reviewable diff; paused projects and
  projects live in another session are refused with the manual steps.
- **Trade-off:** one command migrates a workspace; but it rewrites index tables, frontmatter, Meta blocks and links
  across the workspace, each with its own parsing, and a wrong rewrite is spread over many files.
- **Wrong choice when:** affected names are rare, which the evidence suggests (assumption, med).
- **Rabbit holes:** link forms; Meta-block vs. frontmatter `areas:`; renames across worktrees; Windows case-only
  renames.
- **Wins instead if:** the owner wants an upgrade that needs no hand edits, or knows of workspaces with many affected
  names. Size L.

### Alternative — the gate as the detection channel

- **What:** instead of the claim-time warning, the session-start gate prints one line on every prompt while any
  project folder or area file breaks the rule, naming `cg migrate names`. It already lists every checkout's
  projects for paused ones.
- **Trade-off:** reaches every session, not only one that claims an affected name; but it repeats on every prompt
  in a workspace that stays on 2.x on purpose, and it costs context tokens in every session.
- **Wrong choice when:** the owner wants the warning only where it matters.
- **Wins instead if:** the owner wants every user to learn of affected names, whatever they work on. It can also be
  added to the recommendation, not instead of the warning (decision 4).

### Alternative — ship everything with the major

- **What:** no 2.x release: the listing, the docs and a refusal that names them all ship in the major with #367.
- **Trade-off:** one release, no soak time; but no one learns of affected names before a claim fails.
- **Wrong choice when:** the owner wants users warned before they upgrade.
- **Wins instead if:** the owner accepts recovery after the break (the listing and the rename need no claim) as
  enough.

### Alternative — keep existing names claimable (amend #343)

- **What:** #367 accepts a value that breaks the name rule when it is path-safe and a folder or file spelled exactly
  that way exists in a checkout; only new names must follow the rule.
- **Trade-off:** no migration at all; but the same claim then behaves differently per workspace and platform, which
  #343's agreed rule was written to prevent, and #343 would need a new agreement.
- **Wrong choice when:** the owner keeps #343's decision that every claim is a name on every platform.
- **Wins instead if:** the owner prefers no breaking change over one rule everywhere.

**"Do nothing" isn't credible:** the owner holds #367 until this is handled (issue body).

## Acceptance criteria

- WHEN `cg migrate names` runs in a workspace with `projects/My Project/` and `areas/Ops.md`, THEN it lists both with
  the rule each breaks, a proposed name (`my-project`, `ops`) and, with file and line, every index row (`Folder` or
  `Areas` column), `areas:` field (frontmatter or Meta block), Markdown link resolving to them (inline or
  reference-style), `areas/INDEX.md` table row whose cells hold the area name or a link to it, and `.cg.json`
  share slug referring to them; it exits 0 and writes nothing.
- WHEN no project folder or area file breaks the rule, THEN it says so in one line and exits 0; WHEN it runs outside
  a workspace, THEN it fails with a usage error (exit 1).
- WHEN `areas/Ops.md` is listed on a case-insensitive file system, THEN the proposal is `ops`; WHEN another checkout
  of the workspace holds `areas/ops.md` and this one doesn't, THEN the proposal `ops` stands with a note naming that
  checkout.
- WHEN `projects/My Project/` exists in the main checkout and in two session worktrees, THEN it is listed once, with
  all three checkouts, and the proposal is `my-project`.
- WHEN such a folder exists only in another worktree of the workspace, THEN the listing names that worktree; WHEN it
  holds `resume.md`, THEN the listing says the project is paused and is renamed in that worktree.
- WHEN a proposed name would fail `ValidName` (empty or a device name), equal another
  entry's name in the same checkout, or equal the proposal of another item in that checkout, THEN the listing proposes nothing for it and says
  why.
- WHEN a 2.x session runs `set-context --project "My Project"` or `--area Ops`, THEN the badge is written as today
  and stderr carries one warning per non-name value naming the value (neutralised), the rule, that the next major
  refuses it, `cg migrate names` and the procedure.
- WHEN every value is a name, THEN `set-context` prints no new warning.
- WHEN the start gate lists a paused project whose folder isn't a name, THEN that entry carries the same pointer.
- WHEN a user follows the documented procedure for a project and an area (including a case-only rename on a
  case-insensitive file system and a paused project), THEN #367's `set-context` accepts the new names, the project
  resumes and `cg migrate names` lists nothing. Manual check, documented in the PR.
- WHEN `cg migrate` (no subcommand) runs, THEN it behaves as today.
- Folder and file names in all output are neutralised; nothing is read through a link. Tests run on Linux, macOS and
  Windows in CI.

**Change size:** M: one milestone and one behaviour (finding and pointing at affected names): a read-only
subcommand, one warning in `set-context`, one marker in the gate's existing notice, one docs section; nothing
changes data, so one review covers it. Proposed change from L (worktrees, branches and badges need no rename, and
nothing renames automatically). The runner-up is L.

## Hidden constraints

- **Reversibility:** the recommended change only warns and lists; a manual rename is a normal git commit.
- **Failure mid-operation:** none in cg; a half-done manual rename shows in `git status` and in the next listing.
- **Release order and reach:** the warning helps only `install.sh` users who get the 2.x release before the major,
  and Homebrew users who upgrade in that window; everyone else relies on the major's refusal naming the listing and
  the procedure (decision 3).
- **Other live sessions and machines:** a rename landed while another session or clone has unlanded edits under the
  old folder can conflict at landing or leave a file in the old folder (**assumption (med):** git's rename detection
  carries most edits). The procedure says to rename only when `cg active` shows no other live session on the
  project, and to check the old path is gone after other branches land.
- **Security:** the listing prints folder names from the workspace and reads Markdown from it: neutralise output as
  #363 does; read through no links.
- **Performance:** one directory listing of `projects/` and `areas/` per checkout plus a scan of the checkout's
  Markdown files, run only on demand; the `set-context` warning and the gate marker check only names they already
  have.
- **Dependencies:** #367 must not merge before this item's release (the owner already holds it); #367's refusal text
  changes through an amendment on #343.
- **Who else is affected:** extensions that store project names keep their own data; the docs point there.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Keep #343's rule for existing names, or let existing non-name folders stay claimable (amend #343)? | Keep the rule; migrate names | agreed as proposed |
| 2 | Rename help: listing plus a documented procedure, or also an automated rename (`--apply`)? | Listing plus procedure (M) | agreed as proposed |
| 3 | Order: a 2.x minor release ships this first and is out for at least 14 days before #367 merges, and #343 is amended so #367's refusal and `BREAKING CHANGE:` text name `cg migrate names` and the procedure? | Yes | agreed as proposed |
| 4 | Channels: the listing as `cg migrate names` (a subcommand, so `cg migrate --apply` stays the frontmatter conversion), plus the claim-time warning and the paused-project marker; no gate line on every prompt? | Yes | agreed as proposed |

## Review

Five rounds of an independent document review (a fresh reviewer that never saw the drafting session), each pinned
to the draft's content hash, with the cited sources snapshotted at `main` `d2d5e4d` and #367 head `6384108`.

- **Round 1** @ `6b800c3`: 0 blocker, 6 should-fix, 2 nit → all fixed: share slugs are already validated and `cg
  init` checks its area slug (detection claim narrowed); the index `Areas` column and the status line colour lookup
  added to the table; self-update is `install.sh` only (reach stated, refusal must name the listing); the listing
  moved out of `cg migrate`'s dry run into a subcommand; options added (the gate as the channel, everything with the
  major); live sessions and other clones added to the constraints; nits: M rationale, line cites.
- **Round 2** @ `8a71674`: 0 blocker, 3 should-fix, 1 nit → all fixed: exit 1 is cg's usage error (the listing now
  exits 0 when it has listed); collisions compared byte for byte; cut to 64 bytes before stripping, and a proposal
  must pass `ValidName`; `areas/INDEX.md` rows named in the criteria.
- **Round 3** @ `2839cdc`: 0 blocker, 1 should-fix, 1 nit → fixed: one spelling in several checkouts is one item;
  the case-insensitive scenario made buildable.
- **Round 4** @ `bb48281`: 0 blocker, 1 should-fix, 1 nit → fixed by removing the cause rather than one more edge
  case (rounds 2–4 all touched proposal collisions across checkouts): collisions block a proposal only within the
  same checkout, and a name in another checkout becomes a note; paused marker per checkout.
- **Round 5** @ `29c6ca9`: **clean** (0 blocker, 0 should-fix, 3 nit). Nits 1 (rename order for a paused project
  also on the landing branch) and 2 (an item blocked in one of several checkouts) fixed in the text; nit 3 (the note
  could say whether a same-named entry elsewhere has the same content) left to the spec.
- **Not verified:** the formats of extensions that store project names; how common non-name folders are; whether
  Homebrew installs record the major-available notice.

## Verdict

proceed: the problem is real (partly valid: worktrees, branches and badges need no rename); the recommendation is
M; the four open decisions are the owner's.

## Q→A log

- 1–4: agreed as proposed (https://github.com/mnemcik/consigliere/issues/368#issuecomment-7843676758).
