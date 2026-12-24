---
title: "Analysis — automatic migration of project and area names that break the name rule"
created: 2026-12-23
item: "https://github.com/mnemcik/consigliere/issues/433"
depth: full
change_size: L
verdict: valid
---

# Analysis — automatic migration of project and area names that break the name rule

## Question

The next major version (#367) refuses a project or area name that isn't a lower-case slug. #368 finds the old names and
documents how to rename them, but the rename is the user's work: about eight steps per name, with references to fix by
hand. The owner requires that cg does as much of it as possible, with as little of the user's attention as possible,
before #367 merges. It affects every workspace with such a name.

A "how" item: the owner has decided that the rule stays and that workspaces are migrated. Open is what cg does by
itself, who starts it, and what is left for the user.

## Current state (evidence)

Code facts are from `main` at `f8ff9b1`.

**What exists.** `cg migrate names` lists each project folder and area file that breaks the rule, in every worktree,
with a proposed name and the lines that use the old one (`cmd/migrate_names.go`, `internal/namecheck/`). It writes
nothing and takes no `--apply`. The rename is described in `docs/renaming-projects-and-areas.md`. It hasn't been
released yet: the latest release is 2.6.2, and 2.7.0 is waiting (#445).

**What a rename needs beyond that:**

| Part | Today |
|---|---|
| New name | Proposed for most names. None when nothing usable is left (`###`), it is a Windows device name, or it is taken (`internal/namecheck/namecheck.go`, `proposeOne`) |
| Where a reference is | File and line only. A rewrite needs the exact place in the line |
| Known uses not listed | The ideas backlog's `Areas` column, wiki links, plain text, links whose target is on the next line or written with HTML entities (`docs/cg-subcommands.md`, "Not listed"; #437) |
| Worktree, commit, landing | Exist in `internal/worktree` (`Create`, `Land`, `Remove`), for all three landing strategies |
| Work that outlives a hook | cg already starts a detached worker for its own updates, on all three platforms (`internal/autoupdate/bootstrap*.go`) |
| Telling the user or Claude something at session start | `cg session pull-latest` already does, for extension files that need a decision (`cmd/session.go`, `pendingFilesNotice`) |
| Data kept by extensions | cg's own can't hold an old name: `reminders` accepts only `[a-z0-9][a-z0-9-]*`, and `shopping` turns a project into a slug when it is added. Other extensions: unknown |

**Other branches are the hard part.** A session's work sits on its own branch until it lands, and a paused project's
stays there for long. An area rename touches many files: the area's name is in the `Areas` cell of project rows and in
`areas:` fields. Tried in throwaway repositories (git 2.54, macOS, a file system that ignores case):

| Case | git's own rebase |
|---|---|
| B. Renamed on `main`; a branch had added a file to the old folder | **Conflict** (landing uses this plain rebase, `internal/gitx/gitx.go`, `Rebase`) |
| B1. An area renamed on `main`; a branch had changed the status in a row that names the area | **Conflict** |
| C. Renamed on `main`; a branch only edited a file in the folder | Clean |
| F. Renamed on `main`; the paused branch had changed the project's own index row | **Conflict**, also with `merge.directoryRenames=true` |
| G2. Renamed only on the branch; `main` changed the row next to it | **Conflict** |
| H. Renamed only on the branch; `main` got a new file in the old folder | **Conflict** |
| I. Renamed on both | **Conflict** |

So no choice of where to rename avoids conflicts, if git has to merge the rename. **But the rename is mechanical, so it
can be done again on the branch's work instead of being merged.** A prototype did this for a branch without the rename:
put the branch's commits on the commit just before the rename; apply the same rename to that commit and to each of the
branch's commits; then rebase only the branch's own changes onto `main`. Results:

| Case | Result |
|---|---|
| The branch had changed the status in a row that names a renamed area, added a file to the renamed project and added a new project with the old area name. The rename commit also held other changes, and `main` had a later commit | No conflict. Everything is under the new names, and compared with `main` the branch holds only its own changes |
| Both sides had changed the same status, before or after the rename (a real conflict) | The rebase stops and shows only that conflict. Once it is resolved and continued, landing again works, and authors are kept |

A first version put the branch's whole renamed files on top of the rename commit. That could undo what else was in that
commit, so it was dropped. The prototype is a shell script with a fixed rename.

**Two more facts from these tests.** git leaves untracked files in the old folder. A rename that only changes case is
committed, but on a file system that ignores case, a folder with an ignored file in it keeps its old spelling.

**Which sessions are running isn't known reliably.** `cg active` goes by the last write of a session's badge, so an open
but idle session counts as gone after 4 hours (#232), and a session without a badge isn't seen (#204). A session that
resumed a project but kept its `resume.md` looks paused (#422). A design that changes other worktrees would have to
know.

**Time in hooks.** The session-start hook has 30 seconds and its fetch may use 25 (the `settings.json` template;
`internal/session/pulllatest.go`, `pullFetchTimeout`). The session-end hook has 3.

**Claude isn't a reliable starter.** In auto mode, Claude Code can refuse an action that only a note or skill allows
(#297: refused in 5 of 5 runs with a note, 2 of 3 with a skill). A hook's text wasn't tested there. **Assumption
(med):** it fares no better.

**How common such names are: unknown.** **Assumption (med):** rare per workspace.

**Recon checked:** the code and docs above; the specs of #368 and #343; PR #367's description; `internal/share/links.go`
(it matches links by position and rewrites them, for published copies: a pattern to reuse); `cg migrate --apply`
(converts metadata in place, on a clean tree); the scripts of the public extensions that store project names. External
tools: none looked for beyond editors that update links when a file is renamed inside them, which cg can't rely on.

## Related issues

**Searched 2026-12-23:** the titles of all open issues and of those closed since 2026-09-24 in mnemcik/consigliere
(120 open, 49 closed), mnemcik/cg-extensions (49, 21), mnemcik/cg-extensions-registry (1, 1) and
mnemcik/claude-marketplace (59, 29). Text searches in all four: "rename", "migrate names", "slug", "invalid name",
"set-context name", "area name", "project name", "automatic migration", "upgrade major", "links broken", "cg migrate".
The links in #433, #368, #437, #343 and #367 were followed. Trackers not visible here: searched.

| Issue | What they have in common | What happens to it |
|---|---|---|
| [#368](https://github.com/mnemcik/consigliere/issues/368) listing and procedure (closed) | This builds on its listing, proposals and page | Its outcome changes: `--apply` exists, and the page leads with it. The manual steps stay as the fallback |
| [#343](https://github.com/mnemcik/consigliere/issues/343) name rule, with PR #367 (open) | The major version this has to come before | Stays its own item and still waits for this release. Its refusal message names `cg migrate names --apply`, which needs an amendment there |
| [#437](https://github.com/mnemcik/consigliere/issues/437) uses the listing misses (open) | A use that isn't found isn't rewritten | Partly solved here: the backlog's `Areas` column. The rare link and YAML forms, the worktree listing and the unquoted names in the start gate stay there; `--apply` reports the lines it left (criterion 5) |
| [#219](https://github.com/mnemcik/consigliere/issues/219), [#216](https://github.com/mnemcik/consigliere/issues/216) automatic framework updates (open) | Also change a workspace unasked, with a background job and a line at session start | Stay their own items. This doesn't wait for them; its way to start, lock and report a job can be reused there |
| [#232](https://github.com/mnemcik/consigliere/issues/232), [#204](https://github.com/mnemcik/consigliere/issues/204), [#422](https://github.com/mnemcik/consigliere/issues/422) running and resumed sessions aren't known reliably (open) | A rename could pull a folder away from a session that uses it | Stay their own items. The design doesn't depend on them: it changes no other worktree, and a session's branch only when that session lands it |
| [#256](https://github.com/mnemcik/consigliere/issues/256) commits in the main checkout that never reach `origin` (open) | A rename that lands on `origin` makes the local `main` diverge, and those commits can conflict with it | Stays its own item. Here: where landing pushes, no automatic rename while such commits exist, and one line says so (criterion 16). With local landing they are normal and don't matter |
| [#382](https://github.com/mnemcik/consigliere/issues/382) the resume notice can name the wrong worktree (open) | Resuming under the new name uses that notice | Stays its own item; here only the project's name in the notice changes |
| [#113](https://github.com/mnemcik/consigliere/issues/113) backup branches of paused projects are never deleted (open) | They keep the old names | Stays its own item; this doesn't touch them |
| [#372](https://github.com/mnemcik/consigliere/issues/372) what session start pulls arrives after Claude Code has read its files (open) | The rename arrives at the same moment, so `CLAUDE.md` may have been read with an old name in it | Stays its own item. The line about the rename also goes to Claude, with the number of renames and where the record is |
| [#297](https://github.com/mnemcik/consigliere/issues/297) permissions given in text are refused (open) | Decides whether Claude can start the rename | Stays its own item; the recommendation doesn't depend on it |
| [#288](https://github.com/mnemcik/consigliere/issues/288) background work handed to the user, [#358](https://github.com/mnemcik/consigliere/issues/358) mechanical steps belong in code (open) | Their principles: cg resolves what it can, in code | Stay their own items; this follows both |
| [#270](https://github.com/mnemcik/consigliere/issues/270) workspace content check (open) | Would find a reference to a name that no longer exists | Stays its own item |
| [#264](https://github.com/mnemcik/consigliere/issues/264) archive done projects (open) | Also moves project folders and has to fix links to them | Stays its own item; the rewriter built here can be reused for it |
| [#229](https://github.com/mnemcik/consigliere/issues/229) configured index paths (open) | The backlog's path is configurable | Stays its own item; this reads the path from `.cg.json` |

**Looked at, left out:** #366, #346 and #380 (parsing and claim details that a rename doesn't touch), #395 (worktree
prefixes), #393 (periodic review), #203 (older workspaces may lack newer hooks; without the session-start hook the
command still works by hand), cg-extensions#113 (removing a reminder's project; no old name can be in one).

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes. cg can only list the names | `cmd/migrate_names.go`; `docs/renaming-projects-and-areas.md` |
| Is the expected behaviour right? | Yes, with a limit: cg can't choose a name when two items want the same one, and can't know whether plain text means the project | `proposeOne`; the owner's requirements in the issue |
| Is it still current? | Yes. #368's PR (#436) has merged, and #367 waits for this | [#343's amendment of 2026-12-21](https://github.com/mnemcik/consigliere/issues/343) |
| Is it the right problem? | Yes. The need is that nobody has to plan or carry out a migration | The issue, "What the owner requires" |

**Verdict:** valid

## Options

### Recommended — cg renames by itself at session start, and carries the rename over to other branches

- **What:**
  1. **`cg migrate names --apply`** renames everything that has a proposed name. It works in a temporary worktree from
     the landing branch: it renames, rewrites the references, checks the result, makes one commit, lands it the way the
     workspace lands, and removes the worktree. If a step fails, nothing lands. If the landing branch moved meanwhile,
     it starts over instead of merging.
  2. **What it rewrites:** every form the listing knows, plus the ideas backlog's `Areas` column, wiki links that lead
     to the item, and paths written out in Markdown (`projects/My Project/…`). It leaves plain text alone (often a
     title) and lists the lines that still have the old name. Before landing it checks that no link that worked is
     broken.
  3. **It records each rename** (old name, new name) in a file in the workspace, `.cg/renames.json`, in the same commit.
     cg then knows what an old name became, also on another machine, wherever one still turns up: in a claim, in a
     paused worktree, on a branch.
  4. **Other branches get the rename done again on their work when they land** with `cg worktree land`, as in the
     prototype. Nothing changes in another worktree before that. A real conflict stops the landing with the rebase open
     (as today, but new for pull requests), and shows only what really conflicts. cg prints the command that brings the
     old state back. In a workspace that lands through pull requests, a branch that already has one open isn't changed.
  5. **A paused project keeps its old name in its worktree until it lands.** `set-context` with the new name finds it
     there, and wherever cg compares project names (claims, the paused state, `cg active`, a second pause), the old and
     the new name count as one project. This also works for a project that exists only on that branch: its new name is
     the one cg would propose, and it is renamed at the first session start after it has landed.
  6. **In the main checkout**, it moves files that git doesn't track out of the old folder and fixes a folder name that
     differs only in case. It never overwrites a file.
  7. **Start:** `cg session pull-latest`, which already runs at session start, looks for such names after its pull. If
     there are any, it runs the command and waits a few seconds; a longer run goes on in the background and is reported
     at the next session start. A lock allows one run at a time. The user sees one line, such as "Renamed 2 projects and
     1 area to the new name rule". A failed run changes nothing, is tried again at the next start, and is reported once
     for each reason.
  8. **Where it doesn't start by itself:** a workspace that lands through pull requests (each needs someone to merge
     it). There, Claude tells the user and offers to run the command. Nor, where landing pushes, while the local landing
     branch has commits that `origin` doesn't have (#256). Without git, `--apply` refuses, because there would be no way
     back, and the manual steps apply.
  9. **A name without a proposal:** Claude is told at session start that one needs a decision, suggests a name and asks
     the user. The listing gives each item a short ID, so the command is `cg migrate names --apply --name p-3f2a=<new
     name>`, and the old name, which can hold any character, never goes through a shell.
  10. **The same in the major version**, so a user who upgrades straight to it, as Homebrew users can, is migrated at
      the first session start.
  11. **Docs:** the page starts with the automatic way. The help texts, the claim-time warning and the start gate's
      marker name `--apply`; for a name that was renamed already, the warning gives the new one.
- **Trade-off:** cg edits the user's own files, and pushes where the workspace lands by pushing, without asking first.
  The rename is one commit, which `git revert` takes back. Landing gets a new step, which runs only for a branch that
  lacks a recorded rename. A paused worktree shows the old folder name until it lands.
- **Wrong choice when:** users want to approve each new name.
- **Rabbit holes:** rewriting Markdown in general (only the listed forms, and everything else is reported); merging two
  folders (never); resolving real conflicts (stop); branches that land without `cg worktree land`, and, in
  workspaces that land through pull requests, those that already have one open (git's own conflicts, as today).

### Alternative — the same command, started by Claude (runner-up)

- **What:** the session-start hook asks Claude to run the command before other work. Everything else is the same.
- **Trade-off:** no background run, and Claude can react to a failure. But it costs a step in the session, Claude Code
  may ask for permission, and in auto mode it may refuse, at every session start, without migrating anything (#297).
- **Wrong choice when:** the user's attention is what should be saved.
- **Rabbit holes:** a permission rule in each workspace's `settings.json`, which existing workspaces don't get (#203).
- **Wins instead if:** a run in the background turns out to disturb sessions.

### Alternative — also rename in paused worktrees right away

- **What:** as recommended, but each paused branch gets the rename at once, and its backup on `origin` is replaced.
- **Trade-off:** no old names anywhere afterwards. But cg would rewrite branches nobody asked it to touch, and it can't
  reliably tell a paused worktree from one in use (#232, #204, #422).
- **Wrong choice when:** a session may be working there.
- **Rabbit holes:** uncommitted files, backups, real conflicts with nobody there to resolve them.
- **Wins instead if:** the old folder name in a resumed worktree turns out to confuse users.

### Alternative — the command only, started by the user

- **What:** without parts 7 and 10. The claim-time warning names the command.
- **Trade-off:** smaller, and nothing happens unasked. But the user has to learn of it, and mostly does so when the
  major version refuses a name.
- **Wrong choice when:** the user's attention is what should be saved, as the issue requires.
- **Rabbit holes:** as recommended.
- **Wins instead if:** the owner doesn't want cg to change user content unasked.

"Do nothing" isn't credible: the owner requires the migration, and #367 waits for it. Renaming without part 4 isn't
either: an area rename would then give conflicts on every branch that changed a row or field with its name.

**The related issues** fit the options, except that #297 counts against the runner-up, and #232, #204 and #422 against
renaming in paused worktrees.

## Acceptance criteria

1. WHEN `cg migrate names --apply` runs in a workspace that lands locally, with `projects/My Project/` and
   `areas/Ops.md`, THEN the landing branch gets one commit in which both have their proposed names, every reference the
   listing showed is rewritten and both renames are recorded; `cg migrate names` no longer lists them on that branch,
   and the temporary worktree is gone.
2. WHEN the workspace lands by pushing or through a pull request, THEN the commit is pushed, or a pull request is
   opened, as for any session's work.
3. WHEN the ideas backlog's `Areas` column, a wiki link that leads to the item, or a path written out in Markdown uses
   the old name, THEN it is rewritten too.
4. WHEN a file is rewritten, THEN only the old name in it changes: line endings, other text and other links stay byte
   for byte.
5. WHEN the old name is left in plain text or in a file that isn't Markdown, THEN the output lists file and line, and
   the file is unchanged.
6. WHEN a link that worked before the rewrite would be broken after it, THEN nothing lands and the output names the
   link.
7. WHEN landing fails or the run is interrupted before it, THEN the landing branch and the main checkout are as before,
   and a second run works. WHEN the landing branch moves during the run, THEN the rename is computed again on the new
   state.
8. WHEN a branch without the rename lands with `cg worktree land`, and it had changed a row or field that names the
   item, added a file to the old folder, or added a new use of the old name, THEN it lands without a conflict caused by
   the rename, its commits keep their messages and authors, everything is under the new name, and nothing else on the
   landing branch changes. WHEN the workspace lands through pull requests and the branch is already on `origin`
   without a pull request, THEN it is replaced there only if nobody else has pushed to it; with an open pull request,
   nothing is redone.
9. WHEN that branch really conflicts with the landing branch, THEN landing stops with the rebase open and shows only
   that conflict; WHEN the user resolves it, continues the rebase and lands again, THEN it lands as in criterion 8. The
   printed command brings back the branch as it was.
10. WHEN a project is paused, THEN the run changes nothing in its worktree, and `set-context` with the new name finds
    the worktree and its `resume.md`, in 2.x and in the major version, also when the project exists only there. WHEN it
    is resumed, paused again, resumed and landed under the new name, THEN there is never more than one claim or one
    `resume.md`, and one project folder at the end.
11. WHEN any other worktree has work that hasn't landed, THEN the run changes nothing in it.
12. WHEN the old folder in the main checkout holds files git doesn't track, THEN they are in the new folder afterwards;
    one whose name exists there already stays where it is and is reported.
13. WHEN only the case of a name changes, THEN the folder on disk has the new spelling, also on a file system that
    ignores case.
14. WHEN an item has no proposed name, THEN `--apply` leaves it and says why, and session start tells Claude that an
    item needs a decision; WHEN it is given a valid free name by its ID, THEN it uses that name; WHEN the given name is
    invalid or taken, THEN it fails and changes nothing.
15. WHEN a session starts in a workspace that lands locally or by pushing, and an item on the landing branch has a
    proposed name, THEN it is renamed without a question, and that or the next session start says so in one line. Two
    sessions that start together give one rename. The hook returns within its 30 seconds in every case.
16. WHEN there is nothing to rename, or the main checkout is merely behind a rename that has landed, THEN session start
    adds no text. WHEN the workspace lands by pushing and the local landing branch has commits that `origin` doesn't
    have, THEN nothing is renamed and one line says why. WHEN the same failure happens again, THEN it isn't reported
    again.
17. WHEN the workspace lands through pull requests, THEN session start only asks Claude to offer the command, and not
    while the branch of an earlier run still exists.
18. WHEN the workspace isn't in git, THEN `--apply` changes nothing and points to the manual steps.
19. WHEN a file or folder to be changed is a link, or a recorded rename isn't a plain old name and a valid new one, THEN
    nothing is read or written through it, and it is reported. Text for Claude never holds a folder name.
20. **Unchanged:** `cg migrate names` without `--apply` writes nothing; `cg migrate --apply` stays the metadata
    conversion; `set-context` in 2.x still accepts the old names; landing a branch works as today when no recorded
    rename is missing from it.

Tests run on Linux, macOS and Windows in CI. Checked by hand before release: a real session start in a copy of a
workspace with a paused project.

**Change size:** L: a rewriter for all reference forms, a run that lands and cleans up, a new step in landing, and the
start at session start; confirmed. Proposed as three pull requests, each useful by itself: (1) the command, the record
and the docs; (2) doing the rename again at landing, and finding a paused project by its new name; (3) the start at
session start. They ship in one release, or (1) and (2) before (3), so that nothing starts by itself before (2) works.
#367 waits for all three.

## Hidden constraints

- **Reversibility:** `git revert` takes the commit back. The next session start would rename again: there is no setting
  to keep an old name, because the rule is kept (decision 2).
- **Failure mid-operation:** work before landing is in the temporary worktree. A landing branch moves only once all its
  commits are done. The clean-up in the main checkout can be repeated.
- **An older cg** on another machine doesn't know the record: a branch that lands there gets git's own conflicts.
- **Old names that arrive later** without the rename being done again (an open pull request, an older cg) can leave a
  single old reference and no badly named item. Session start doesn't look for these; the next `--apply` rewrites them
  from the record, and #270 is the place for a check.
- **Links from outside the workspace** (bookmarks, other repositories, shared links) break and can't be found.
- **Main checkout in use:** a folder open in an editor moves. If uncommitted changes there are in the way of the rename,
  landing locally is refused as today, and the next start tries again.
- **Credentials:** a push or a signed commit can open an approval window at session start. The fetch there can already
  do so.
- **Security:** a cloned workspace can hold crafted names, files and a crafted record (criterion 19). git gets paths as
  arguments, never through a shell. The code review needs the security lens.
- **Performance:** the check at session start lists `projects/` and `areas/` of the main checkout, and asks
  git once for commits that aren't on `origin`. The search for references runs only with the command.
- **Release order:** #343's rule stands: #367 merges no earlier than 14 days after #368's release, and only after this
  one is released.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Which option: cg renames by itself; Claude starts the same command; paused branches are also renamed right away; or only the command, started by the user? | cg by itself. In workspaces that land through pull requests, Claude offers it | open |
| 2 | May cg do this without asking first, with no setting to keep an old name? | Yes, with one line afterwards. The rule is kept, so an old name would stop working in the next major version anyway | open |
| 3 | A name for which cg has no proposal (taken, or nothing usable left): ask the user, or let cg add a number (`my-project-2`)? | Ask, with a suggestion from Claude: two folders with nearly the same name may be one project, and only the user knows | open |
| 4 | How much is rewritten: only what the listing shows, or also the ideas backlog, wiki links and written-out paths? Plain text stays in both cases and is reported. | Also those three | open |
| 5 | May cg change a session's branch when it lands, to do the rename again there? | Yes, and only then. Otherwise the user has to resolve the conflicts; renaming paused branches at once could disturb a session that is working there | open |

## Review

- **Round 1** @ `94b7848`: 1 blocker, 8 should-fix, 1 nit. All valid. The blocker (an area rename conflicts with other
  branches' work) and four should-fixes had one cause: the draft chose where to rename so that git could merge it. The
  design now does the rename again on each branch, tested with a prototype. The other points: the start no longer
  depends on Claude (#297) or on knowing which sessions run (#232, #204), names without a proposal are raised, items
  have IDs, and the note on reverting is exact.
- **Round 2** @ `349f35d`: 0 blockers, 5 should-fix, 2 nits. All valid. Doing the rename again could undo other changes
  in the rename commit (corrected and tested); paused branches are no longer rewritten; no automatic run with unpushed
  local commits (#256); branches already on `origin` in pull-request workspaces; #256, #422, #113 and, from a new pass
  over the titles, #372 added.
- **Round 3** @ `37ab3ac`: 0 blockers, 4 should-fix, 1 nit. All valid: the check for unpushed commits applies only where
  landing pushes; what happens after a real conflict (tested); old and new name count as one project everywhere;
  branches with an open pull request; #382 added.
- **Round 4** @ `967d152`: clean (0 blockers, 0 should-fix, 3 nits, all fixed). Left for the spec: what happens after a
  plain `git rebase --abort`, how the rename commit is found after a squash merge, and uncommitted files at landing.
- **Coverage:** an independent reviewer that hadn't seen the drafting read every round. After round 4 only the nits and
  the constraint "Old names that arrive later" changed, and the first decision was split in two. Not verified: Windows, Claude Code's treatment of a hook's
  background process, and the command that restores a branch (not in the prototype).

## Verdict

**Valid; ready for the owner's decisions.** Size L. Decisions 1 to 5 are open.

## Q→A log

- none yet
