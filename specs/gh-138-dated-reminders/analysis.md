---
title: "Analysis — date-bound follow-ups live as todo lines nobody reads on the due date (#138)"
created: 2026-11-30
revised: 2026-11-30
item: "https://github.com/mnemcik/consigliere/issues/138"
size: full
verdict: needs clarification (owner decisions 1-13)
---

# Analysis — date-bound follow-ups live as todo lines nobody reads on the due date (#138)

- **Item:** https://github.com/mnemcik/consigliere/issues/138 (Priority High since 2026-11-30, owner's decision on the
  issue: one-off **and** recurring reminders are in scope)
- **Revision 2.** The first version (`d355208`, "the todo line is the reminder") was not decided. The owner asked for
  a revision around a **structured store** that can be queried, sorted, filtered and organised
  ([owner's response](https://github.com/mnemcik/consigliere/issues/138#issuecomment-7291570506)). The evidence and
  most hidden constraints carry over; the recommendation, the alternatives and the decisions are rewritten, and the
  first version's decisions 1–11 are superseded (see the Q→A log).
- **Size:** full analysis; on CONTRIBUTING's scale **L** (several milestones, a new extension, something that runs
  outside sessions)
- **Status:** decided by the owner's direction of 2026-12-01 (see the Q→A log); the spec is [spec.md](spec.md),
  the plan [plan.md](plan.md). This analysis stays as history.
- **Evidence base:** consigliere `origin/main` at `d960fce` (re-checked 2026-11-30, unchanged since version 1);
  cg-extensions `origin/main` read 2026-11-30; one maintainer workspace read 2026-11-30 (counts only, nothing private
  quoted); external docs read 2026-11-30, cited where used.

## Question

A workspace's follow-ups that can only happen on a later date ("on or after <date>: delete the rollback copy",
"check the job after its first run", "every month: download the meter data") are written as prose in todo lines of
the owning project. Nothing reads those dates, so a follow-up happens only if someone opens that project's `todo.md`
around the right day, and a recurring duty has nowhere to live at all. It affects every workspace owner who tracks
date-bound work, and the agent sessions that could remind them but only see their own project.

This is a **"how"** item: the owner has settled *whether* (Priority High, both kinds in scope) and, in the revision
request, set three requirements:

1. **A structured store** for reminders that can be queried, sorted, filtered and organised (todo lines alone are
   "unstructured").
2. **One-off and recurring** reminders.
3. **Reaching the owner when no session is open.**

Candidates the owner named: a versioned SQL database (Dolt) or SQLite; a standard task calendar (CalDAV `VTODO`),
self-hosted or through the home-automation system; structured files (one per reminder); an existing calendar. How the
existing dated todo lines relate to the store (link, migrate, or both) is part of the question.

## Current state (evidence)

**cg has no notion of a due date.** `git grep -niE "remind|due date|recurr"` over `templates/`, `docs/`, `cmd/`,
`internal/`, `README.md` and `EXTENSIONS.md` at `d960fce` finds only unrelated hits: the session-start gate reminder
(`cmd/session.go:595`), "recurring duty" for standing projects (`cmd/init.go:703`, `templates/notes/project-structure.md:46`),
a hypothetical `pr-reminder.sh` in an `EXTENSIONS.md` example (`EXTENSIONS.md:156`) and a test fixture
(`internal/extension/apply_test.go:407`). Standing projects (`## Standard to Maintain`) name a recurring duty but carry
no cadence or date (`templates/notes/project-structure.md:46-55`).

**What cg already gives an extension** (`EXTENSIONS.md`):

- `commands` (`cg <name> …` served by the extension's binary, manifest v2, `EXTENSIONS.md:164-207`), `hooks` on any
  Claude Code event, including `SessionStart` with a `matcher` (`EXTENSIONS.md:126-162`), `claude-md-sections`,
  `notes`, `templates`, `skills`.
- No contribution point for the status line: the workspace's `.claude/statusline.sh` execs `cg session statusline`
  (`templates/workspace/.claude/statusline.sh:7`), and its only hook-in is the workspace's own `statuslineUpstream`
  command (`cmd/init.go:436-472`).
- Claude Code adds a `SessionStart` hook's stdout to Claude's context (https://code.claude.com/docs/en/hooks.md,
  "exit code 0").

**A structured-store precedent already in the extension set.** The `shopping` extension (cg-extensions
`shopping/README.md`) is a structured store in git: one markdown file per item with YAML frontmatter fields
(`title`, `status`, `supplier`, `project`, `needed_by`, …), ids `<date>-<slug>-<6 hex>`, views computed on read
(`cg shop list --by project`), no index file. It chose this shape because parallel sessions in separate worktrees
must add and change items without conflicts, and its test suite checks that two worktrees adding items land cleanly.
Its rule: purchases go in the shared list, **never in a project's `todo.md`**.

**Evidence that the problem is real (one maintainer workspace, 2026-11-30, 98 projects).**

| What | Count | How counted |
|---|---|---|
| Open one-off date-bound lines | 15, in 9 projects | by hand, version 1 |
| Of those, due date already passed | **10, in 5 projects**, overdue by 2 to 52 days | by hand, version 1 |
| Cross-check: open lines with an explicit due phrase ("on or after", "≥ <date>", "review by", "not before", "after/around <date>") | 10, in 6 projects; **8 past their date** | keyword grep, revision 2 |
| Open lines that carry any ISO date | 216 | grep, revision 2 |
| Open lines describing a recurring duty | 4 by hand; 16 match a cadence keyword (upper bound) | version 1 / grep |
| One-off home-automation automation built to remind of one recurring check | 1 (the workaround the issue describes) | — |

Two findings matter for the store question. First, nobody came back to most dated lines on their date (some may be
done but never ticked; either way the date was not acted on). Second, **216 open lines carry a date, but only about
one in fifteen is a due date**; the rest record when something happened. A date in prose can't tell "due on" from
"noted on", which is the owner's "unstructured" point in numbers: a tool can't query these lines without guessing.
The by-hand counts are **assumption (high)**, within ±2.

**Ways to reach the owner outside a session** (version 1, unchanged; summarised in a maintainer note):

| Channel | Reaches the phone with no session open? | Evidence |
|---|---|---|
| Home Assistant webhook trigger | An HTTP POST starts an automation (e.g. a phone push); no token, the webhook ID is the secret; `local_only` defaults to `true` | https://www.home-assistant.io/triggers/webhook/ |
| Google Calendar events | A popup/email reminder at a set offset; RRULE recurrence | Calendar API events reference |
| Claude mobile push | Only "when Remote Control is active", i.e. while a session runs | https://code.claude.com/docs/en/remote-control.md |
| Claude cloud scheduled tasks | Run with the laptop closed; **no documented push or email**; minimum interval 1 h | https://code.claude.com/docs/en/routines.md |
| macOS `launchd` | A `StartCalendarInterval` job missed during sleep runs on the next wake (cron skips it) | launchd.plist(5) |
| systemd timer on an always-on Linux machine | Runs whether or not any laptop is awake; `Persistent=true` catches up a missed run | **assumption (high)**, systemd.timer(5), not re-read |
| GitHub Actions `schedule` | Runs on GitHub with no machine of the owner's awake | **assumption (high)**, not re-read |

What this owner already has (checked privately, described generically): phone pushes from a self-hosted
home-automation system (Home Assistant) that they already use for alerts and digests; a calendar reachable through a
Claude connector, but signed into a different account than the one reminders would belong to (writing to the right
calendar is not verified); email. They run an always-on home server. The owner has moved some phone pushes to
digests to cut their volume: **assumption (high)** that one digest is preferred over a push per item.

**The candidate stores, checked against their docs** (each row cited in the Options below):

| Store | Structured / queryable | Recurrence | In git with the workspace | Phone alerts without a runner | Extra dependency for every workspace |
|---|---|---|---|---|---|
| Structured files (one per reminder) | Yes, schema in frontmatter; queries by `cg` | Yes (a field) | Yes | No | None |
| Dolt | Yes, SQL | Schema-defined | No: its own store; can push to a git host, but under its own ref, not in the workspace's commits | No | Dolt binary or embedded driver |
| SQLite file | Yes, SQL | Schema-defined | Only as an unmergeable binary | No | SQLite library |
| CalDAV `VTODO` (self-hosted server) | Standard fields; queries through the server or a client | `RRULE` | No (server) | **Yes** (phone task apps) | A CalDAV server and credentials |
| Home Assistant to-do list | Fields: summary, status, due, description | **No** | No | Only through automations | Home Assistant |
| Google Calendar / Tasks | Events or tasks | Events yes; Tasks API no | No | Yes | A Google account + OAuth |

**Recon checked:** consigliere templates, docs, commands and `EXTENSIONS.md` at `d960fce` (no reminder support);
cg-extensions (`shopping` as the structured-store and concurrency precedent, `live-runs`, `obsidian`; no reminder
extension, no open issue about reminders); the extension registry (no reminder extension); the owner's installed
plugins and skills (`/schedule`, `/loop`: cloud- or session-bound, not workspace-aware); the maintainer workspace's
todo files, the two related ideas, and its notes on scheduling and notifications; external: Dolt, SQLite, CalDAV and
iCalendar RFCs, Radicale, Home Assistant to-do/CalDAV/calendar/webhook, Android and iOS CalDAV task clients,
Taskwarrior, Google Tasks API, Claude Code scheduling and push, launchd.

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes: dated lines exist and nothing in cg reads them | grep at `d960fce`; 15 open dated lines, 10 overdue |
| Is the expected behaviour right? | Yes: the owner wants to be reminded, one-off and recurring, from a structured store | owner's comments on #138 |
| Is it still current? | Yes, and growing: the overdue lines are from the last two months | counts above |
| Is it the right problem? | Yes, with three halves: (a) a due date a tool can read and query, (b) recurrence, (c) a check that reaches the owner when no session is open and keeps reaching them while an item stays overdue | — |

**Verdict:** valid.

## Options

### Recommended — a reminder store of structured files in the workspace, with a `cg remind` query layer, a session hook and a daily digest (extension `cg/reminders`)

- **What:**
  1. **Store.** One markdown file per reminder, `reminders/<id>.md` at the root of the work tree (the `shopping`
     layout and id scheme), with YAML frontmatter fields named after iCalendar `VTODO` properties
     ([RFC 5545 §3.6.2](https://www.rfc-editor.org/rfc/rfc5545#section-3.6.2)):
     `summary`, `due` (a date, or a date-time when a time matters), `rrule` (recurrence, an RFC 5545 subset),
     `status` (`needs-action` / `completed` / `cancelled`), `project`, `areas`, `source` (link to the decision,
     note or issue it came from), `created`, `completed`, and for recurring ones `dtstart` (the series anchor the
     `rrule` counts from, as in `VTODO`, so a snooze that moves `due` doesn't shift the series), `recurrence-id`
     (the original occurrence date, kept when a snooze moves `due`; modelled on `VTODO`'s `RECURRENCE-ID`, which a
     CalDAV export turns into an override instance of the series; "the occurrence being completed" below means
     this date), `last-done` and
     `repeat-from` (`schedule` or `completion`; `RRULE` itself can't say "the next one counts from when it was
     done"). The body
     holds notes and the completion history. A schema, so every field is typed and `lint` can reject a bad one.
     **YAML frontmatter rather than `.ics` files** (see "Variants of the recommendation"): readable and editable by hand, by
     Obsidian and by the same frontmatter tooling as `shopping`.
  2. **Query layer** (`cg remind …`, manifest v2): `add` (friendly input such as `--every month` turns into an
     `rrule`), `list` with filters (`--project`, `--area`, `--status`, `--overdue`, `--due-before/--due-after`,
     `--recurring`), sorting (due by default) and grouping (`--by project|area|week`), `--json` for anything the
     filters don't cover, `show`, `done`, `snooze`, `cancel`, `digest`, and `lint` (schema errors; open todo lines
     with a due phrase in prose that should be reminders). Views are computed on read; there is no index file.
  3. **Recurring.** `done` on a recurring reminder records the completion in its file and moves `due` to the next
     occurrence, either from the schedule (the first `rrule` occurrence after both the done day and the occurrence
     being completed, so finishing early or late never repeats or stacks one) or from the completion date (the
     "when done" mode). One file per
     recurring duty, not one per occurrence. A standing project's cadence becomes a recurring reminder.
  4. **Todo lines.** A date-bound follow-up **moves into a reminder** and leaves no dated todo line behind, as
     purchases left `todo.md` for `shopping`. `cg remind list --project <slug>` is that project's follow-up view. A
     `claude-md-sections` rule says so, and also says that **entering a project means reading its reminder view
     next to `README.md` and `todo.md`**, so an agent planning a project's work sees its upcoming follow-ups, not
     only the due ones the session hook lists. `lint` lists the prose-dated lines still open. Converting a
     workspace's existing lines is that workspace's work, not part of the extension.
  5. **In session.** A `SessionStart` (`startup`) hook prints a short due/overdue list into the context, so the agent
     can tell the owner at the start of any session, whichever project it works on.
  6. **Outside sessions.** A scheduler entry on a machine that is on (for this owner: their always-on home server, a
     systemd timer, if landed work reaches the remote it fetches, decision 11; a laptop's `launchd` works too, with
     the reach limits in decision 11) runs `cg remind digest` against the workspace's **landed** state
     and hands the text to a **notify command the workspace configures** (any shell command reading stdin). Nothing
     due: nothing sent. Overdue items repeat in every digest until done, snoozed or cancelled. Timed reminders
     (a `due` with a time, only where the owner gave one, so most reminders stay in the one digest) go out at their
     time when the runner runs often enough (hourly); what was already sent is kept in a local, untracked state
     file. The runner needs the landed state: when a workspace lands locally (cg's `local` landing strategy, even with a
     remote configured), landed work is only on the machine that holds the repository, so the runner runs there. Each run records its time when it completes: a run with nothing to send
     counts as successful (a run on stale data always has something to send: the stale notice), and a run that tried to send **counts only once the notify command succeeds** (an
     unsent digest or timed push is retried on the next run), and the session hook warns when the last
     successful run is more than about two days old, so a dead scheduler or an unreachable notifier can't pass for
     "nothing due". For this owner, the
     notify command is a webhook into Home Assistant, which pushes to their phone.
  7. **Ships as an extension** in cg-extensions (`cg extension install cg/reminders`) with the rule (point 4), a
     note, and a template for writing a reminder by hand.
- **Why this shape against the owner's requirements:**
  - **Structured, queryable:** a typed schema per reminder; filters, sorting and grouping in `cg remind list`;
    `--json` for ad-hoc queries (`jq`, a spreadsheet, a one-off SQLite import). The reminders of one workspace number
    in the tens to low hundreds, which a read-everything query handles without a database engine.
  - **Versioned and with the workspace:** reminders are committed like everything else, so they show in history,
    travel with every clone and worktree, and are readable by any tool (editor, Obsidian, `grep`). No second
    versioning system next to git (the Dolt question).
  - **Parallel sessions:** creating a reminder is a new file with a random id, so two sessions never conflict on
    creation; changing a reminder edits only its own file, so ticking project X's reminder from a session on
    project Y touches nothing of X's. Two sessions changing the **same** reminder at once conflict at landing in one
    small text file: visible and resolvable, never silent. `done` checks the reminder's landed state first, which
    stops a second session that comes later.
  - **DRY:** the reminder is the only place the date-bound task and its date live; no todo line repeats it.
  - **Standard-shaped:** fields map one to one onto `VTODO`, so a later CalDAV export, mirror or migration is a
    format conversion, not a redesign.
- **Trade-off:**
  - No phone app: the owner sees reminders through the digest push and sessions, and acts on them (done, snooze) in
    a session or by editing the file, not from the phone. That is the main thing the CalDAV runner-up gives.
  - Needs a runner: something has to run the digest; an always-on machine is needed for reliable delivery.
  - A project's follow-ups are no longer in its `todo.md`; reading the project means reading `todo.md` and its
    reminder view.
  - A custom schema and query CLI to build and maintain, instead of adopting a server.
- **Wrong choice when:** the owner wants to complete and snooze reminders on the phone, or exact-time phone alerts
  with no runner of their own (then CalDAV is the store), or reminders must be shared with people outside the
  workspace.
- **Rabbit holes:**
  - Full RFC 5545 `RRULE` (every `BYxxx`, `EXDATE`, time zones): support `FREQ=DAILY|WEEKLY|MONTHLY|YEARLY`,
    `INTERVAL`, `BYDAY`, `BYMONTHDAY`, and the "from completion" mode; refuse the rest.
  - A query language: filters plus `--json`, no SQL engine in v1.
  - Reading "landed" state: with remote landing, fetch and read `origin/main` without touching a working tree; with
    local landing, read local `main` (`docs/cg-subcommands.md:116-158`); the runner needs read access to the repo.
  - A notifier zoo (ntfy, Pushover, email, Slack): one notify-command hook and two documented examples.
  - Two-way sync with a calendar: not in v1 (see Hidden constraints).

### Alternative A — a CalDAV task list (`VTODO`) on a self-hosted server is the store (runner-up)

- **What:** reminders are `VTODO` items on a CalDAV server (for this owner, a small self-hosted server on the home
  server, e.g. Radicale). `cg remind` is a CalDAV client for the same commands; the phone syncs the list into a task
  app (DAVx⁵ with Tasks.org or jtx Board on Android; iOS Reminders with a CalDAV account) and alerts at the due time.
  Home Assistant's CalDAV integration can show the list on its dashboards.
- **Facts:** CalDAV carries `VTODO` ([RFC 4791](https://www.rfc-editor.org/rfc/rfc4791)); `VTODO` has `DUE`,
  `RRULE`, `STATUS`, `CATEGORIES`, `RELATED-TO`, `URL` and `VALARM` alarms (RFC 5545). Server concurrency uses ETags,
  so parallel writers don't overwrite each other silently (**assumption (high)**, RFC 4791's precondition handling,
  not re-read). Phone clients: DAVx⁵ syncs `VTODO` with jtx Board, OpenTasks and Tasks.org
  ([DAVx⁵ manual](https://github.com/bitfireAT/davx5-manual/blob/main/tasks_notes.rst)); Tasks.org supports due time,
  reminders and recurrence over CalDAV ([tasks.org/docs/sync](https://tasks.org/docs/sync/)); iOS Reminders takes a
  CalDAV account ([Apple](https://support.apple.com/guide/iphone/add-or-remove-accounts-iph8739025dd/ios), with some
  features missing for other providers). Home Assistant's CalDAV integration turns a `VTODO` calendar into a to-do
  entity it can create, update, complete and delete items on, with due date/time and description but no recurrence
  ([docs](https://www.home-assistant.io/integrations/caldav/),
  [source `caldav/todo.py`](https://github.com/home-assistant/core/blob/dev/homeassistant/components/caldav/todo.py),
  read 2026-11-30).
- **Trade-off:** phone app, exact-time alerts and completion from the phone without a runner of the owner's own, and
  a standard every task app speaks. But the store leaves git: no history with the workspace (unless the server's own
  storage is versioned), sessions need network access and a credential for every write, headless and offline runs
  lose access, and other cg workspaces need a CalDAV server before they can use the extension at all. A phone alarm
  fires once; an overdue item then sits in the app until opened, which is today's failure in a new place unless the
  digest runs too.
- **Wrong choice when:** reminders should travel with the workspace and work for any cg workspace without a server,
  or sessions often run where the server is unreachable.
- **Rabbit holes:** credential handling in every session; reachability away from home; CalDAV client quirks per
  server; `RRULE` completion semantics differ between apps (some advance the date, some create a new item).
- **Durability:** Radicale: GPLv3, self-hosted, no cost; it stores each item as a file in a folder per collection and
  documents versioning that storage with git through a storage hook ([radicale.org/v3](https://radicale.org/v3.html),
  v3.9.1). CalDAV is an IETF standard with many servers and clients, so the exit
  path is any other CalDAV server (export/import `.ics`).
- **Wins instead if:** the owner wants to see, complete and snooze reminders on the phone and get exact-time alerts
  there, more than they want reminders in git with the workspace. A **one-way export** of the recommended store to a
  CalDAV list or an `.ics` feed (read-only on the phone) is a cheaper middle way, possible later because the fields
  already match `VTODO`.

### Alternative B — a versioned SQL database (Dolt) is the store

- **What:** a Dolt database holds a `reminders` table; `cg remind` runs SQL; Dolt's commits give history and its
  branches/merges handle parallel sessions.
- **Facts:** branch, merge and diff on SQL tables; merges are cell-wise, with conflicts recorded in `dolt_conflicts_*`
  tables ([merge](https://www.dolthub.com/docs/concepts/dolt/git/merge),
  [conflicts](https://www.dolthub.com/docs/concepts/dolt/git/conflicts)). Remotes: DoltHub, DoltLab, filesystem, SSH,
  HTTPS, S3, GCS, and **a git repository**, where Dolt keeps its data under its own ref (default `refs/dolt/data`)
  ([remotes](https://www.dolthub.com/docs/concepts/dolt/git/remotes)). An embedded Go `database/sql` driver opens a
  local database with no server ([dolthub/driver](https://github.com/dolthub/driver), v2.4.1); concurrent writers are
  documented only through `dolt sql-server`, and the driver retries on lock contention, so embedded use is one writing
  process at a time (**assumption (high)**, inferred, not stated in the docs). Release archives are about 41–44 MB
  (v2.7.7, 2026-11-25).
- **Trade-off:** real SQL for queries and Dolt's versioning. Dolt can push to the same git host as the workspace, but
  as its own ref with its own push, pull and merge commands: the reminders are not files in the workspace's commits,
  a session's git worktree doesn't carry the database, and `cg worktree land` doesn't land it. Either every session
  shares one database outside the worktrees (concurrent writers then need a running `dolt sql-server`), or each
  session branches the database and merges it back at landing, a second landing flow beside `cg worktree land`.
  Every workspace that installs the extension also takes on the Dolt dependency (a ~40 MB binary, or the embedded
  driver in the extension's own binary). SQL is not needed for tens to hundreds of rows.
- **Wrong choice when:** the workspace is meant to stay one git repository readable by any tool.
- **Rabbit holes:** syncing the database between machines and the runner; landing a branched database; backups.
- **Durability:** owned by DoltHub (company-backed open source), Apache-2.0, self-hosted, no cost
  ([github.com/dolthub/dolt](https://github.com/dolthub/dolt)); exit path: export tables to CSV or SQL.
- **Wins instead if:** reminders grow into a dataset that needs joins and aggregate queries across thousands of rows,
  or other structured workspace data moves into the same database.

### Alternative C — smallest thing that works: the store and the session hook, no digest

- **What:** points 1–5 of the recommendation, no runner outside sessions.
- **Trade-off:** no scheduler, no credential, every platform. But it reaches the owner only when they start a
  session, and only through the agent mentioning it.
- **Wins instead if:** the owner starts an interactive session every day anyway. It is also the natural **first
  milestone** of the recommendation.

**Variants of the recommendation, weighed and not recommended:**

- **Link instead of move** (decision 4): the todo line stays and points to the reminder by id
  (`- [ ] Delete the rollback copy (reminder 2026-12-07-rollback-3fa91c)`), the date only in the reminder. The
  project's `todo.md` keeps showing every follow-up, but the task's text now lives twice and drifts (one is edited or
  ticked, the other isn't), and `lint` has to check both sides. **Both** (line and reminder each carrying the date) is
  the drift without the benefit. Link wins if the owner reads `todo.md` far more often than any reminder view.
- **Real iCalendar files** (decision 2): each reminder an `.ics` file with one `VTODO`, as Radicale stores items (one
  file per item, a folder per collection, an optional git hook, https://radicale.org/v3.html). An export to CalDAV is
  then a copy, and a CalDAV server could even serve the folder. But `.ics` is hard to read and edit by hand, doesn't
  fit the frontmatter tooling the workspace and Obsidian use, and a server writing straight into a workspace checkout
  brings back a writer outside sessions. With `VTODO`-named YAML fields, the conversion stays mechanical, so the
  readable form wins.

**Also considered, not credible here:**

- **SQLite as the store:** a single binary file in git can't be merged, so two sessions' changes collide on every
  write; outside git it is unversioned and stays on one machine (**assumption (high)**: sqlite.org documents no git
  merge; its `sqldiff` tool produces diffs, not merges, https://sqlite.org/sqldiff.html). SQLite is public domain
  (https://www.sqlite.org/copyright.html). It fits only as a **derived** query
  cache built from the files, which the reminder count doesn't need.
- **Home Assistant's to-do lists as the store:** items carry a summary, status (`needs_action` / `completed`), a due
  date or date-time and a description, and the Local To-do list is an `.ics` file in Home Assistant's own storage;
  there is **no recurrence**, and the to-do triggers fire on an item added, completed or removed, **not on an item
  becoming due** ([to-do](https://www.home-assistant.io/integrations/todo/),
  [`todo.add_item`](https://www.home-assistant.io/actions/todo.add_item/),
  [Local To-do](https://www.home-assistant.io/integrations/local_todo/), read 2026-11-30). Without recurrence it fails requirement 2; Home
  Assistant stays the delivery channel (and can display a CalDAV list under Alternative A).
- **An existing calendar (Google Calendar / Google Tasks):** the connector is on a different account than the one
  reminders would belong to; events are not tasks (no status, an overdue event disappears); Google Tasks' API can't read or write a due time and has no recurrence
  ([Tasks API](https://developers.google.com/workspace/tasks/reference/rest/v1/tasks)); cg
  can't hold a Google OAuth credential, so it works only through an agent's connector.
- **Taskwarrior:** MIT; version 3 keeps tasks in a local SQLite file and syncs through a self-hosted
  taskchampion-sync-server or cloud storage; filters, reports, recurrence, tags, hooks
  ([taskwarrior.org/docs](https://taskwarrior.org/docs/), [sync](https://taskwarrior.org/docs/sync/)). Structured and queryable, but the store is outside git, every workspace needs it
  installed, and phone access needs a separate sync setup: the costs of Alternative A without its phone app.
- **Version 1's "the todo line is the reminder"** (Obsidian Tasks markers on todo lines): rejected by the owner as
  unstructured; the 216-dated-lines finding supports that.
- **Do nothing:** not credible: 10 overdue items in one workspace, and the owner raised it to High.

## Hidden constraints

- **Headless and orchestrated sessions.** A `SessionStart` hook fires in `claude -p` runs and author sessions too
  (matchers `startup|resume|clear|compact|fork`), where a reminder list is noise in the context. Whether a hook can
  tell a headless run from an interactive one is **not verified**: the documented hook input has no such field. If it
  can't, the extension needs a signal from core (an environment variable that `cg live run` or the session launcher
  sets), which would make decision 12's "core unchanged" a small core change. The fallback without one: the hook
  prints one short line, not the list.
- **Credentials.** The notify command may need a secret (a webhook ID is one). It must never be in the repo or the
  extension's config in git; the workspace's credential rules apply. The runner needs read access to the workspace
  repo (for this owner, a read-only deploy key on the home server), another credential to hold safely.
- **Private data on another machine.** A runner on a home server holds a clone of the workspace (or of its
  `reminders/` folder). Reminder titles and the workspace are private; the runner's clone is as sensitive as the
  laptop's.
- **A scheduler can't unlock things.** A job with no one at the keyboard can't unlock an SSH agent that needs a
  person; `git fetch` then fails. The digest reads the last fetched state and says it is stale, never stays silent.
  A runner that stopped altogether is caught by the last-run check.
- **Which tree is read.** `add`, `done` and `snooze` write in the session's worktree (as `shopping` resolves its
  folder); the session hook and `cg remind list` read the landed state with the session's own unlanded changes on
  top, so a reminder ticked in this session is not listed again and one ticked in a landed session is not listed
  either; the digest reads only the landed state. Spec detail.
- **Where the last-run stamp is read.** With the runner on the laptop the stamp is a local file. With the runner on
  another machine (the home server), the session hook on the laptop can't read that file: the runner has to publish
  its stamp somewhere the laptop can read (over the home network, or through the same home-automation system), cached
  so a session start makes no blocking network call. The warning tells "last run more than N days ago" apart from
  "couldn't refresh the run status since <date>" (a laptop away from home), and with no stamp ever read the hook
  says "digest status unknown". The extension reads the stamp through a configurable command, as it sends through
  the notify command; spec detail.
- **Which workspace a scheduled run serves.** Outside a session there is no session environment telling `cg` which
  workspace it is; the scheduler entry names the workspace path and a `PATH` that finds `cg`. Spec detail.
- **Webhook reachability.** Home Assistant's webhook trigger is local-network-only by default; a runner on the home
  network reaches it, a laptop away from home or GitHub Actions doesn't unless the owner opens it to the internet.
  This is why the home server is the proposed runner for this owner.
- **Time zones and DST.** Timed reminders and the daily run need a defined time zone (the workspace's, stored or
  configured once); a daily job scheduled in the hour that DST skips or repeats can run twice or not at all. Spec
  detail.
- **Platforms.** `cg remind` must work on macOS, Linux and Windows (CONTRIBUTING "Supported platforms": no shelling
  out to Unix tools from Go; the `shopping` binary is bash, which needs Git Bash on Windows). Recurrence and date
  arithmetic in bash is fragile; the implementation language is a spec call.
- **Reversibility.** High: reminder files are plain markdown that stay readable if the extension is removed; the
  `VTODO`-shaped fields make an export to CalDAV a conversion; the scheduler entry is removable. Moving date-bound
  lines out of `todo.md` is the one step that changes how projects read; it can be undone by copying them back.
- **Migration.** Existing prose-dated lines stay as they are until converted; `lint` lists them. The conversion is
  workspace work (agent-assisted), not part of the extension PR.
- **Privacy of the push.** Digest text may pass through a third-party push service in some setups (Home Assistant's
  cloud relay, ntfy). The digest sends titles by default; counts only is a setting.
- **Two-way sync, if added later.** A phone-side completion written back into git needs a writer outside sessions,
  which re-opens the concurrency question. A one-way export doesn't.
- **Who else is affected.** Only workspaces that install the extension. Core is untouched (no `cg sync` impact),
  unless the headless signal needs a small core change.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Where reminders live | **Structured files in the workspace**: one `reminders/<id>.md` per reminder with a YAML schema, in git. Not a CalDAV server (Alt. A, runner-up), not Dolt (Alt. B), not SQLite, not Home Assistant's to-do lists, not an existing calendar | open |
| 2 | What a reminder records | **`VTODO`-named fields in YAML frontmatter** (not `.ics` files): `summary`, `due` (date, or date-time), `rrule`, `dtstart` (series anchor), `recurrence-id` (original occurrence of a snoozed one), `repeat-from` (`schedule` / `completion`), `status`, `project`, `areas`, `source`, `created`, `completed`, `last-done`; notes and completion history in the body | open |
| 3 | How the store is queried | **`cg remind list` filters, sorting and grouping, plus `--json`**; no SQL engine in v1 | open |
| 4 | Dated todo lines and the store | **Move:** a date-bound follow-up lives only as a reminder, with no dated todo line; a rule says so, and that entering a project means reading its reminder view too; `lint` lists the prose-dated lines still open; each workspace converts its existing lines itself (not a linked todo line, not both) | open |
| 5 | Recurring reminders | **One file per duty with an `rrule`; `done` records the completion and moves `due` to the next occurrence** (from the schedule, or from the completion date); a standing project's cadence becomes a recurring reminder | open |
| 6 | Status and snooze | **`needs-action` / `completed` / `cancelled`; snooze moves `due`**; no separate snooze state; snoozing a recurring reminder moves only the current occurrence: with `repeat-from: schedule` the next one is the first `rrule` occurrence (from `dtstart`) after both the day it is done and the occurrence being completed, so occurrences missed during a snooze are skipped, not stacked, and finishing early doesn't bring back the same occurrence; with `repeat-from: completion` it counts from the day it is done, wherever the snooze put it | open |
| 7 | Time of day | **Optional:** a date-only reminder goes in the daily digest; a reminder with a time is pushed at its time by an hourly runner | open |
| 8 | In session, and parallel sessions | **A `SessionStart` hook** listing due and overdue items (one line only in headless runs); **`done`/`snooze` work from any session on any project's reminder** (one file per reminder, so only that file changes); two sessions changing the same reminder at once is an accepted, visible landing conflict; `done` checks the landed state first | open |
| 9 | Outside sessions | **A daily digest** of due and overdue items, repeating overdue ones until done, snoozed or cancelled, silent when nothing is due, plus timed pushes (decision 7); a run with nothing to send counts as successful; one that tried to send counts only once the notify command succeeds (a failed send is retried on the next run); **the session hook warns when the last successful run is more than about two days old** | open |
| 10 | How the owner is reached | **A notify command the workspace configures**; for this owner, **the Home Assistant webhook that already pushes to their phone**; titles by default, counts only as a setting; no calendar mirror in v1 | open |
| 11 | Where the runner runs for this owner (this owner's setup, not part of the extension) | **The always-on home server** (a systemd timer, read-only access to the workspace repo), which also reaches the local-only webhook, **provided landed work reaches the remote it fetches** (this owner's workspace pushes to its remote on landing: assumption (high), to confirm); otherwise the laptop's OS scheduler, which is also the fallback, and which reaches the local-only webhook only at home (away from home the owner opens that webhook to the internet or configures a notify path that isn't local-only; failed sends are retried and age into the staleness warning, decision 9); not GitHub Actions (can't reach a local-only webhook) and not a Claude cloud task (no push, plan usage) | open |
| 12 | Framework or extension | **A cg extension in cg-extensions** (`cg/reminders`, opt-in with `cg extension install`; a workspace configures its notify command and runner); core unchanged unless the headless signal needs a small core change. #138 then moves to a cg-extensions issue (closed here with a link); the spec is written there under the new issue's folder, and this analysis stays here as history | open |
| 13 | Delivery order | **Two milestones:** (1) store, schema, `cg remind` commands with queries, session hook, `lint` (= Alt. C); (2) runner, digest, timed pushes, notify command. A one-way CalDAV/`.ics` export is a possible later add-on, not committed | open |

## Review

Version 1 was reviewed in 5 rounds (the last one clean, at `1c9a58e`); its record is in the git history of this file
(`d355208`). Revision 2 is reviewed afresh below.

**Review 1 (revision 2)** — `specs/gh-138-dated-reminders/analysis.md` @ `9cc3b73` (content hash b6a5b0c) · 2026-11-30
- Reviewers: doc-reviewer (builder check, claim check, missed option, hidden constraints, governing rules)
- Tests: not applicable (document)
- Findings: 0 blocker, 3 should-fix, 3 nit → all fixed: entering a project reads its reminder view (the "move" no
  longer hides upcoming follow-ups); "link instead of move" and "real `.ics` files" weighed as variants; a
  `repeat-from` field for completion-based recurrence; size stated on CONTRIBUTING's scale (L); decision 11 marked as
  this owner's setup; runner placement with local landing. Owner's: none. Rejected: none.
- Builder questions: 6. Answered already: headless detection (Hidden constraints), language (spec call). Minor, my
  call: the spec moves with the issue to cg-extensions (decision 12); which tree the hook and digest read (Hidden
  constraints); timed pushes only for reminders given a time; snooze moves only the current occurrence (decision 6).
- Verified true: cg citations; extension features; `shopping` precedent; local landing; Home Assistant webhook and
  to-do triggers; Google Tasks limits; Claude cloud tasks; SessionStart context; Radicale; Dolt git remotes and latest
  release.
- Not verified: Dolt archive sizes and driver version; DAVx⁵, Tasks.org, iOS and Taskwarrior pages (read by the
  author, not re-read by the reviewer); RFC 4791 ETag handling (marked assumption); systemd and GitHub Actions
  (marked assumption); private workspace counts.

**Review 2 (revision 2)** — delta `9cc3b73..e855ead` (content hash a2257c7) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 1)
- Findings: 0 blocker, 2 should-fix, 2 nit → all fixed: a `dtstart` series anchor so a snooze doesn't shift a
  recurring series, and decision 6 spelled out for both `repeat-from` modes; decision 11 made conditional on landed
  work reaching the remote the runner fetches, and local landing described as cg's `local` strategy (with or without a
  remote); a cross-reference; `cg remind list` added to "Which tree is read". Round-1 findings confirmed resolved.
- Builder questions: 2, both answered by those fixes.

**Review 3 (revision 2)** — delta `e855ead..1d9bf3d` (content hash bd0575d) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 2)
- Findings: 0 blocker, 1 should-fix, 1 nit → fixed: the laptop fallback in decision 11 reaches the local-only webhook
  only at home (what the owner does away from home; a failed send is retried and counts as a missed run); point 6
  names the decision-11 condition. Round-2 findings confirmed resolved (`dtstart` matches RFC 5545 §3.3.10).
- Builder questions: 1, minor, my call: after a snooze past the next occurrence, `done` moves to the first
  occurrence after the done day (missed ones skipped), decision 6; no extra field needed.

**Review 4 (revision 2)** — delta `1d9bf3d..41cf27f` (content hash 144513f) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 3)
- Findings: 0 blocker, 2 should-fix, 1 nit → fixed: the next scheduled occurrence comes after both the done day and
  the occurrence being completed (finishing early no longer repeats it), in point 3 and decision 6; the "run counts
  only after a successful send, retried next run" rule moved into point 6 and decision 9 (decision 11 points to it);
  point 6's laptop runner points to decision 11's reach limits. Round-3 findings confirmed resolved.
- Builder questions: 2. Minor, my call: where a remote runner's last-run stamp is read (Hidden constraints); the
  done-early case is answered by the first fix.

**Review 5 (revision 2)** — delta `41cf27f..3de80b0` (content hash f29af7f) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 4)
- Findings: 0 blocker, 1 should-fix, 2 nit → fixed: a run with nothing to send counts as successful (only an
  attempted, failed send holds the stamp back), point 6 and decision 9; the staleness warning tells an old run apart
  from an unrefreshed stamp; `recurrence-id` keeps a snoozed occurrence's original date and names "the occurrence
  being completed". Round-4 findings confirmed resolved.
- Builder questions: 1, minor, my call: the stamp is read through a configurable command, like the notify command.

**Review 6 (revision 2)** — delta `3de80b0..f48eee8` (content hash 0b5d1ae) · 2026-11-30
- Reviewers: doc-reviewer (same lenses; regression check of round 5)
- Findings: none blocking or should-fix. **Clean.** 2 nits, fixed as wording: `recurrence-id` is "modelled on"
  `RECURRENCE-ID` (an export makes an override instance); a run on stale data always sends the stale notice.
  Round-5 findings confirmed resolved.
- Builder questions: none open.
- Not verified across all rounds: the private workspace counts (taken as stated); systemd, GitHub Actions and RFC
  4791 ETag behaviour (marked assumptions); whether this owner's landed work reaches the remote (decision 11,
  assumption); a headless indicator for hooks (Hidden constraints).

## Verdict

**Needs clarification:** the problem is valid and the revised recommendation is reviewed clean (6 rounds), but
decisions 1–13 are the owner's. Two assumptions are checked first in the spec: whether a hook can tell a headless run
from an interactive one (decision 12: core unchanged or a small core signal), and whether this owner's landed work
reaches the remote the home server fetches (decision 11).

## Q→A log

- 2026-11-30 — Q: priority and scope? → A: High; one-off and recurring both in scope (owner, on the issue).
- 2026-11-30 — Q: version 1 (`d355208`, the todo line is the reminder; decisions 1–11)? → A: not decided; revise
  around a structured store that can be queried, sorted, filtered and organised; weigh Dolt/SQLite, a CalDAV task
  list (self-hosted or through the home-automation system), structured files, an existing calendar; settle how dated
  todo lines relate to the store. Decisions 1–11 superseded (owner, on the issue,
  https://github.com/mnemcik/consigliere/issues/138#issuecomment-7291570506). → Revision 2: this document.
- 2026-12-01 — Q: decisions 1–13? → A: owner's direction
  (https://github.com/mnemcik/consigliere/issues/138#issuecomment-7308237909): decides 1 (schema-enforced files, every
  write through `cg remind`, lint before landing, optional local index), 7 (the unit is a day), 8 (the session is the
  default channel, with a spin-off per reminder), 10 and 12 (a generic, OS-agnostic extension; phone delivery from a
  separate notifier behind a notify interface); replaces 9, 11 and 13; keeps 2–6 as proposed. → [spec.md](spec.md).
