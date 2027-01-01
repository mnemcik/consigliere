---
title: "Analysis — framework content follows cg's updates by itself"
created: 2026-12-31
item: "https://github.com/mnemcik/consigliere/issues/219"
depth: full
covers: "#219, and point 3 of #599"
change_size: L
verdict: proceed
---

# Analysis — framework content follows cg's updates by itself

## Question

cg updates its own binary in the background, but the rules, notes, skills and hooks it ships reach a workspace only when
someone runs `cg sync --apply` or `/cg-sync`. Until then, a session runs a new cg with old instructions, and nothing says
so. It affects every workspace whose user doesn't sync by hand after each update.

A "how" item: #216 has settled that content nobody edited updates by itself. Open is how. The scope in the issue was
designed against v1.30.1. Since then, cg got a background run that changes a workspace and lands it (#433), so each part
of that scope is checked again here.

## Current state (evidence)

Code facts are from `main` at `fade394` (2.16.1 and one CI change).

**The gap is still there.** `applySync`, which writes the content, has one caller: the `cg sync` command (`cmd/sync.go:147`).
No hook, and no background run, calls it.

**How often it matters.** Of the last 40 releases (v2.0.0 to v2.16.1), 20 changed something that a sync delivers, and 20
changed nothing of it (`git diff --name-only` between neighbouring tags, over `CLAUDE.md`, notes, commands, skills, hooks and
the status line in `templates/`).

**What exists now and didn't when the issue was written:**

| Part | Where | What it means here |
|---|---|---|
| A detached run started at session start, which waits up to 5 seconds and reports the rest at the next start | `cmd/session_names.go` (`namesAtStart`, `run`, `sessionRenameCmd`), `internal/detach` | The way to start, time-limit and report a job is there |
| A commit built from git objects, with no worktree and no branch | `internal/gitx/objects.go` (`EditTree`, `WriteBlobs`, `CommitTree`) | No `cg-sync-<version>` worktree, no reserved name, no leftovers after a crash |
| Landing such a commit locally, by a push or as a pull request; it never merges or rebases, and says when the branch moved | `internal/worktree/landcommit.go` (`CommitLander`) | No own landing code, and no unpushed update commits to drop and rebuild |
| Signing when git is set to sign | `CommitTree` reads `commit.gpgSign` | No separate step at session start |
| One lock for everything that changes the workspace | `internal/worktree/landlock.go`, `cg-rename.lock` (#499, #501) | No `cg-sync.lock` |
| Newer, same, older or unknown | `internal/sync/order.go`, `CompareVersions` (#225) | The version check is one call |
| A notice that shows once its commit is in the main checkout | `internal/notice` (#217) | The "updated" line. Point 3 of #599 has to be fixed first |
| A failure is said once for each reason, and tried again at every start | `namesStart.report` | No counter of three failures, and no log file |

**The owner has already agreed to the pattern:** in #433, cg changes a workspace unasked at session start, and pushes from
the background run where the workspace lands by pushing. The scope here still assumes that a background run must never
push or sign (§3a of #216), which is where most of its machinery comes from.

**What Claude Code does** (its docs, read 2026-12-31 through a tool that summarises parts of the page):
- `CLAUDE.md` is read when a session is launched ([memory](https://code.claude.com/docs/en/memory)). What lands at session
  start comes too late for that session (#372 shows the same for hooks and settings).
- `SessionEnd` hooks can't stop a session from ending. The time limit is 1.5 seconds, or the hook's own `timeout`, which
  is 3 in cg's template. They run on exit, `/clear` and `/resume`. For work that must outlive a `claude -p` session, the
  docs say to start a fully detached process ([hooks](https://code.claude.com/docs/en/hooks)). `internal/detach` does that.
  For an interactive session they say nothing, but #433's run was seen to go on after Claude Code had ended, on macOS
  and on Windows (https://github.com/mnemcik/consigliere/pull/491, "By hand"). That run was started at session start, and the pull
  request doesn't say whether the session was interactive. **Assumption (high):** it is the same at session end.

**Four facts that the issue's scope misses:**
- **Scripts on Windows.** The scope leaves line endings to the next manual sync. Tried with git 2.54 and
  `core.autocrlf=true`, with a commit built from objects: after the fast-forward, an LF script is **CRLF** when the workspace
  has no cg block in `.gitattributes`, and stays LF when the block is in the same commit. A CRLF script doesn't run, so in
  an older workspace the update would break a hook that works.
- **What a manual sync says goes quiet.** It lists the parts the user edited, which it leaves alone, and the hooks that
  `settings.json` doesn't call. When the update runs by itself, nobody sees either.
- **Session end isn't always an end.** After `/clear` or `/resume` the user goes on, and cg's session-start hook doesn't run
  then: its matcher is `startup`. An update that lands there would come without a word to Claude or the user.
- **The content may not be in git.** `cg init` doesn't commit what it creates (#269), and a workspace can ignore `.claude/`.
  Read from the landing branch, such files look deleted.

**Current / expected / unchanged:** see the end of the acceptance criteria.

**Recon checked:** `cmd/sync*.go`, `cmd/session*.go`, `cmd/migrate_names.go`, `internal/{sync,rename,worktree,notice,detach,
gitx,autoupdate,extension,workspace}`; `docs/workspace-sync.md`, `docs/auto-update.md`; the `/cg-sync` command; the specs of
#217, #225 and #433. External tools: none looked for, because the job is cg's own content in cg's own format.

## Related issues

**Searched 2026-12-31:** the titles of all open issues and of those closed since 2026-10-02 in mnemcik/consigliere (162
open entries with pull requests, 88 closed), mnemcik/cg-extensions (49, 27) and mnemcik/cg-extensions-registry (1, 1).
Text searches in all three: "cg sync --apply", "SessionEnd", "session end", "auto-sync", "frameworkVersion",
"notice.Write", "cg-rename.lock", "pull-latest", "instructions out of date", "settings.json hooks existing workspaces",
"sync.auto", "/cg-sync". Links were followed from #219, #216 and the issues below. Trackers not visible here: searched.

| Issue | What they have in common | What happens to it |
|---|---|---|
| [#216](https://github.com/mnemcik/consigliere/issues/216) the whole design (open, parent) | This is its §1 to §4 | Stays open for the rest. Decided for it here: §3a, the worktree, the own lock, the 24-hour rule, the three-failure counter and the log fall away |
| [#599](https://github.com/mnemcik/consigliere/issues/599) leftovers of the notice (open) | Point 3: a notice is refused in a subfolder reached through a link | Point 3 is solved here, first. Points 1, 2 and 4 stay |
| [#217](https://github.com/mnemcik/consigliere/issues/217) notice at session start (closed) | Its record carries the "updated" line | Used, with one addition: a record that is replaced before it was shown passes on its changed sections (criterion 18) |
| [#225](https://github.com/mnemcik/consigliere/issues/225) an older cg refuses (closed) | Its comparison decides whether to run; its line for session start was left to this item | Used as it is; the line is made here |
| [#433](https://github.com/mnemcik/consigliere/issues/433) automatic renames, [#499](https://github.com/mnemcik/consigliere/issues/499) and [#501](https://github.com/mnemcik/consigliere/issues/501) one lock (closed) | The same kind of run, at the same moment, with the same lock | Their code is reused. Unchanged for the user |
| [#223](https://github.com/mnemcik/consigliere/issues/223) undo (open) | Needs to find the update commit | Stays its own item. This gives it one commit with the trailer `Cg-Auto-Sync: v<to>`. Until it ships, the line promises no "undo" |
| [#221](https://github.com/mnemcik/consigliere/issues/221) edited framework content (open), with [#218](https://github.com/mnemcik/consigliere/issues/218), [#220](https://github.com/mnemcik/consigliere/issues/220), [#222](https://github.com/mnemcik/consigliere/issues/222) | The update leaves edited parts alone; that item gives them a place | Stay their own items. Until then the update's line says how many parts were left |
| [#224](https://github.com/mnemcik/consigliere/issues/224) docs (open) | Documents this | Stays, for overrides, undo and the release post. The docs of this behaviour come with this item |
| [#203](https://github.com/mnemcik/consigliere/issues/203) seeded files are never updated (open) | An older workspace may lack the SessionEnd hook, or the wiring of a new one | Stays its own item. The start at session start doesn't need the SessionEnd hook |
| [#372](https://github.com/mnemcik/consigliere/issues/372) what session start brings arrives too late (open) | The same limit for what lands at session start | Stays its own item. When `cg start` pulls before it launches the agent, it should run this update there too |
| [#232](https://github.com/mnemcik/consigliere/issues/232) `cg active` is wrong for idle sessions (open) | The scope asks it whether a session is running | Stays its own item. With decision 3 as recommended, this item doesn't depend on it |
| [#256](https://github.com/mnemcik/consigliere/issues/256) commits that never reach `origin` (open) | An update pushed past them makes the branches diverge | Stays its own item. Here: no update while they exist, and one line says so, as for renames |
| [#269](https://github.com/mnemcik/consigliere/issues/269) `cg init` commits nothing (open) | Without a first commit there is nothing to update from git | Stays its own item. Until then, Claude offers the manual update in such a workspace |
| [#288](https://github.com/mnemcik/consigliere/issues/288) background work handed to the user (open) | Its rule: resolve what cg can, leave a trace | Stays its own item. The commit is the trace |
| [#196](https://github.com/mnemcik/consigliere/issues/196) retired content is never removed (open) | The update would be its way into workspaces | Stays its own item. Here nothing is removed |
| [#512](https://github.com/mnemcik/consigliere/issues/512), [#578](https://github.com/mnemcik/consigliere/issues/578) landing by settings that changed meanwhile (open) | The run starts and lands through the same code | Stay their own items. Their fixes cover this run too |
| [#459](https://github.com/mnemcik/consigliere/issues/459) git folder not in the main checkout (open) | Landing and notices don't work there | Stays its own item. The run stops there and says so once |

**Looked at, left out:** #90 (status line), #135, #136 and #122 (closed, only the manual command), #201 and #250 (updates of
extensions, and reports to cg), #265 and #266 (other agents), #285 (atomic writes), #291 (notes for each version), #393
(periodic review), #582 (unreadable settings), #602 (a missing test).

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes | `applySync` has one caller, the command; 20 of 40 releases changed content |
| Is the expected behaviour right? | Yes, with changes: not everything in the scope is needed, and two things are missing | "Current state" |
| Is it still current? | Yes. Both items it depends on are released (2.16.0, 2.16.1) | #217, #225 |
| Is it the right problem? | Yes. Telling the user to sync would still leave the step to them | #216, "Impact" |

**Verdict:** valid; the scope text is out of date in the parts named above.

## Options

### Recommended — reuse the run that renames, at session start, and at session end where nothing is pushed

- **What:**
  1. **The run.** A hidden command, like `cg session rename-names`, started detached. It takes the workspace's lock and
     checks again. It reads the landing branch's files from git into a temporary folder, runs today's `applySync` there,
     and builds one commit from the result, which `CommitLander` lands. No worktree and no branch.
  2. **What it writes:** content the user hasn't edited, new content, the manifest, `version` in `.cg.json`, and cg's own
     block in `.gitattributes`. **Not** `settings.json` and `.gitignore`: those files are the user's. A manual sync still pins
     hook paths in the one and adds `.cg.local.json` to the other.
  3. **When it does nothing, silently:** cg isn't newer (same or unknown); `sync.auto` is `false` in `.cg.json`;
     the environment variable that the issue names is `0` (name to be settled with the spec); there is no manifest at all and cg isn't older (`cg sync` says what to do then, as today);
     or no part of the workspace is updatable or new. In the last case there is no commit that only raises a version
     number.
  4. **When it only says something:** another major version, landing through pull requests, no git, or a manifest or
     managed files that are in the workspace but not in the commit (`.claude/` ignored, for example). If a part is
     updatable or new, Claude offers the user to do it (`/cg-sync`). It is told to look first for an open pull request
     that changes `.cg/manifest.json`, and not to offer then. cg is older than the workspace: one line says to update cg.
     The version, and whether a part is updatable or new, go by the files on disk in the main checkout, as in `cg sync`.
     Whether a managed file is in the commit, the hook asks git at each start while cg is
     newer and a part is updatable or new. Only the run (1) reads content from the
     commit. Each line follows from the state alone, so it is said at every start while the state lasts, and nothing has
     to be remembered.
  5. **At session start,** after the pull and after a rename, in every workspace that lands locally or by a push. The hook
     waits as long as its time allows. It tells Claude that the instructions are being updated and to read `CLAUDE.md` again
     before relying on a rule in it; if the update fails, the next start says so.
  6. **At session end,** only where landing is local and git doesn't sign, which is what `cg init` sets up. So the next
     session starts on matching content. Where a push or a signature is needed, a window could ask for a key when nobody is
     there, and the lock would be held meanwhile; those workspaces are updated at session start. After `/clear` and `/resume`
     it doesn't run either.
  7. **Files in the way.** Before landing, it checks the main checkout for uncommitted or untracked files at the paths it
     would change. If there are any, nothing lands. That is a failure like any other (8).
  8. **Failures** change nothing, are tried again at each start, and are said once for each reason.
  9. **The line:** "cg updated this workspace's instructions to v2.17.0." If something was left: "3 parts you edited stay as
     they are, and 1 hook isn't in `settings.json`; `cg sync` lists them." Claude also gets the commit and how to take the
     update back: `git revert`, with `sync.auto: false`, since the next start would apply it again otherwise. When rules in
     `CLAUDE.md` changed, Claude is asked to compare them with the user's own rules once, as `/cg-sync` does, and to raise a
     contradiction with the user.
- **Trade-off:** in a workspace that pushes or signs, the first session after an update has read the old `CLAUDE.md` and is told to
  read it again. A session that is open while the update lands sees new skills and hooks, as after any pull or landing.
- **Wrong choice when:** a user wants to see each change to the rules first. For them there is `sync.auto: false`.
- **Rabbit holes:** merging edited content (#221); removing retired content (#196); wiring new hooks (#203); a general
  framework for background jobs. The two runs share helpers, no more.

### Alternative — session start only (runner-up; the smallest thing that works)

- **What:** as recommended, without part 6.
- **Trade-off:** one trigger less. But every update then gives one session with the old `CLAUDE.md`, also in a workspace that
  lands locally, which is what `cg init` sets up.
- **Wrong choice when:** the next session should start on matching content, which is the issue's "Done when".
- **Rabbit holes:** none beyond the recommended option's.
- **Wins instead if:** a process started at session end turns out not to survive the end of the session.

### Alternative — the issue's scope as written

- **What:** a worktree `cg-sync-<version>`, a lock, a log, a counter of failures, an update only once no other session is
  live, a 24-hour rule, and for pushing workspaces a separate step at session start that pushes, signs, drops and rebuilds.
- **Trade-off:** in a pushing workspace too, the update can be there for the next session, since it lands locally first. It
  costs a second way to land, unpushed commits on the local landing branch, and a change to `cg worktree create`.
- **Wrong choice when:** the code of #433 does the same with less.
- **Rabbit holes:** unpushed commits are the state #256 is about; `cg active` answers wrongly in both directions (#232).
- **Wins instead if:** a push from a background run isn't wanted. But renames do that already.

### Alternative — only say it

- **What:** a line at session start: "say *update my workspace*". Nothing by itself.
- **Trade-off:** the smallest risk, and the user keeps the step that #216 wants to take away.
- **Wrong choice when:** the user isn't technical, which is #216's case.
- **Rabbit holes:** none.
- **Wins instead if:** the owner doesn't want cg to change rules unasked.

"Do nothing" isn't credible: the gap comes back with every second release.

**The related issues** fit the recommended option. #232 and #256 count against the scope as written, and #288 against only
saying it.

## Acceptance criteria

Setting for all, unless said otherwise: a workspace in git on `main`, written by an older release of the same major version.

1. WHEN a session starts in a workspace that lands locally, THEN `main` gets one commit with every updatable and new part,
   the manifest and `.cg.json` at the new version, and the trailer `Cg-Auto-Sync: v<to>`; the main checkout has it; no worktree
   and no branch is left. That start or the next one shows the line once.
2. WHEN the workspace lands by a push, THEN the commit is on `origin` and in the main checkout.
3. WHEN a session ends in a workspace that lands locally and doesn't sign, THEN the hook returns within its 3 seconds, the
   commit lands without it, and the next session starts with the new files. The next new one shows the line (a resumed one
   doesn't, because cg's hook doesn't run there). WHEN landing pushes or opens
   pull requests, git signs commits, or the session "ended" by `/clear` or `/resume`, THEN session end starts nothing.
4. WHEN the release changes nothing in this workspace, THEN there is no commit and no line.
5. WHEN the update runs at session start, THEN Claude is told to read `CLAUDE.md` again, also when the run goes on after the
   hook has ended.
6. WHEN the user edited a part, removed one, or the framework no longer ships one, THEN it stays as it is, the rest is
   updated, and the line says how many edited parts were left. WHEN a hook that cg ships isn't called in `settings.json`,
   THEN the line says how many; WHEN `settings.json` isn't in the commit, THEN it says nothing about hooks.
7. WHEN a file to be changed has uncommitted changes in the main checkout, or an untracked or ignored file is where a new one
   goes, THEN nothing lands and nothing is pushed, and that file is as before. WHEN another file has changes, THEN the
   update lands and they stay.
8. WHEN cg is older, THEN one line says to update cg, and nothing is written, also without a manifest. WHEN it isn't, and it
   has the same version, either version isn't a release, or there is no manifest at all, THEN nothing is written and nothing
   is said.
9. WHEN cg is newer and a part is updatable or new, and the major version differs, the workspace lands through pull
   requests, it isn't in git, or its manifest or a managed file is on disk but not in the commit, THEN nothing is written,
   the version isn't raised, and Claude is asked at each start to look for an open pull request that changes
   `.cg/manifest.json` and to offer the update if there is none. WHEN no part is updatable or new, or a manual sync has
   landed, THEN nothing is said. For example: `.claude/` is ignored and only a skill changed, so the offer comes.
10. WHEN `sync.auto` is `false` or the environment variable for it is `0`, THEN nothing runs and nothing is said, and `cg sync` works as
    before.
11. WHEN `main` moves during the run, THEN the update is worked out again on the new state. WHEN another cg command has the
    lock, THEN the run waits or gives up without a change. Two sessions that start together give one commit.
12. WHEN the run is killed, landing fails, or `origin` can't be reached, THEN `main` and the main checkout are as before, the
    next start tries again, and the same reason is said once.
13. WHEN the local landing branch has commits that `origin` doesn't have, THEN nothing is updated and one line says why.
14. WHEN git signs commits, THEN the commit is signed; WHEN signing fails, THEN it counts as a failure (12).
15. WHEN a path to be written, or a folder above it, is a link or a submodule in the commit, THEN nothing lands and it is
    reported. Texts for Claude never hold text from the workspace's files.
16. WHEN git checks text out with CRLF and the workspace has no cg block in `.gitattributes`, THEN the updated scripts are LF
    in the main checkout.
17. WHEN the workspace is a subfolder of its repository, also one reached through a link, THEN it is updated and the line
    shows (point 3 of #599).
18. WHEN a rule in `CLAUDE.md` changed, THEN the text for Claude names the changed sections and asks for the comparison with
    the user's own rules. WHEN none changed, THEN it doesn't. WHEN a second update lands before the first one's line was
    shown, THEN the one line that is shown names the sections of both.
19. WHEN git stores a file to be read in another form (a filter, such as encryption), THEN nothing lands and it is said once.
20. `/cg-sync` says that a sync takes effect for sessions started after it has landed.

- **Current:** content changes only when somebody runs `cg sync --apply` or `/cg-sync`.
- **Expected:** content nobody edited follows the installed cg, with one line.
- **Unchanged:** `cg sync` with and without `--apply`, `/cg-sync`'s review, automatic renames, and the time limits of both hooks.

Tests run on Linux, macOS and Windows. By hand, as the first step of the second pull request: a real session end and start on macOS and Windows, to check
that a run started at session end outlives the session.

**Change size:** L: new behaviour at session start, at session end and in landing. The triage recorded no size. Proposed as
two pull requests: (1) point 3 of #599, the run, session start, docs; (2) session end. Each is useful by itself.

## Hidden constraints

- **Reversibility:** one commit, which `git revert` takes back. Without `sync.auto: false` the next start applies it again, until
  #223 ships.
- **Failure mid-operation:** nothing moves before the one landing step. Objects of a run that ended early are unreachable, and
  git removes them.
- **First run:** a workspace that hasn't been synced for long gets all changes since then in one commit, within its major
  version.
- **Contradictions:** `/cg-sync` compares new rules with the user's before it applies. Here Claude does it afterwards, once, in
  the session that shows the line (part 9). If that is a headless run (`claude -p`), or Claude doesn't do it, a contradiction
  stays unnoticed. There is no standing rule about which side wins; #221 is to bring one.
- **A headless run uses up the line,** as for cg's own updates. The commit stays as the trace.
- **A signature or a key that nobody gives** at session start holds the lock for up to 10 minutes, as for a rename today.
  Another landing gives up after one.
- **Security:** a cloned workspace can hold a crafted manifest and crafted links. The run reads files from git and writes in a
  folder of its own (15). At worst a crafted manifest makes cg replace a file with cg's own content, in a commit. The run is
  bound to the session's own workspace, as the pull is. The review needs the security lens.
- **Performance:** while cg is newer than the workspace, each start reads the framework's files in it once (under a hundred), and
  the run reads them from git. If a part is updatable or new, one more git call says what is in the commit. Otherwise one file.
- **Files that git ignores (`.claude/`, for example)** are only updated by a manual sync in this main checkout. A sync somewhere
  else raises the version without them, so no offer comes until the next release. After one in a session worktree, `cg sync
  --apply` here still updates the changed files, but not the new ones. After one by another person who shares the workspace, the
  old files here read as edited, and stay old until somebody replaces them. All of this is so today. **Assumption (med):** such
  workspaces are rare, since `cg init` ignores only the session badges in `.claude/`.
- **Two runs at one start:** a rename and an update take turns through the lock, and both have to fit in the hook's time.
- **Who else is affected:** everyone who shares the workspace's repository gets the update from whoever has the newest cg. A
  user with an older cg then sees the "older" line.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Which option: the recommended one, session start only, the scope as written, or only a line? | The recommended one | open |
| 2 | On by default, also for existing workspaces? `sync.auto: false` in the main checkout's `.cg.json` turns it off for everyone who shares the workspace, the environment variable that the issue names does so for one machine. A new rule that contradicts one of the user's is then found only afterwards ("Contradictions"). | Yes. #216's goal is an update without any action | open |
| 3 | May the update land while another session is open? The scope says no. | Yes. cg can't tell reliably whether one is open (#232), a crashed one would block updates for two days, and pulls, landings and renames change the same files under open sessions already | open |
| 4 | Leave the user's `settings.json` alone, where the scope pins hook paths in it? | Yes. An update nobody asked for touches only what is cg's | open |
| 5 | Another major version: ask first, or update too? | Ask. A major release can change rules on purpose, and it is rare | open |

## Review

- **Round 1** @ `1ccc557`, 2026-12-31: 0 blockers, 6 should-fix, 3 nits. All valid, all fixed: nothing at session end when git
  signs, or after `/clear` and `/resume`; managed files that aren't in git; #269 and a workspace without a commit; what a manual
  sync does besides (`.gitignore`, unwired hooks); the comparison with the user's own rules; the check by hand on Windows,
  headless runs, filters. Builder questions: 5, answered in parts 4, 5 and 7 and in decision 2.
- **Round 2** @ `c9ff899`, 2026-12-31: 0 blockers, 2 should-fix, 3 nits. All valid, all fixed: an offer that couldn't end when a
  release changes nothing; a workspace that ignores `.claude/` went stale after one line. Builder questions: 2, answered in part 4
  and criterion 18.
- **Round 3** @ `ff198c2`, 2026-12-31: 0 blockers, 1 should-fix, 2 nits. All valid: with `.claude/` ignored, a sync in a worktree
  ends the offer while the files stay old. Builder questions: 2, answered in part 4 and in the row of #217.
- **Round 4** @ `88f1e7e`, 2026-12-31: 0 blockers, 3 should-fix, 1 nit. All valid, and all about the special rules added after
  round 3 for ignored files and for a workspace without a manifest. Those rules are gone: such workspaces aren't updated by
  themselves, and what a manual sync leaves behind there is a limit named under "Hidden constraints". Builder question: 1,
  answered in part 4.
- **Round 5** @ `eba478b`, 2026-12-31: 0 blockers, 1 should-fix, 2 nits. All valid, all fixed: the text didn't say that an offer goes
  by the files on disk; "older" also without a manifest; the limit for ignored files said in full. Builder question: the same
  point.
- **Round 6** @ `e76a1f7`, 2026-12-31: 0 blockers, 1 should-fix, 2 nits. All valid, all fixed: whether a file is in the commit is
  asked at each start; the limit for ignored files, by case; part 3 now agrees with criterion 8. Builder question: the same point.

- **Round 7** @ `292728f`, 2026-12-31: **clean**. 0 blockers, 0 should-fix, 1 nit, fixed after the round (when the hook asks git).
  Builder questions: none.

Reviewer in all rounds: a fresh reader with no part in the draft. Nothing was run by it; it read the code at `fade394`. Not
verified: that a run started at session end outlives the session, on macOS and Windows (the first step of the second pull request); how
rare workspaces that ignore `.claude/` are.

## Verdict

**Proceed**, once the open decisions are answered. One assumption is still unchecked: that a run started at session end outlives
the session. Only the second pull request rests on it, and the check is that pull request's first step. If it is wrong, that part
falls away and the runner-up (session start only) is what remains.

## Q→A log

- none yet
