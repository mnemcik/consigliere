---
title: "Analysis — date-bound follow-ups live as todo lines nobody reads on the due date (#138)"
created: 2026-11-30
item: "https://github.com/mnemcik/consigliere/issues/138"
size: full
verdict: needs clarification (owner decisions 1-11)
---

# Analysis — date-bound follow-ups live as todo lines nobody reads on the due date (#138)

- **Item:** https://github.com/mnemcik/consigliere/issues/138 (Priority High since 2026-11-30, owner's decision on the
  issue: one-off **and** recurring reminders are in scope)
- **Size:** full (several decisions, a new extension, something that runs outside sessions)
- **Status:** analysis only, waiting on the owner. No spec, plan or code.
- **Evidence base:** consigliere `origin/main` at `d960fce` (2026-11-30); cg-extensions `origin/main` read
  2026-11-30; one maintainer workspace read 2026-11-30 (counts only, nothing private quoted); docs read 2026-11-30:
  - Claude Code: https://code.claude.com/docs/en/routines.md, https://code.claude.com/docs/en/desktop-scheduled-tasks.md,
    https://code.claude.com/docs/en/remote-control.md, https://code.claude.com/docs/en/hooks.md,
    https://code.claude.com/docs/en/statusline.md
  - Google Calendar API events: https://developers.google.com/workspace/calendar/api/v3/reference/events
  - Home Assistant: https://www.home-assistant.io/integrations/local_calendar/,
    https://www.home-assistant.io/integrations/google/, https://www.home-assistant.io/triggers/webhook/
  - launchd: https://keith.github.io/xcode-man-pages/launchd.plist.5.html (`StartCalendarInterval`)
  - Obsidian Tasks: https://publish.obsidian.md/tasks/Getting+Started/Dates,
    https://publish.obsidian.md/tasks/Getting+Started/Recurring+Tasks,
    https://publish.obsidian.md/tasks/Getting+Started/Task+Dependencies,
    https://publish.obsidian.md/tasks/Reference/Task+Formats/Dataview+Format

## Question

A workspace's follow-ups that can only happen on a later date ("on or after <date>: delete the rollback copy",
"check the job after its first run", "every month: download the meter data") are written as todo lines in the
owning project. Nothing reads those dates, so a follow-up happens only if someone opens that project's `todo.md`
around the right day, and a recurring duty has nowhere to live at all. It affects every workspace owner who tracks
date-bound work, and the agent sessions that could remind them but only see their own project.

This is a **"how"** item: the owner has settled *whether* (Priority High, both kinds in scope). The questions are what
a reminder is, where it lives, what checks it, how it reaches the owner when no session is open, and how it ships.

## Current state (evidence)

**cg has no notion of a due date.** `git grep -niE "remind|due date|on or after|recurr"` over `templates/`, `docs/`,
`cmd/`, `internal/`, `README.md` and `EXTENSIONS.md` at `d960fce` finds only unrelated hits: the update notice's
`cg update snooze --major` (`docs/auto-update.md:26`), "recurring duty" for standing projects
(`templates/notes/project-structure.md:46`, `README.md:197`, `cmd/init.go:703`) and a hypothetical `pr-reminder.sh` in an
`EXTENSIONS.md` example (`EXTENSIONS.md:156`). Standing projects (`## Standard to Maintain`) name a recurring duty
but carry no cadence or date (`templates/notes/project-structure.md:46-55`).

**What cg already gives an extension** (`EXTENSIONS.md`):

- `commands` (`cg <name> …` served by the extension's binary, manifest v2, `EXTENSIONS.md:164-207`), `hooks` on any
  Claude Code event, including `SessionStart` with a `matcher` (`EXTENSIONS.md:126-162`), `claude-md-sections`,
  `notes`, `templates`, `skills`.
- No contribution point for the status line: the workspace's `.claude/statusline.sh` execs `cg session statusline`
  (`templates/workspace/.claude/statusline.sh:7`), and its only hook-in is the workspace's own `statuslineUpstream` command
  (`cmd/init.go:436-472`).
- Claude Code adds a `SessionStart` or `UserPromptSubmit` hook's stdout to Claude's context
  (https://code.claude.com/docs/en/hooks.md, "exit code 0").

**A precedent for parallel sessions.** The `shopping` extension (cg-extensions `shopping/README.md`) faced the same
"parallel sessions write one list" question and chose one file per item with a random id, views computed on read,
no index file. Its rule: purchases go in the shared list, **never in a project's `todo.md`**.

**Evidence that the problem is real (one maintainer workspace, 2026-11-30).** Counted by hand from a grep of open
checklist lines in `projects/*/todo.md` (98 projects) whose action is tied to a date ("on or after", "≥ <date>",
"review by", "<weekday> <date>: check …"); dates that only record when something happened were excluded:

| What | Count |
|---|---|
| Open one-off date-bound lines | 15, in 9 projects |
| Of those, due date already passed | **10, in 5 projects**, overdue by 2 to 52 days (5 of them by more than two weeks) |
| Due in the next 4 weeks | 4 |
| Open lines describing a **recurring** duty (weekly, monthly, every January) | 4, one of which literally asks the owner to "set a monthly reminder" |
| Recurring-review idea with no cadence decided | 1 (open since 2026-06) |
| One-off home-automation automation built to remind of one recurring check | 1 (the workaround the issue describes) |

Some of the 10 may be done but never ticked; either way nobody came back to the line on its date, which is the
problem. The classification is by hand: **assumption (high)** that the counts are within ±2.

**Ways to reach an owner outside a session.** The owner's own setup was checked privately: they already receive
phone pushes from a self-hosted home-automation system, and a calendar is reachable through a Claude connector but
on a different account than the one reminders would belong to (write access not verified). The generic facts:

| Channel | Reaches the phone with no session open? | Evidence |
|---|---|---|
| Home Assistant webhook trigger | An HTTP POST starts an automation (e.g. a phone push); no token, the webhook ID is the secret; `local_only` defaults to `true` | https://www.home-assistant.io/triggers/webhook/ |
| Google Calendar | A popup/email reminder at a set offset; events support RRULE recurrence and up to 5 reminder overrides of 0–40320 min | Calendar API events reference |
| Claude mobile push | Only "when Remote Control is active", i.e. while a session runs | remote-control.md |
| Claude cloud scheduled tasks | Run with the laptop closed, clone private repos, once or on cron (≥ 1 h); **no documented push or email**; can act through connectors written into the prompt | routines.md, desktop-scheduled-tasks.md |
| Claude Desktop scheduled tasks | Only while the app is open and the computer awake | desktop-scheduled-tasks.md |
| macOS `launchd` | A `StartCalendarInterval` job missed during sleep runs "the next time the computer wakes up" (cron skips it) | launchd.plist(5) |
| GitHub Actions `schedule` in the workspace repo | Runs on GitHub with no machine of the owner's awake; can call a push service or open/assign an issue (a GitHub notification) | **assumption (high)**, GitHub's documented `schedule` event; not re-read for this analysis |

The owner has already moved some phone pushes to digests to cut their volume: **assumption (high)** that the owner
prefers one digest over a push per item.

**An established line format exists.** Obsidian's Tasks plugin marks a todo line with `📅 YYYY-MM-DD` (due),
`🔁 every …` (recurrence, `when done` makes it relative to completion), `✅ YYYY-MM-DD` (done), `🆔 <id>`
(documented with task dependencies, which arrived in Tasks 6.1.0); on completing a recurring task it ticks the line and inserts the next occurrence as a new line
(Tasks docs, Dates, Recurring Tasks, Task Dependencies). A Dataview-style form exists too (`[due:: …]`,
`[repeat:: …]`, `[completion:: …]`). cg-extensions has an `obsidian` extension that makes a workspace an Obsidian
vault; it doesn't touch tasks today (`obsidian/README.md`).

**Recon checked:** consigliere templates, docs, commands and `EXTENSIONS.md` (no reminder support); cg-extensions
(`shopping` as the concurrency precedent, `live-runs`, `obsidian`; no reminder extension); the extension registry
(no reminder extension); the owner's installed plugins and skills (`/schedule`, `/loop`: session-bound or cloud,
nothing workspace-aware); the owner's marketplace (nothing); the maintainer workspace's todo files, the two related
ideas, and its notes on live runs and notifications; external: Claude Code scheduling and push, Google Calendar,
Home Assistant calendar/webhook, launchd, Obsidian Tasks. Not checked: Todoist and other task apps (not in the
owner's tool set; a third-party store is out of scope for a git-based workspace).

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes: dated lines exist and nothing in cg reads them | grep at `d960fce`; 15 open dated lines, 10 overdue |
| Is the expected behaviour right? | Yes: the owner wants to be reminded, one-off and recurring | owner's priority comment on #138 |
| Is it still current? | Yes, and growing: the overdue lines are from the last two months | counts above |
| Is it the right problem? | Partly: the dates aren't machine-readable **and** nothing reaches the owner; fixing only one leaves the other | — |

**Verdict:** valid. Two halves, both needed: (a) a due date a tool can read, without a second copy of the task;
(b) a check that reaches the owner when no session is open, and keeps reaching the owner while an item stays overdue.

## Options

### Recommended — the todo line is the reminder; a `reminders` extension reads it, surfaces it in sessions and sends a daily digest

- **What:**
  1. **Record.** A reminder is an ordinary todo checklist line in the owning project's `todo.md` with a due marker
     in the Obsidian Tasks emoji format: `- [ ] Delete the rollback copy 📅 2026-12-07`, recurring
     `- [ ] Review the backups 🔁 every month 📅 2026-12-05`. Owner = the file's project (and its areas). Status =
     the checkbox (`[ ]` open, `[x]` done with `✅ <date>`, `[-]` cancelled). Snooze = move the `📅` date. Date only,
     no time of day. The link back to the source is trivial: the reminder **is** the source line. No second copy
     of the task, so nothing to keep in sync (the DRY question in the issue).
  2. **Commands** (`cg remind …`, manifest v2): `list` (due, overdue, coming up, across projects; computed on read),
     `done <ref>` (ticks it; for a recurring line inserts the next occurrence, Tasks-compatible), `snooze <ref> <date|+Nd>`,
     `digest` (what is due or overdue today, for a notifier), and `lint` (open lines with a date in prose but no `📅`,
     the "on or after" lines of today, and duplicate open occurrences of the same recurring line).
  3. **In session.** A `SessionStart` (`startup`) hook prints a short due/overdue list into the context, so the agent
     can tell the owner at the start of any session, whichever project it works on.
  4. **Outside sessions.** A daily digest: an OS scheduler entry (launchd on macOS, a systemd timer or cron on
     Linux, Task Scheduler on Windows) runs `cg remind digest` against the workspace's **landed** state and hands
     the result to a **notify command the workspace configures** (any shell command reading the text on stdin).
     Nothing due: nothing sent. An overdue item is in every digest until it is done, snoozed or cancelled: that
     repetition is what a one-time calendar popup lacks. Each run records its time; when the last run is older than
     about two days, the session hook (point 3) says so, so a dead scheduler can't pass for "nothing due". Where
     the stamp lives depends on the runner (a local file for a local scheduler; the workflow's run history, read
     with `gh`, for a GitHub Actions runner, cached so a session start makes no network call each time; a failed
     refresh keeps the cached stamp, so it still ages into a warning, and with no stamp ever read the hook says
     "digest status unknown"): a spec detail that follows decision 9. For this
     owner: a webhook into the home-automation system they already get pushes from.
  5. **Ships as an extension** in cg-extensions (`cg extension install cg/reminders`), with a `claude-md-sections`
     rule ("a date-bound follow-up gets a `📅` date on its todo line; never only a date in prose") and a note.
- **Why this shape:**
  - **DRY:** the task stays where its project context is. A separate store would duplicate the task or leave a
    pointer line in `todo.md` that can drift from it.
  - **Parallel sessions:** no shared file; a session edits the lines of the project it works on, as today; the
    digest only reads. Conflicts are the same as for any two sessions editing one `todo.md` line. **The cost:**
    the session hook lists every project's reminders, so the owner will want to tick or snooze project X's line
    from a session working on project Y. That edits X's `todo.md` in Y's worktree while X's own session may edit
    it too (`done` on a recurring line also inserts a line): the cross-session write that `shopping`'s one file
    per item avoids. A line conflict is resolvable by hand, never silent data loss; whether `done`/`snooze` on
    another project's line is allowed or only queued for that project is decision 6.
  - **Recurring:** the same line format; a standing project (`## Standard to Maintain`) gets its cadence as a
    `🔁` line, which it lacks today.
  - **Interop:** the format is readable as plain text and by Obsidian Tasks out of the box, which matters because
    cg already has an Obsidian extension.
- **Trade-off:**
  - Only items with a todo line can be reminders. An area- or idea-level reminder needs its file scanned too, or a
    project to hold it (a spec setting: which files are scanned).
  - Emoji markers in a markdown line are less obvious to a human editor than a YAML field; the `lint` command and the
    CLAUDE.md rule carry that.
  - The digest depends on a machine that runs the scheduler: a laptop asleep for days sends nothing until it wakes
    (launchd runs the missed job on wake; cron would skip it).
  - Date only: "check at 19:25" can't be expressed; the digest's time is the reminder time for everything.
- **Wrong choice when:** reminders need exact times of day, or must fire with no machine of the owner's running at
  all (then a calendar or a cloud job is the store or the runner), or most reminders have no owning project.
- **Rabbit holes:**
  - The full Tasks grammar (start/scheduled dates, priorities, dependencies, every recurrence phrase): support
    `📅`, `🔁 every N day|week|month|year` (+ weekday and `when done`), `✅`, `🆔` and leave the rest untouched.
  - Rewriting lines in place (`done`, `snooze`) without disturbing the rest of `todo.md`.
  - Reading "landed" state: with remote landing, fetch and read `origin/main` without touching a working tree; with
    local landing, read local `main` (`docs/cg-subcommands.md:116-158`).
  - A notifier zoo (ntfy, Pushover, email, Slack): ship one notify-command hook and document two examples, nothing more.
  - A calendar mirror (see Alternative B): a later add-on if wanted, not v1.

### Alternative A — one file per reminder, the `shopping` pattern (runner-up)

- **What:** `reminders/<date>-<slug>-<hex>.md` with YAML frontmatter (`title`, `due`, `repeat`, `project`, `areas`,
  `status`, `source`), `cg remind add/list/done/snooze`, the same hook and digest as above.
- **Trade-off:** clean structured fields, area- and idea-level reminders free, proven conflict-free by `shopping`'s
  tests. But the task now lives in two places: either the project's `todo.md` keeps its line and the reminder
  duplicates it (drift), or the line moves out and the project's todo no longer shows its own follow-ups. A
  reminder file can't be ticked from Obsidian or an editor as a todo.
- **Wrong choice when:** most reminders belong to a project's todo, as all 15 counted today do.
- **Rabbit holes:** keeping a `source` link valid when the todo line is edited or moved.
- **Wins instead if:** the owner wants reminders that are not project work (personal dates, renewals) as the main
  use, or wants structured fields (time of day, notify channel per reminder) the line format can't carry well.

### Alternative B — a calendar is the store (Google Calendar or Home Assistant calendar)

- **What:** each reminder is a calendar event (RRULE for recurring, a popup reminder), created by the agent through
  a calendar tool; the workspace keeps at most a link.
- **Trade-off:** nothing to run, phone alerts at an exact time, recurrence native. But: the reminder leaves git and
  the workspace (not visible to other tools or to sessions without the connector); a popup fires once, so an
  overdue item silently disappears again (today's failure); cg can't own a calendar API credential, so it works
  only through an agent's connector. For this owner the connector is on a different account than the one
  reminders would belong to, and write access to the right calendar is unverified.
- **Wrong choice when:** the point is to stop losing overdue items, and to keep one source of truth in the workspace.
- **Wins instead if:** exact-time alerts matter more than repetition, and the owner accepts the calendar as the
  source of truth. As a one-way **mirror** of the recommended format it can be added later.

### Alternative C — smallest thing that works: session-start surfacing only

- **What:** points 1–3 of the recommendation (format, commands, hook), no digest outside sessions.
- **Trade-off:** no scheduler, no credential, works on every platform. But it reaches the owner only when they
  start a session, and only through the agent mentioning it; headless and orchestrated sessions get it too (noise
  there, see Hidden constraints).
- **Wins instead if:** the owner starts an interactive session every day anyway and doesn't want any process
  outside Claude Code. It is also the natural **first milestone** of the recommendation.

**Do nothing:** not credible: 10 overdue items in one workspace, and the owner raised it to High.

**Other runners for the digest** (instead of a local OS scheduler) were considered; they change where decision 9
runs, not the recommendation:

- **A scheduled GitHub Actions workflow in the workspace repo:** runs with no machine of the owner's awake, reads
  landed `main` natively (only for workspaces that land to `origin`; with local landing, landed work may never be
  pushed and the digest would be stale), needs no SSH agent and no Claude plan usage. It can notify through a push service, or by
  opening or assigning an issue (a GitHub notification). It works only for a workspace with a GitHub remote, puts
  the notifier secret in the repo's Actions secrets, and a webhook into a home network must be reachable from the
  internet. Wins over the local scheduler if the owner's machine is often off or asleep for days.
- **A Claude cloud scheduled task:** runs with the laptop closed and can clone a private repo, but has no
  documented way to notify (routines.md), would need the notifier secret in the cloud environment, and spends plan
  usage daily on what a script does. Dominated by the Actions workflow.

## Hidden constraints

- **Headless and orchestrated sessions.** A `SessionStart` hook fires in `claude -p` runs and author sessions too
  (its matchers are `startup|resume|clear|compact|fork`), where a reminder list is noise in the context. Whether a
  hook can tell a headless run from an interactive one is **not verified**: the hook input documented in hooks.md
  has no such field. If it can't, the extension needs a signal from core (e.g. an environment variable that
  `cg live run` or the session launcher sets), which would make decision 10's "core unchanged" a small core
  change. The fallback without one: the hook prints one short line, not the list.
- **Credentials.** The notify command may need a secret (a webhook ID is one). It must never be in the repo or the
  extension's config in git; the workspace's credential rules apply.
- **A scheduler can't unlock things.** A launchd job runs with no one at the keyboard: an SSH agent that needs
  unlocking can make `git fetch` fail. The digest must then read the last local state and say it's stale, not stay
  silent: a silent failure here is the problem again. A scheduler entry that stopped running at all (unloaded,
  broken by an update, `cg` not on its `PATH`) is caught by the last-run check in point 4.
- **Which workspace a scheduled run serves.** Outside a session there is no session environment telling `cg`
  which workspace it is; the scheduler entry has to name the workspace path and a `PATH` that finds `cg`. Spec detail.
- **Webhook reachability.** Home Assistant's webhook trigger is local-network-only by default; a laptop away from
  home can't reach it unless the owner allows internet access for that webhook. An owner setting, documented in the
  note; it decides only how this owner's notifier is wired.
- **Platforms.** The extension can't install a scheduler entry the same way on macOS, Linux and Windows. Printing
  the entry (or installing it on macOS/Linux and documenting Windows) is a spec call; `cg remind` itself must work
  on all three (CONTRIBUTING "Supported platforms": no shelling out to Unix tools from Go; the shopping extension's
  binary is bash, which needs Git Bash on Windows).
- **Reversibility.** High: lines with `📅` stay valid markdown if the extension is removed; the scheduler entry is
  removable; nothing migrates data.
- **Migration.** Existing prose-dated lines keep working as plain todos; `lint` lists them; converting them is
  workspace work, not part of the extension PR.
- **Privacy.** Digest text goes to a third-party push service in some setups (Home Assistant's cloud relay, ntfy);
  task titles can be private. The note says so; the digest can send counts only (spec setting).
- **Who else is affected.** Only workspaces that install the extension. Core is untouched, so no `cg sync` impact,
  unless the headless signal above needs a small core change (decision 10).

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Where a reminder lives | **The todo line itself** (in the owning project's `todo.md`), not a separate store (Alt. A) and not a calendar (Alt. B) | open |
| 2 | Line format | **Obsidian Tasks emoji format** (`📅`, `🔁 every …`, `✅`, `🆔`), the supported subset only; not Dataview fields, not a cg-own syntax | open |
| 3 | Time of day | **Date only** in v1; the digest's time is the reminder time | open |
| 4 | Recurring reminders | **`🔁` on the line; `cg remind done` ticks it and inserts the next occurrence** (Tasks behaviour, `when done` supported); a standing project's cadence uses it | open |
| 5 | Status and snooze | **Checkbox states** (open / done / cancelled); **snooze moves the date**, no separate state | open |
| 6 | In-session check, and acting on another project's reminder | **A `SessionStart` hook** listing due and overdue items into the context (one line only in headless runs, see Hidden constraints); **`done`/`snooze` may edit another project's line** from any session (a rare line conflict is acceptable), rather than only being queued for that project's next session; `done` on a recurring line checks the line's landed state first, which stops a second session that runs later; two unlanded sessions ticking the same line at once is the accepted rare line conflict (a rebase conflict, or two next lines that `cg remind lint` flags as a duplicate) | open |
| 7 | Out-of-session check | **A daily digest** of due + overdue, run by a scheduler, repeating overdue items daily until done/snoozed, silent when nothing is due; **the session hook warns when the last digest run is older than about two days** | open |
| 8 | How the owner is reached | **A notify command the workspace configures** (stdin text); for this owner, **a webhook into the home-automation system that already pushes to their phone**; the digest sends **titles** by default, counts only as a setting; calendar mirror not in v1 | open |
| 9 | Where the digest runs for this owner | **The owner's own computer via its OS scheduler**; a **scheduled GitHub Actions workflow** if that computer is often off; a Claude cloud task not used | open |
| 10 | Framework or extension | **A cg extension in cg-extensions** (`cg/reminders`, opt-in by `cg extension install`); core unchanged unless the headless signal (Hidden constraints) needs a small core change. #138 then moves to a cg-extensions issue (closed here with a link) | open |
| 11 | Delivery order | **Two milestones:** (1) format + `cg remind` commands + session hook + `lint` (= Alt. C); (2) digest + notify command + scheduler entry | open |

## Review

**Review 1** — `specs/gh-138-dated-reminders/analysis.md` @ `6ec28e4` (content hash a5dd946) · 2026-11-30
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules)
- Tests: not applicable (document)
- Findings: 1 blocker, 4 should-fix, 3 nit → fixed in `6fb5fe9`: owner-specific setup details made generic; headless-hook detection marked unverified with its possible core dependency; cross-project edits named as a cost (decision 6); GitHub Actions runner added (decision 9); dead-scheduler check (decision 7); citation nits. Owner's: none. Rejected: none.
- Builder questions: 6; settled as spec details or folded into decisions 6–8.
- Verified true: cg citations, shopping/obsidian READMEs, Home Assistant webhook, Google Calendar limits, launchd catch-up, Claude Code routines/desktop tasks/Remote Control/hook context.
- Not verified: private workspace counts (taken as stated); GitHub Actions `schedule` facts (not re-read).

**Review 2** — delta `6ec28e4..6fb5fe9` (content hash 15bd049) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 1)
- Findings: 0 blocker, 3 should-fix, 1 nit → fixed in `4e483c0`: where the last-run stamp lives per runner; Actions reads landed `main` only with remote landing; "core untouched" made conditional; OS name dropped from decision 9. Round-1 findings 1–8 confirmed resolved.
- Builder questions: 2; duplicate next occurrence folded into decision 6.

**Review 3** — delta `6fb5fe9..4e483c0` (content hash 4b68c0f) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 2)
- Findings: 0 blocker, 1 should-fix, 2 nit → fixed: the concurrent duplicate-occurrence case named in decision 6 (accepted conflict, `lint` flags duplicates); the Actions last-run read cached and silent on failure; this record. Round-2 findings confirmed resolved.
- Builder questions: 1 (land-time handling), answered by the decision 6 wording.

**Review 4** — delta `4e483c0..736ba72` (content hash 1ddef4d) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 3)
- Findings: 0 blocker, 1 should-fix, 1 nit → fixed: duplicate occurrences added to `lint`'s scope; a failed stamp refresh keeps the cached stamp, "status unknown" when none was ever read. Round-3 findings confirmed resolved.
- Builder questions: 2, answered by those fixes (duplicate matching: spec detail).

**Review 5** — delta `736ba72..1c9a58e` (content hash d7ef169) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 4)
- Findings: none. **Clean.** Round-4 findings confirmed resolved.
- Builder questions: none open (how `lint` matches duplicates is a spec detail).
- Not verified across all rounds: the private workspace counts (taken as stated); GitHub Actions `schedule` notification facts (assumption); a headless indicator further down the hooks reference.

## Verdict

**Needs clarification:** the problem is valid and the recommendation is reviewed clean, but decisions 1–11 are the
owner's. One assumption could change decision 10 (whether a hook can tell a headless run from an interactive one);
the spec checks it first.

## Q→A log

- 2026-11-30 — Q: priority and scope? → A: High; one-off and recurring both in scope (owner, on the issue).
