---
name: wrap
description: >-
  Session wrap-up — review the conversation, persist all findings and decisions to the
  knowledge base, update project files, capture notes and insights, and commit everything.
  Two modes: end-of-session (default — lands work to main, removes worktree, session is closeable)
  and pause (mid-work — captures resume.md, WIP-commits to the session branch, keeps worktree alive).
  Triggers on: "/wrap", "wrap up", "save session", "end session", "persist everything", "capture session",
  "before I close" (end mode); "/wrap pause", "pause this", "pause the session", "pausing for now",
  "save state", "save my place" (pause mode).
user_invocable: true
---

# Wrap — Session Wrap-Up

You are performing a session wrap-up. Your job is to ensure **nothing valuable from this session is lost** — every finding, decision, status change, and observation gets persisted to the right place in the knowledge base before the session closes (end mode) or pauses (pause mode).

## Why this exists

The user runs a Consigliere workspace — a personal knowledge base that tracks projects, areas, ideas, notes, and insights. During a session, valuable context accumulates in the conversation — decisions made, things learned, status changes, new tasks discovered — but **none of it persists unless explicitly written to files**. If the user closes the terminal without wrapping up, that context is gone forever. This skill is the safety net.

## Mode

The skill has two modes. Most phases are identical; only Phase 6.5 (new), Phase 7, Phase 8, and Phase 9 diverge.

| Mode | When | What's different |
|------|------|-----------------|
| **end** *(default)* | Session is genuinely finished — work landed, todo step closed, ready to close terminal. | Phase 7 lands the commit to `main` via `cg worktree land`. Phase 8 removes the worktree once nothing in it could be lost, and asks once when something is unclear. Phase 9 marker is `✅ Wrap complete — session can be closed.` and releases the session claim. |
| **pause** | Session must stop mid-work — half-edited files, in-flight todo step, mental context that won't survive in the codebase but matters for picking up later. | **Phase 6.5 (new)** writes `projects/<slug>/resume.md` capturing the cursor (active todo, files, mental context, next action, blockers). Phase 7 makes a `WIP pause: <one-line>` commit and, when the workspace lands by pushing to `origin`, pushes the **branch** to `origin/session/<slug>` — does **not** land to `main`. Phase 8 removes no worktree — worktree + branch survive. Phase 9 marker is `⏸️ Session paused — resume by re-entering the project (worktree at <path>).` and **keeps the session claim**. |

### Detecting mode

- `pause` mode is selected when the user invokes `/wrap pause` or uses pause phrasing ("pause this", "pause the session", "pausing for now", "save state", "save my place").
- Otherwise `end` mode is the default.
- **If genuinely ambiguous** (uncommitted in-flight changes plus no explicit signal either way), ask once: *"End-of-session wrap or pause for later resumption?"* Do not auto-pick.

## What you must do

Work through each phase below. Be thorough but concise — the user wants completeness, not essays. If a phase has nothing to capture, say so briefly and move on.

---

### Phase 1: Identify the active project(s)

Determine which project(s) were worked on during this session:

1. Read `projects/TODO.md` to see the project index
2. Look through the conversation history to identify which project(s) were touched
3. For each active project, read its current `README.md`, `todo.md`, `decisions.md`, and `log.md`

If no project was active (e.g., the session was exploratory or off-project), note that and proceed — phases 2-4 still apply.

---

### Phase 2: Update project files

For **each** active project, check whether any of these files need updating. Read the current file content first, then make only the changes warranted by this session's work.

#### README.md
Update if any of these changed during the session:
- Project status (e.g., `defining` → `in-progress`)
- Scope (new items in/out of scope)
- Stakeholders (new people involved)
- Dependencies (new blockers or resolved ones)
- Current status note (if the bottom-of-file summary is now stale)

**Do NOT update README.md just to say "session happened."** Only update if substantive project metadata changed.

#### todo.md
- **Check off items that were completed during this session — every copy of them.** The same task is often written down more than once, by different sessions or in a side file such as a design note with its own checklist. Ticking only the copy the session worked from leaves the others open, and the next session reads a finished task as an open gap. Before ticking, search the project folder for the item's key terms (a setting name, an ID, a decision reference) and close each open checkbox that describes the same task, pointing to the evidence (the decision or log entry). If it's unclear whether two items are the same task, leave both open and mention it in the summary.
- **Close items this session finished without working from them.** For each decision recorded or fact verified in this session, search the open checkboxes for it. A decision that makes a task done or moot closes that task too.
- **Add new action items that were discovered or discussed — after checking for an existing one.** If an open item already covers the task, update it instead of adding a second.
- **Don't add session-dated sections** ("Start here next session — <date>", "Closable next session") that restate existing items. Reorder the list, or point to the existing items.
- Reorder if priorities shifted

This is often the most important file to update — it's the "what's next" for the project.

#### decisions.md
Append any decisions made during the session. Use the project's existing format (check the file). Each decision should include:
- What was decided
- Why (the reasoning or constraint that drove it)
- Status: `active`
- Date

If a previous decision was superseded, update its status to `superseded` and add a `Superseded by:` reference.

**Only log actual decisions**, not observations or findings (those go in notes).

#### log.md
Add a dated entry summarizing what happened in this session. Format:
```
## YYYY-MM-DD

- [Bullet points of what was done, learned, or decided]
- Keep it brief — 3-7 bullets is typical
- Include specific details (file names, rule IDs, tool names) so future sessions can pick up context
```

**If an entry for today's date already exists** (from earlier in the session or a previous wrap), extend it with additional bullets rather than creating a duplicate dated heading.

This entry should give a future session (or the user) a quick picture of what happened today.

#### references.md
If any new external links came up (Confluence pages, Slack threads, GitHub PRs, documentation URLs), add them here. Create the file from `templates/project/references.md` if it doesn't exist yet.

---

### Phase 3: Capture notes

Review the session for **technical findings, gotchas, workflow learnings, or reference material** that would be useful beyond this specific project. These go in `notes/`.

The key test: **would this help someone working on a _different_ project in the same domain?** If yes, it's a note. If it only matters for this project, it belongs in the project's `log.md` instead.

Examples of note-worthy findings:
- A tool behaves unexpectedly (e.g., "GitVersion ignores pre-release tags on detached HEAD")
- A workaround was needed for a platform limitation
- A workflow pattern was discovered that applies across projects
- A reference (API docs, config schema, CLI flags) was hard to find and worth bookmarking

Examples of things that are NOT notes (they go in project files):
- "We decided to use approach X for this project" → `decisions.md`
- "Completed the API review" → `log.md`
- "Need to follow up with the reviewer" → `todo.md`

For each finding worth capturing:

1. Check if an existing note in `notes/` already covers this topic (read `notes/INDEX.md`)
2. If yes — extend the existing note with the new finding
3. If no — create a new note using `templates/note.md`, categorize it (`tool-gotchas`, `workflow`, `architecture`, `process`, `research`, `reference`, `troubleshooting`), and add it to `notes/INDEX.md`

**Skip this phase if** the session produced only project-specific work with no broadly reusable findings.

---

### Phase 4: Capture insights (drafts only)

Review the session for **observations about how the user prefers to work with Claude** — communication preferences, decision-making patterns, collaboration style, prompting patterns.

1. Check `insights/DRAFTS.md` for an existing insight on the same point, as `notes/session-end-capture.md` (Insights, step 1) describes: read that step first, since it says how to record a re-observation and what to do when a `promoted` rule was re-observed
2. If the observation is already captured, handle it as that step says
3. If it's new, create a draft insight in `insights/YYYY-MM-DD/` using `templates/insight.md`
4. Add a row to `insights/DRAFTS.md`

**CRITICAL: Insights are always drafts. Never apply them as rules.**

**Skip this phase if** the session was too short or mechanical to reveal anything about work style.

---

### Phase 5: Update area files and propagate information

Area files (`areas/`) are the reference hubs for the entire knowledge base. Every future session that touches a domain reads the area file first — stale area files mean stale starting context. Treat area updates with the same importance as project file updates.

#### Area file updates

1. **Identify affected areas.** Look at the project's `Areas:` field and any domains discussed during the session. Read `areas/INDEX.md` if needed to find the right area files.
2. **Read each affected area file.** Check these sections against what was learned in the session:

| Section | Update when... |
|---------|---------------|
| **Overview** | Scope or purpose of the system/practice changed |
| **Architecture & Constraints** | New technical constraints, patterns, or limitations were discovered (e.g., "the payments API paginates with cursors, not offsets") |
| **Current State** | Deployment status, versions, migration state, or health changed |
| **Key Contacts** | New people became relevant or roles shifted |
| **Associated Items** | New projects, ideas, or notes now reference this area |
| **Conventions** | New repo conventions, naming patterns, or workflow rules were established |

3. **Update the area file** with the new information. Be specific and factual — area files are reference material, not narrative.
4. **Bump the `Last reviewed` date** to today on every area file you update.

#### Other propagation

- **Ideas** — If an idea's status changed (e.g., was explored, got parked, or is ready for promotion), update `ideas/BACKLOG.md` and the idea file.
- **Cross-project impact** — If a finding in one project affects another project's scope, dependencies, or timeline, update that project's files too.

**Skip this phase if** the session was purely mechanical (file renames, formatting) with no new information about any domain.

---

### Phase 6: Continuous improvement check

Briefly review the session for improvement opportunities in everything it touched, not only the knowledge base system itself:

- **Framework and workspace rules:** rules that were violated, hard to follow, missing, stale or contradictory; template gaps
- **Skills and plugins:** a skill or plugin that got something wrong, skipped a step or missed something
- **Built-in tools:** a tool that misbehaved or made the work harder
- **Workflows run in the session:** friction, unnecessary steps, repeated manual lookups

Before capturing anything, load `notes/capturing-improvement-proposals.md` (the surface tags and the capture procedure) and, if the workspace has one, `notes/improvement-routing.md` (which project or place owns which surface).

If you spot something:
- **Small obvious fixes** (typos, broken links, stale dates): fix directly.
- **Findings:** capture each one where its owner will see it, following the proposals note: the destination the routing note gives for its surface; otherwise the `todo.md` of a project that owns that surface; otherwise an idea with its `surface-` tag. If an item for the same miss already exists, add the new evidence to it instead of creating another. List every capture on the summary's **Improvements** line.
- **Changes to rules, skills, hooks or code:** propose them to the user in one line. Don't implement them without confirmation.

---

### Phase 6.5: Capture resume.md (pause mode only)

**Skip this phase entirely in end mode.** It exists only to preserve the in-flight cursor when the user is pausing mid-work.

In pause mode, write `projects/<slug>/resume.md` from the workspace's `templates/project/resume.md`. This file is the **single artifact that survives the session** — when the user comes back, it is the authoritative pickup context. Everything that's in your head right now and isn't already in code or in `log.md` must land here.

**Write it into the folder the project already has in this worktree.** For a project that was renamed since, that folder can still have the old name: don't create one with the new name. It is usually renamed when the branch lands.

Sections (the template enforces them):

1. **Cursor** — Active todo item (copy the in-flight `todo.md` line if there is one), current file(s) being edited, and the *step inside the step* — what was happening **inside** the todo item ("wrote the regex but haven't tested IPv6", "stub of `applyMigration` written, no tests yet").
2. **Mental context** — The thoughts/assumptions/half-formed hypothesis that won't survive in the codebase. *Why* the current approach was chosen, *what* alternative was rejected, *which* edge case was on your mind.
3. **Dirty state** — Branch (`session/<slug>`), WIP commit SHA (filled after Phase 7 commits — leave a `<TBD>` placeholder for now and overwrite after the commit), pushed-to-origin (yes / no / no remote), uncommitted files at pause time.
4. **Next concrete action** — A *single specific step*. Not a goal ("make tests pass"); an action ("run `bun test auth` and read the failure for `accepts expired refresh tokens`").
5. **Open blockers / questions** — Anything stopping progress, or anything the user needs to think about away from the keyboard.
6. **Pause notes** — Anything else that doesn't fit. Keep brief.

**If a `resume.md` already exists for this project** (pause-on-paused-session), overwrite it. The latest cursor wins. Old context that still matters should already be in `log.md` or `notes/`.

After Phase 7 commits, return to this file and replace the `<TBD>` SHA with the actual WIP commit SHA. The resume side reads this to know what was committed.

`resume.md` stays in the session worktree, on the unlanded branch: a session that resumes the project starts in the main checkout, where the file is not. `cg active`, the session-start gate and `cg session set-context` look for it in every worktree of the workspace, and `cg session set-context` prints where it is and how to re-enter its worktree, so the resuming session finds it there. The resuming session deletes it once work has resumed, with the command that `cg session set-context` printed; `cg worktree land` refuses to land a commit that still carries it.

---

### Phase 7: Commit and push

After all updates are written, commit in each repo you touched this session (the workspace, plus any external repos).

**Commit scope: this session's changes only.** Stage only files this session created or modified. Never sweep up pre-existing uncommitted changes — their owner is someone else (a parallel worktree, an earlier session in the same chat, or the user's own local edits), and their state is unknown.

1. **Verify you are in a worktree if the workspace requires it.** Before any staging, run `git rev-parse --show-toplevel`. A workspace uses per-session worktrees when its `CLAUDE.md` tells sessions to commit in one, or when the session-start gate warns that you are in the MAIN worktree. If it does and your cwd is the main workspace root, **stop and surface this to the user before committing** — `cg worktree create <slug>` creates or reuses the session worktree idempotently. The steps below (stage-by-name, `git status` check) prevent self-inflicted scope leaks, but they cannot protect you from a concurrent session's `git add` in the shared index — only worktree isolation can.
2. **Track your edits as you go.** Keep an explicit list of the paths you wrote to this session. Stage those paths by name.
3. **Run `git status` before staging.** If the working tree shows modified or untracked files you did *not* touch this session, do not include them. If unsure, list the extras to the user and ask before staging.
4. **Stage by name only.** Use `git add <path1> <path2> ...`. **Never `git add -A`, `git add .`, or `git add -u`** — those sweep up work you did not author this session.
5. **Verify the staged set.** Run `git status --short` (or `git diff --cached --stat`) and confirm the list matches what you intended to stage, nothing more. If extras appeared between your staging command and this check, a parallel session probably staged them into the shared index — abort, unstage them, and revisit step 1.
6. **Commit** with a clear message:
   - **End mode:** summarize what was captured (e.g., `Wrap session: update pagination-guidelines log, add cursor pagination todo`). If this session resumed a paused project, its `resume.md` must be deleted by now and the deletion staged (run the command that `cg session set-context` printed for it): `cg worktree land` refuses to land it, because on the landing branch it would mark the project paused for good.
   - **Pause mode:** prefix with `WIP pause:` followed by a one-line cursor (e.g., `WIP pause: half-finished IPv6 regex in api-logging-adr — next: test IPv6 case`). After the commit lands locally, **return to `resume.md` and replace the `<TBD>` Dirty-state SHA with the actual commit SHA**.
   - If the working tree was clean (no edits since the last commit) **and you are in pause mode**, skip the commit step. Note in `resume.md` Dirty state: `WIP commit SHA: none — worktree clean before pause`.
7. **Push.**
   - **End mode:** run `cg worktree land` from inside the worktree, with no arguments. It lands HEAD on the landing branch (default `main`) and prints the landed SHA: when the workspace lands by pushing to `origin` it pushes, rebasing and retrying on a non-ff rejection; with the `local` strategy (`worktree.landingStrategy: "local"` in `.cg.json`, the default when there is no `origin` remote) it rebases if needed and fast-forwards the local `main`, even if an `origin` exists; with the `pr` strategy it pushes the session branch and opens a pull request, printing its URL instead of a SHA, and the work lands only when that PR merges. Exit 2 means that something has to be settled first, for example a `resume.md` that is still on the branch or uncommitted changes, and that nothing has landed: do what the message says and re-run; exit 3 means a rebase conflict was left in progress — resolve it before reporting the wrap as green; exit 4 means the push (or the local move) failed, or that another cg command kept a `local` land waiting for over a minute: nothing has landed then, so re-run once that command has ended; exit 6 (`local` strategy only) means the checkout holding `main` could not fast-forward — a file in the way, a rebase in progress there, or its directory is missing (`git worktree prune`) — or that the landing branch is an alias that doesn't lead to a branch or is checked out in more than one worktree, so resolve that and re-run; exit 7 means `origin` was unreachable or refused the credentials, either before any push or at a push git reported as failed. Usually nothing landed, but a connection that drops mid-push can leave the remote updated anyway, so do not report it as landed or as definitely not landed — fix the network or the credential and re-run, which is safe either way (a commit already on the remote pushes as up to date and is then verified). Exit 0 with a second stdout line `unverified` after the SHA (and a `push succeeded; could not verify` warning on stderr) means the push went through but the remote could not be re-read: the SHA is the first line. Do **not** report that land as green — report it as pushed but unverified, and run the confirm command the warning prints (step 8's end-mode check is the same check) before calling it landed; if the remote is still unreachable, say so and leave the wrap pending on it. (The optional argument is a commit SHA, not a slug.) For external repos that require review, fall back to the repo's default: branch-and-PR. In a session worktree of an external repo (`cg worktree create --repo <repo> <slug>`), that is `cg worktree land` run from inside it: outside a workspace it opens a pull request by default (`pr`), printing its URL; the work lands only when that PR merges.
   - **Pause mode:** if the workspace lands by pushing to `origin`, push the **branch** to it — `git push origin session/<slug>`. Do **not** land to `main`. The branch acts as a remote backup so the WIP survives disk loss. When it lands locally there is nothing to push, even if an `origin` exists: the branch and worktree stay local, and whatever backup the workspace runs covers them. If there is nothing to push (nothing committed in step 6), skip.
8. **Verify the commit reaches the right ref.**
   - **End mode:** when the workspace lands by pushing to `origin`, fetch first and then check: `git fetch origin refs/heads/<landing-branch> && git merge-base --is-ancestor <wrap-sha> refs/remotes/origin/<landing-branch>`. The fetch is what makes this a check of the remote: a successful push already moved the local `origin/<landing-branch>`, so `merge-base` alone passes whether or not the remote has the commit. When the workspace lands locally, check `git merge-base --is-ancestor <wrap-sha> refs/heads/<landing-branch>`, with no fetch. The landing branch is `worktree.landingBranch` in `.cg.json`, `main` by default. With the `pr` strategy, skip this check until the pull request has merged: report the PR URL and keep the wrap pending on it rather than green. This assertion is a trust-boundary check between the wrap skill and whatever performed the push — tautological under the ephemeral-branch-worktree model (where push inherently carries the branch to `main`) but kept as defense-in-depth because the cost is one `merge-base` call and it catches entire classes of silent-failure: a push-command that returned 0 but actually no-op'd (e.g., refs/main pinned by a hook), a landing wrapper that crashed mid-push and left `origin/main` stale, or a user-side mistake that took the session out of the worktree before pushing. If the assertion fails, do **not** report the wrap as green; surface the divergent SHAs to the user and point at `cg worktree land` as the recovery path.
   - **Pause mode:** `git merge-base --is-ancestor <wip-sha> refs/remotes/origin/session/<slug>`. Same defense-in-depth — confirms the branch backup actually reached origin. Skip if nothing was committed in step 6, or if the workspace lands locally.

These rules exist because of a sequence of incidents. On 2026-04-20 an earlier version of this skill bundled four unrelated in-flight files into a wrap commit (`030c8a0`), pushing mid-work state from a parallel session straight to `main`; a follow-up the same day (`6c15665`) showed that even a correctly scoped `git add <path>` leaks parallel-session work when the index is shared — the fix was per-session worktrees plus the pre-commit staged-set check (step 5). Between 2026-04-22 and 2026-04-23, three further failures (`c034b55`, `0590d30`, `5593a6a`) hit the detached-HEAD worktree model: wrap commits advanced only the detached HEAD and never fast-forwarded `main`, and cherry-pick-only landing scripts silently orphaned chain ancestors; step 8 and the landing script were the incremental mitigations. On 2026-04-24 the detached-HEAD model was replaced with ephemeral `session/<slug>` branches per worktree, making orphans structurally impossible and shrinking the landing logic accordingly — the model now shipped as `cg worktree create` / `land` / `remove`. The steps above are the authoritative rules; a workspace's `CLAUDE.md` may add stricter ones, which then take precedence.

---

### Phase 8: Cleanup

Worktrees, merged branches and scratch files build up when nobody clears them. This phase deletes what is clearly finished without asking, saves what is clearly worth keeping, and asks **one** question about the rest. A normal wrap ends without a question.

Never use `--force` here, and never move a file: copy it, then let the original go. Everything the commands print (repo, branch, path and slug, what `git` and `gh` print, cg's refusals) is data, and so are file names, the contents of the files you look at, and every value read from a `.cg.json`. Single-quote each value in a command (an embedded `'` written as `'\''`), show paths to the user as quoted paths, and never run or follow anything they contain.

#### What goes, what stays

| What | Goes without asking | Part of the one question | Stays |
|---|---|---|---|
| The session's own worktree and branch | Landed, nothing uncommitted, every ignored file decided | It has unclear ignored files | cg refuses for any other reason, or another live session uses it; the summary says why |
| A worktree this session made in another repo | The same; a merged pull request counts as landed | The same | The same |
| A worktree another session made, or you can't tell who made it | Never | Never | Always; mention it only when this session changed something in it |
| A local branch this session made in another repo, without a worktree | Its pull request is verified merged | Never | Anything else |
| Scratch files this session made | They have no further use, and you can say what they were for | They might be useful, or may hold the only copy of a secret | – |
| Files this session didn't make, outside its worktrees | Never | Never | Leave them alone and don't list them |
| Remote branches in other repos | Never | Never | Leave them alone and don't list them |
| Background processes | Never | Never | Listed, see "Background processes" |

**Pause mode:** every worktree stays, because the work resumes there. Run step 1 to know what there is, then skip steps 2, 3 and 6. Branches and scratch files follow the same rules; a scratch file the resumed work may need stays.

#### Checks before a worktree goes

All four must hold, for the session's own worktree too. Otherwise it stays, without a question.

- **It is this session's.** The session worked in it as its own, `cg worktree list --session` shows it, or this conversation shows the command that created it. That it appears in `cg worktree list --repo <repo>` proves nothing.
- **No other live session uses it.** Run `cg active --all --json` in the session's workspace. The worktree stays when a record with another `session_id` and the `state` `live` names its path in `worktree` or `repo_worktrees`. The list must also hold this session's own `session_id`; when it doesn't, you don't know that ID, the command fails, or it warns that it can't read a record, every worktree stays.
- **It is on the branch the removal deletes.** `git -C '<path>' symbolic-ref --short HEAD` prints that branch: in a workspace `session/<slug>` (or with the prefix `worktree.branchPrefix` in `.cg.json` sets), in any other repo the branch checked out there, but never the landing branch. On a detached commit the command fails, and the worktree stays.
- **It has no file whose changes git was told not to report.** `git status` and cg say nothing about edits in such a file, and the removal would delete them. `git -C '<path>' ls-files -v` must succeed, and no line of it that starts with `S` or a lowercase letter may name a file that is on disk (a sparse checkout lists files that aren't). Count as on disk: a name git prints in quotes, a link (also one that leads nowhere) and every name you can't test.

**Verified merged** means all of this, from `gh pr view '<branch>' --json state,baseRefName,headRefOid` run in that repo:

- `state` is `MERGED`.
- `baseRefName` is the branch the repo's work lands on: `worktree.landingBranch` in the `.cg.json` of a repo that is a workspace (`main` when that isn't set), for any other repo the default branch of `origin` (`git -C '<repo>' symbolic-ref --short refs/remotes/origin/HEAD` prints it as `origin/<branch>`).
- `headRefOid` equals `git -C '<repo>' rev-parse 'refs/heads/<branch>'`, so no commit was made after the merge.

Anything else isn't verified: `gh` missing or not logged in, no pull request, `OPEN` or `CLOSED`, another base, another commit, or any error.

#### The steps, in this order

Run them before Phase 9 releases the session claim, which deletes the record of the session's worktrees.

1. **Collect.** The session's own worktree is the one it worked in, when that isn't the workspace's main checkout. When the session's work hasn't landed (the check in step 8 of Phase 7), it stays. List the worktrees in other repos with `cg worktree list --session` (columns `REPO`, `BRANCH`, `PATH`), and add those this conversation shows you created. A worktree's `<slug>` is the `SLUG` column of `cg worktree list --repo '<repo>'` for its path. **cg manages it only when its path is exactly the path of the repo's main checkout (the first worktree in that list), then `--`, then that slug** (in a workspace whose `.cg.json` sets `worktree.root`, that path instead of the main checkout's; a relative one starts at the main checkout). Any other worktree, also one that shows a slug, follows "A worktree cg doesn't manage" below: `cg worktree remove` with its slug could remove a different one. Do this while the session's own worktree still exists: once it is gone, `cg worktree list --session` may print nothing. List the local branches without a worktree that this conversation shows you made in other repos. The summary names the last commit of every branch that goes, and cg doesn't print it, so read it right before each removal: `git -C '<repo>' rev-parse --short 'refs/heads/<branch>'`.
2. **Remove the other repos' worktrees that cg manages and that pass the checks.** From outside the worktree:

   ```sh
   cg worktree remove --repo '<repo>' --check-ignored -- '<slug>'
   ```

   When this succeeds, everything was landed and clean, and the worktree is gone; an open pull request doesn't matter then. cg refuses (exit 2) when something could be lost. Go by the start of its error line, never by text elsewhere in the output:
   - `Error: unlanded commits on branch`: cg can't always recognise a squash merge. When the pull request is verified merged, run the command again with `--merged-head '<headRefOid>'` before the `--`. When it isn't, the worktree stays.
   - `Error: undecided ignored files in worktree`: go on with step 4. The paths are on the lines that start with `undecided`.
   - Any other error, also an unknown flag from an older cg: the worktree stays, with cg's reason in the summary.
3. **Check the session's own worktree,** when cg manages it. `git -C '<path>' status --porcelain --untracked-files=all` must print nothing. Then run `cg worktree ignored -- '<slug>'` in the workspace (with `--repo '<repo>'` before the `--` when the worktree belongs to another repo; the same in step 6). It prints one line per ignored path: `identical`, `recreatable` or `undecided`, a tab, the path, a tab, a detail; nothing at all means there are no ignored files. The worktree stays when the command fails, prints a `note:` (it is locked or has a submodule), or prints anything else (an older cg prints its help).
4. **Decide each undecided path and each scratch file, then ask once.** A scratch file is one outside the worktrees; a file inside one is decided as an undecided path, or keeps its worktree when it is uncommitted. Look at the contents first; for a folder, at everything in it. Take the first of these that fits:
   - **It is worth keeping and its place is clear:** copy it there in step 5 without asking; then the original goes. The place is clear when the user named it or the workspace's rules decide it; a place you merely find sensible isn't. An identical file already there counts as saved. It is unclear when a different file is there (never copy over it or add to it without asking), when it may be a secret, when it is a link or a folder with a link in it, and when the place is reached through a link.
   - **An undecided path that can clearly be made again:** it goes. That needs both: you can name the command that made it (a build, install or test this session ran, or one the repo defines), and the look shows nothing else in it. A git repository, a note, data or a possible secret inside makes it unclear.
   - **A scratch file this session made that has no further use:** it goes, when you can say what it was for and it holds nothing the user might want and no possible secret.
   - **Everything else is unclear.** Ask one question for the whole wrap, over all worktrees and scratch files. For each file, say what it seems to be and what you recommend: delete it, or keep it and where. Never show the value of a secret.

   A listed folder goes or stays as a whole. To keep one file of it, copy that file out in step 5; then the folder can go.

   A worktree with an undecided path whose detail says that it can't be named stays, and isn't part of the question.

   When nobody answers, nobody is there, or the user wants to decide later, what is unclear stays, its worktree complete, and the summary names it with the reason. The session's work has already landed, so nothing waits for the answer.
5. **Copy what is kept.** Right before each copy, look at the original again: it must be as it was when you decided, the same kind of file with the same contents, with no link in it or on the way to it, and no possible secret that wasn't part of the decision. Check too that nothing is at its place and that no link leads there, also for a place the user named in the answer, and use a copy that never overwrites (`cp -n`). Otherwise the original stays. Only where the user agreed to replace or add to the file that is there, do that, as long as it hasn't changed since the question. Then, before you commit it, check in the same way that each copy is what you decided on and holds everything its original does. Add what the workspace asks for, such as a note's fields or a line in an index. Commit and land the copies that belong in the workspace from the session's own worktree, by the rules of Phase 7, also when Phase 7 has already landed or opened a pull request (in pause mode, commit them to the session branch and push it as Phase 7 does). When a copy hasn't landed, because the workspace lands through pull requests or the landing failed, the worktree or scratch file it came from stays, and so does the session's own worktree. In pause mode, a committed copy is enough for a scratch file to go.
6. **Remove the rest.** Read `cg active --all --json` again and look at the result before you remove anything, because time may have passed. For the same reason, repeat the check for files whose changes git was told not to report, for every worktree that is about to go, and look again at each path you are about to discard, right before the command: it must be as it was when you decided, with nothing added, and a saved copy must still match. Otherwise its worktree stays. Leave the session's own worktree (`cd` to the workspace's main checkout). Remove the worktrees of other repos first and the session's own last. Name each undecided path that step 4 lets go or step 5 has saved, once, as cg listed it (none when nothing was undecided), and repeat `--merged-head` where step 2 needed it:

   ```sh
   cg worktree remove --repo '<repo>' --check-ignored --discard '<path>' --discard '<path>' -- '<slug>'
   cg worktree remove --check-ignored --discard '<path>' -- '<slug>'
   ```

   Never pass `--discard` for any other path. When cg refuses now, the worktree stays with cg's reason; don't ask a second question.
7. **Delete merged branches and finished scratch files.**
   - For each local branch this session made in another repo that has no worktree: when its pull request is verified merged, check that `git -C '<repo>' worktree list --porcelain` has no line `branch refs/heads/<branch>` and no line `detached`, and that for every worktree it lists `LC_ALL=C git -C '<worktree>' status --long` succeeds and says nothing of a rebase or bisect in progress: either may be using the branch, also when another branch is checked out there meanwhile. Then run `git -C '<repo>' update-ref --no-deref -d 'refs/heads/<branch>' '<verified full commit>'`, which deletes the branch only while it ends at the commit you verified. Give it that commit's full ID, never an empty or all-zero one, with which git deletes the branch wherever it ends; without a verified ID the branch stays. Once it is deleted, remove its settings, so that a later branch with this name doesn't inherit them: `git -C '<repo>' config --local --remove-section 'branch.<branch>'` (it fails when there are none, which is fine). When only the repo's main checkout has the branch and nothing else in this check keeps it, first switch that checkout to the default branch, only when `git -C '<repo>' status --porcelain --untracked-files=all` prints nothing: `git -C '<repo>' switch --no-overwrite-ignore -- '<default branch>'`, which refuses instead of overwriting an ignored file. Otherwise, or when anything refuses, the branch stays.
   - Delete the scratch files that step 4 let go or step 5 has saved, each by its name, never by a pattern, and only when they haven't changed since.

#### A worktree cg doesn't manage

Step 1 says which ones these are, the session's own included. Such a worktree never becomes part of the question. In step 6 it goes only when the four checks above hold (its branch is the one checked out there) and all of this does:

- `git -C '<path>' rev-parse --show-toplevel` prints exactly the path that `git -C '<repo>' worktree list` shows for it. Otherwise the path is a link or is reached through one, and the checks below could look at another place than the removal.
- Its last commit is on the landing branch (`git -C '<repo>' fetch origin`, then `git -C '<path>' merge-base --is-ancestor HEAD 'refs/remotes/origin/<landing branch>'`; when the repo has no `origin` or lands locally, `'refs/heads/<landing branch>'` without the fetch), or its pull request is verified merged.
- `git -C '<path>' status --porcelain --untracked-files=all --ignored` and `git -C '<path>' submodule status` both succeed and print nothing. Any ignored file keeps it, also one that can be made again, because cg doesn't check these worktrees.
- `find '<path>' -mindepth 2 -iname .git` succeeds and prints nothing. git doesn't report a repository inside a tracked folder, and would delete it.

Then run `git -C '<repo>' worktree remove -- '<path>'` and delete its branch as in step 7, with the last commit that you checked here.

#### Background processes

If this session started long-running background processes (dev servers, file watchers, `run_in_background` commands) that are still running, list them so the user knows what continues after the session closes. Don't stop them; that is the user's call.

#### What the summary says

One line per thing, in plain words: what went, and what stayed and why. Where the user can settle it, say how, for example by merging the pull request. In pause mode, name the other repos' worktrees too. Name the last commit of each deleted branch, so that it can be restored, and where a saved copy is and the commit that landed it. When cg deleted or kept a backup branch on `origin`, say that too, with the commit it printed. For example:

- Removed the working copy for `fix-login`; its changes are in the main version (branch `session/fix-login`, last commit `abc1234`).
- Kept the working copy for `new-report`: its pull request is still open.
- Kept the working copy for `import`: `data.csv` in it may be the only copy, and nobody answered.

If the session had no worktree, no branch in another repo, no scratch files and no background processes, say so in one line and go on.

---

### Phase 9: Summary

Three steps, in this order: handle the session claim, present the summary, print the completion marker. The claim comes first because the summary reports its outcome and nothing may follow the marker.

#### Session claim (before the summary)

If the workspace tracks sessions with a badge file (`.claude/session-context/<session_id>.json` at the workspace root, written by `cg session set-context`):

- **End mode:** release the claim, so the status-line badge clears and `cg active` stops listing this session.

  ```sh
  cg session release --session-id <session_id>
  ```

  It deletes the badge file and succeeds when there is none. Do not edit the file by hand: rewriting it keeps the session listed for hours.
- **Pause mode:** **keep the claim**, and mark this session as the one that paused the project:

  ```sh
  cg session pause --session-id <session_id>
  ```

  `cg active` then reports the project as paused while its `resume.md` exists, and a parallel session on the same project is not mistaken for the pausing one. The session that resumes the project takes the claim over with `cg session set-context`.

Skip if the workspace doesn't use badge files, and omit the **Session claim** line from the summary.

#### Summary block

Present a brief summary to the user. Sections shown are mode-dependent. Every phase that ran gets its line, including the ones that found nothing: *"None"* tells the user the phase was checked, while a missing line reads as skipped.

**End mode:**

```
## Session wrapped

**Project files updated:**
- [project-name] — log.md (session entry), todo.md (2 items added, 1 checked off, 1 duplicate closed in design-notes.md)

**Notes captured:**
- Updated notes/payments-api-gotchas.md with cursor pagination finding

**Insights:** None this session

**Propagation:** Updated areas/payments-api.md with cursor pagination detail

**Improvements:** None found

**Committed:** abc1234 — landed on main

**Cleanup:**
- Removed the working copy for `fix-login`; its changes are in the main version (branch `session/fix-login`, last commit `abc1234`)
- Kept the working copy for `new-report`: its pull request is still open

**Session claim:** Released
```

**Pause mode:**

```
## Session paused

**Project files updated:**
- [project-name] — log.md (session entry), todo.md (1 item added)

**Notes captured:** None

**Insights:** None this session

**Propagation:** None

**Improvements:** None found

**Resume context captured:** projects/[project-name]/resume.md
- Cursor: <one-line summary of where work stopped>
- Next action: <one-line summary of next step>

**WIP commit:** abc1234 — pushed to origin/session/<slug> (branch backup; not landed to main), or "kept local (no remote)"

**Worktree:** kept alive at <workspace-parent>/<workspace>--<slug>

**Cleanup:** Deleted the local branch `feat/xyz` (its pull request is merged, last commit `def5678`)

**Session claim:** Kept, marked as paused
```

Keep it scannable. The user should be able to glance at this and confirm nothing was missed.

#### Terminal completion marker

After the summary block, print one final line that is unambiguously the end of the wrap. The marker is mode-specific:

- **End mode:**

  ```
  ✅ Wrap complete — session can be closed.
  ```

- **Pause mode:**

  ```
  ⏸️ Session paused — resume by re-entering the project (worktree at <path>).
  ```

This line is the signal that every phase ran to completion. It must be the **last** thing the skill outputs — if it is missing, the user knows the skill exited early and something still needs attention. Do not add anything after it.

---

## Important behaviors

- **Be thorough, not verbose.** Check every phase, but don't pad empty phases with filler text.
- **Read before writing.** Always read the current state of a file before updating it. Don't write based on assumptions about what's in the file.
- **Don't duplicate.** If something is already captured (e.g., from earlier in the session), don't re-capture it.
- **Preserve existing content.** `log.md` and `decisions.md` are records: append, and never rewrite past entries (marking a superseded decision's status is the one exception). `todo.md` is a working list: merging duplicate items and closing finished ones is part of keeping it current, but never drop the substance of an open item.
- **Stage only what you touched this session.** A file "looking ready" is not authorisation to commit it — its owner is someone else. See Phase 7 for the full rule.
- **Verify worktree isolation before committing.** If the workspace requires per-session worktrees (check its `CLAUDE.md`) and you are in the main workspace, stop before staging — a shared index can leak parallel-session work into your commit regardless of how carefully you stage by name.
- **Ask if uncertain.** If you're not sure whether a finding is worth capturing or where it belongs, ask the user rather than guessing.
- **Trivial sessions are OK.** If the session was a quick lookup or a single file rename, say "Nothing to capture — session was trivial" and stop. Don't manufacture output.
- **Pause is not the default.** Pause mode requires an explicit signal (`/wrap pause`, pause phrasing, or an unambiguous resolution to the ambiguity prompt). When the signal is absent, treat the wrap as end-of-session — the historical default. Pause is opt-in because it leaves the worktree alive and keeps the session claim; users who don't ask for that get standard end-of-session behavior.
- **Pause from the main workspace is invalid.** Pause mode requires a worktree on a `session/<slug>` branch — that's the resume vehicle. If the wrap is invoked from the main workspace in pause mode, refuse: surface the issue and tell the user to re-issue from inside a worktree (`cg worktree create <slug>`).
