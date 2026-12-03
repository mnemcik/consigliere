# Spec — `cg/reminders`: dated reminders in the workspace (#138)

Implements the owner's direction on #138
([comment](https://github.com/mnemcik/consigliere/issues/138#issuecomment-7308237909)) on top of the revised
[analysis.md](analysis.md) (`9f7e203`). The direction decides analysis decisions 1, 7, 8, 10 and 12, replaces 9, 11
and 13, and keeps 2–6 as proposed except where it changes them. Each scenario below is one behaviour and maps to at
least one test; [plan.md](plan.md) says how it is delivered. Q1–Q4 at the end are the gaps the direction leaves open;
each has a proposed answer for the owner's agreement.

Written against consigliere `main` at `d960fce` (cg `v2.0.0`), cg-extensions `main` at `13e165b`, and the Claude Code
hooks reference (https://code.claude.com/docs/en/hooks, read 2026-12-01). Facts used are cited where they are used.

## What the direction fixes

| Analysis decision | Direction | In this spec |
|---|---|---|
| 1 Store | Structured files in the workspace, one per reminder, schema-enforced: every write through `cg remind`, which validates against a published schema and refuses invalid data; `cg remind lint` before landing; an optional local query index built from the files, never committed | [Store](#store), [Writes](#writes), [Lint](#lint), [Local query index](#local-query-index-optional) |
| 2 Fields | As proposed (`VTODO`-named YAML fields), changed by 7 | [Fields](#fields) |
| 3 Queries | As proposed (filters, sorting, grouping, `--json`) | [Reading](#reading) |
| 4 Todo lines | As proposed (move: a date-bound follow-up lives only as a reminder) | [Rule and note](#rule-and-note) |
| 5, 6 Recurrence, status, snooze | As proposed | [Recurrence](#recurrence), [Writes](#writes) |
| 7 Time of day | The unit is a day; no time-of-day pushes in v1 | `due` is a date only |
| 8 In session | The default channel: the day's agenda in a session, with an easy way to spin off an agent session per reminder | [Session agenda](#session-agenda), [Spin-off](#spin-off-cg-remind-start), Q2, Q3 |
| 10, 12 Reaching the owner; framework or extension | `cg/reminders` is a generic, OS-agnostic extension with no phone delivery of its own; phone notification is optional, from a separate notifier extension behind a small notify interface that `cg/reminders` calls when one is installed | [Notify interface](#notify-interface), Q1; the notifier: https://github.com/mnemcik/cg-extensions/issues/82 |
| 9, 11, 13 Digest runner, this owner's runner, delivery order | Replaced: the daily trigger and the push move to the notifier; milestones re-cut here | No runner or scheduler in `cg/reminders`; [plan.md](plan.md) |

## Terms

- **Workspace root:** the top level of the git work tree a command reads or writes, chosen as in
  [Writers: where to write](https://github.com/mnemcik/consigliere/blob/main/docs/extensions.md#writers-where-to-write)
  (the `shopping` extension's `init_dir` is the reference implementation).
- **Store:** the folder `reminders/` at a workspace root. One file per reminder: `reminders/<id>.md`.
- **Landed ref:** the ref holding the workspace's landed state, from `.cg.json` `worktree`: under the `local` strategy
  (set, or unset with no `origin` remote) the local `landingBranch` (default `main`); otherwise
  `origin/<landingBranch>` as last fetched (`docs/cg-subcommands.md`, "Remote-free workspaces"). `cg remind` never
  fetches.
- **Session tree:** the work tree a session writes to (its worktree, or the main checkout when it has none).
- **View:** what a reading command sees: every reminder in the landed ref, with the session tree's own changes on top
  (R3).
- **Today:** the machine's local date (`date +%Y-%m-%d`); `CG_REMIND_TODAY=YYYY-MM-DD` overrides it (tests, and
  looking at another day). The day is the unit throughout.
- **Due set of day D:** reminders with `status: needs-action` and `due` on or before D. **Overdue** ones have `due`
  before D.
- **Local state:** files under `<git common dir>/cg-reminders/` (`git rev-parse --git-common-dir`): per machine and
  repository, shared by its worktrees, never in a work tree, so never committed and no `.gitignore` entry is needed.

## Extension shape

- Directory `reminders/` in cg-extensions; manifest `"manifest": 2`, `"name": "reminders"`; command namespace
  `remind` (not a built-in cg command, not declared by any extension on cg-extensions `main`).
- **Contributions:** `commands` (every `remind …` command below, plus the bare `remind`), one `hooks` entry
  (`SessionStart`, `"matcher": "startup"`, wrapper `hooks/reminders-session.sh` running `cg remind session-start`),
  one `git-hooks` entry (`pre-commit`, `git-hooks/lint.sh` running `cg remind lint --staged`),
  `claude-md-sections` (the rule), `notes` (`notes/reminders-workflow.md`). No `templates`, `skills`, `launcher` or
  `gitignore`.
- **No `requires.cg`:** everything used (manifest v2 `commands`, hook `matcher`, `git-hooks`, `CG_SESSION_WORKTREE`)
  is in cg 2.0, which a v2 manifest already implies (`EXTENSIONS.md`, "Every contribution key is optional"). If the
  implementation comes to rely on a later cg fix, it sets `requires.cg` and the PR says why.
- **Language and platforms:** one bash script `bin/cg-remind`, portable bash 3.2+ with POSIX `awk`/`sed`/`sort`,
  `git` and `od` only, as `shopping` (`shopping/bin/cg-shop` header). Date arithmetic is integer day numbers computed
  in bash (no GNU- or BSD-specific `date` flags). No OS scheduler, no network calls, no OS-specific paths. On Windows it
  runs under Git Bash once cg can start extension binaries there (https://github.com/mnemcik/consigliere/issues/239);
  until then Windows is not supported, and the README says so.
- **Published schema:** `reminders/schema/reminder.schema.json` (JSON Schema 2020-12) describes a reminder's
  frontmatter. It is the reference: `cg-remind` implements the same rules itself (no JSON Schema validator at run
  time), and the test suite checks that both accept and reject the same fixtures (L6).
- **Frontmatter subset:** the YAML `cg-remind` reads and writes is flat `key: value` lines, one per field; a value is
  either a double-quoted string (`\"` and `\\` escapes) or a bare token matching its field's pattern (slug, date,
  enum value, `1` for `schema`, the `rrule` subset), none of which contain YAML indicator characters. `summary` and
  `source` must be double-quoted; an `x-…` value is a double-quoted string or a bare token of `[A-Za-z0-9._/-]`;
  `areas` is a flow list of slugs (`areas: [a, b]`, `[]` for none). Every file in the subset is valid YAML, but a
  general YAML resolver may type some bare tokens (`on`, `null`, `007`, `1e3`, `1.10`), so the files are read with
  every scalar as its **source text**: for a bare token, the characters as written; for a double-quoted string, its
  content with the quotes removed and `\"` / `\\` decoded; never type-resolved. Comments, block lists, block scalars,
  anchors, single quotes, multi-line values and repeated keys are outside the subset and are lint errors. For the
  schema, every scalar is read as a string and then typed by the schema (`schema` must be the string `1`, dates
  match `^\d{4}-\d{2}-\d{2}$` plus a calendar check in `cg-remind`), so a YAML parser that would turn `2026-12-07` into
  a date object plays no part (L6). The README says that the schema applies to this source-text reading, and that a
  tool reading the files with a YAML library must load scalars as their source text (for example PyYAML's
  `BaseLoader`), not resolve types and convert back, which loses the original text.

## Store

- **S1** WHEN `cg remind add` creates a reminder THEN it writes `reminders/<id>.md` in the session tree, where `<id>`
  is `<created date>-<slug of the summary, at most 40 chars>-<6 hex digits>` (the `shopping` scheme: a random suffix
  always, so two worktrees adding the same reminder never collide), and creates `reminders/` if missing.
- **S2** A reminder file is YAML frontmatter between `---` lines, then a markdown body: free notes, then a
  `## History` section that `cg remind` appends one line to on every write (`- <date>: <what>`).
- **S3** Two worktrees that each add reminders and each change a different existing reminder land one after the
  other without a conflict (test with two real worktrees, as `shopping/tests/run.sh` does).
- **S4** Nothing else is written to the work tree: no index file, no cache, no per-machine state (local state is
  outside it).

### Fields

Field names follow iCalendar `VTODO` ([RFC 5545 §3.6.2](https://www.rfc-editor.org/rfc/rfc5545#section-3.6.2)), as
analysis decision 2 proposed, with `due` a date only (decision 7 replaced).

| Field | Type | Rule |
|---|---|---|
| `schema` | string | `1`. Required. A later incompatible schema raises it |
| `summary` | string | Required; one line, 1–200 chars after trimming |
| `due` | date `YYYY-MM-DD` | Required while `status` is `needs-action`; a real calendar date |
| `status` | `needs-action` \| `completed` \| `cancelled` | Required |
| `project` | slug `[a-z0-9][a-z0-9-]*` | Optional; **at least one of `project` and `areas`** is required (the issue: a reminder belongs to a project or area). Only the pattern is checked, not that the project exists (workspaces lay out projects differently) |
| `areas` | list of slugs | Optional, see `project` |
| `source` | string | Optional; a URL or a workspace-relative path the reminder came from |
| `created` | date | Required |
| `completed` | date | Required when `status` is `completed`, absent otherwise |
| `rrule` | string | Optional; the subset in [Recurrence](#recurrence) |
| `dtstart` | date | Required with `rrule`, absent without; the series anchor |
| `repeat-from` | `schedule` \| `completion` | Optional with `rrule` (default `schedule`), absent without |
| `recurrence-id` | date | Optional with `rrule`: the original date of a snoozed occurrence |
| `last-done` | date | Optional with `rrule`: the day the last occurrence was done |
| `x-…` | any | Fields starting `x-` are kept and ignored (room for other tools); any other unknown field is an error |

- **S5** WHEN a file breaks any rule of the table THEN it is invalid, and every reading command reports it as in L3
  instead of acting on it (it is left out of views, never guessed at).
- **S6** A recurring reminder never takes `status: completed`: done moves its `due` (R1); `cancelled` ends the series.

## Writes

Every write is a `cg remind` command; each validates the result against the schema and writes nothing when it is
invalid, naming the field and the rule. Writes go to the session tree only (the writer order above; outside the
workspace with no session worktree, a write is refused as `shopping` refuses it). Each write replaces the file
atomically (a temp file in the same folder, then a rename) and appends one `## History` line.

- **W1** `cg remind add <summary> --due <date> (--project <slug> | --area <slug>…) [--source <s>]` and, for a
  recurring one, `--every day|week|month|year [--interval N] [--on MO,TU,…] [--day N[,N…]]` or `--rrule <rule>`, plus
  `[--repeat-from schedule|completion] [--dtstart <date>]` (default `dtstart` = `due`). Prints the id. `--due` also
  takes `today`, `tomorrow` and `+Nd`/`+Nw`.
- **W2** `cg remind done <id> [--date D]` (default today): a one-off reminder gets `status: completed` and
  `completed: D`; a recurring one moves as in R1 and gets `last-done: D`.
- **W3** `cg remind snooze <id> (--to <date> | --days N)`: sets `due`; the new date must be after today. On a
  recurring reminder it also sets `recurrence-id` to the current `due` unless one is already set, so the series
  doesn't shift (analysis decision 6).
- **W4** `cg remind cancel <id> [--reason <text>]`: `status: cancelled` (a recurring reminder: the whole series);
  the reason goes into the history line.
- **W5** `cg remind edit <id>` with any of `--summary`, `--due`, `--project`, `--area` (repeatable, replaces the
  list), `--source`, `--rrule`/`--every…`, `--repeat-from`, `--dtstart`, `--no-rrule`. It never changes `status`,
  `created`, `completed` or the id (done, cancel and add do).
- **W6** WHEN a write targets a reminder whose file in the landed ref differs from the version the session tree's
  change started from (another session changed it and landed) THEN the write is refused, naming what changed there
  (for example `already completed on 2026-12-03 in the landed state`) and telling the user to update the worktree
  from the landing branch first. This is analysis decision 8's "done checks the landed state first".
- **W7** WHEN two sessions change the same reminder before either lands THEN the second land conflicts in that one
  file: visible and resolvable by hand, accepted by analysis decision 8; `cg remind lint` checks the resolution.
- **W8** WHEN the id names no reminder, or an invalid one THEN the write refuses and writes nothing. An unknown id
  prefix that matches exactly one reminder is accepted (`cg remind done 2026-12-07-rollback` works when unique).

## Recurrence

The `rrule` subset (analysis "Rabbit holes"): `FREQ=DAILY|WEEKLY|MONTHLY|YEARLY`, `INTERVAL=N` (default 1), and
- `WEEKLY`: optional `BYDAY=` a list of `MO`…`SU`;
- `MONTHLY`: optional `BYMONTHDAY=` a list of `1`…`31` or `-1` (last day), or `BYDAY=` ordinal days (`1MO`, `-1FR`);
- `DAILY`, `YEARLY`: no `BY…` part (`YEARLY` repeats `dtstart`'s month and day).

Anything else (`COUNT`, `UNTIL`, `BYMONTH`, `BYSETPOS`, times, `EXDATE`, a time zone) is refused on write and reported
by lint. Occurrences are the dates the rule produces from `dtstart` (`dtstart` itself included when it matches); a
date that doesn't exist (31 April, 29 February in a common year) is skipped, as RFC 5545 §3.3.10 says.
`repeat-from: completion` takes no `BY…` part.

- **R1** WHEN a recurring reminder is done on day D THEN, with `repeat-from: schedule`, its new `due` is the first
  occurrence after both D and the occurrence being completed (`recurrence-id` when set, else `due`), so finishing
  early never repeats an occurrence and occurrences missed during a snooze are skipped, not stacked; with
  `repeat-from: completion`, the new `due` is D plus `INTERVAL` units of `FREQ` (a month-end clamped to the last day
  of the target month). `recurrence-id` is cleared; `dtstart` doesn't change.
- **R2** Tests cover: every `FREQ`; `INTERVAL` > 1; `BYDAY` weekly lists; `BYMONTHDAY=31` and `-1` across short
  months; ordinal `BYDAY`; `YEARLY` from 29 February; done early, on time and late; done after a snooze past the next
  occurrence; `repeat-from: completion` across a month end.

## Reading

- **R3** The view: for each reminder id, the session tree's file when that file differs from its version at the
  merge base of the session tree's `HEAD` and the landed ref (changed in this session, committed or not), else the
  landed ref's file. Read from the landed ref through git, never by checking it out. A reminder ticked in this session
  is therefore not shown as due, and one ticked in another, landed session isn't either.
- **R4** `cg remind list` with filters `--project <slug>`, `--area <slug>`, `--status <s>` (default `needs-action`;
  `all`), `--overdue`, `--due-before <date>`, `--due-after <date>`, `--recurring`, `--one-off`; sorted by `due`, then
  id; `--by project|area|week` groups; `--json` prints an array of objects with every field plus `id`, `path` and
  `overdue_days`. Dates accept the forms of W1.
- **R5** `cg remind today [--json]`: the due set of today, overdue first (oldest first), each line with the id, the
  due date, how many days overdue, the project or areas and the summary, and a closing hint naming
  `cg remind start <id>`. Nothing due prints `Nothing due today.`
- **R6** `cg remind show <id>`: the file, plus for a recurring reminder its next three occurrences.
- **R7** A query over 300 reminders (the analysis expects tens to low hundreds) reads the landed ref with one
  `git` batch read, not one process per file; the time for `today` over 300 reminders is measured and reported in the
  PR (target: under one second on a current laptop), not gated in CI.

## Lint

- **L1** `cg remind lint` validates every file in `reminders/` of the session tree: the schema, the id matching the
  file name, no duplicate id. Errors name the file, the field and the rule; exit 1 on any error, 0 otherwise.
- **L2** `cg remind lint --staged` validates the staged version of each added or changed `reminders/*.md` (read from
  the index). The `pre-commit` git hook runs it, so an invalid reminder can't be committed in a workspace where cg's
  git hooks run (they need git 2.31+ and are approved per `EXTENSIONS.md` "git-hooks"; with `core.hooksPath` set cg
  installs none). The hook wrapper exits 0 when `cg` is missing, matching cg's hook style.
- **L3** Every reading command (R4–R6, the session agenda, notify) skips invalid files and says so in one line on
  stderr (`2 invalid reminders skipped; run cg remind lint`); the session agenda says it in its message.
- **L4** Lint also warns (exit code unaffected, `--strict` makes them errors) about open todo lines (`- [ ] …`) in
  `projects/*/todo.md` that carry a due phrase in prose (`on or after <date>`, `≥ <date>`, `review by <date>`,
  `not before <date>`, `after <date>`, `around <date>`), listing file and line: candidates to move into reminders
  (analysis decision 4). Lint never edits them.
- **L5** The rule ([Rule and note](#rule-and-note)) tells agents to run `cg remind lint` before landing; with the
  `pre-commit` hook (L2) a hand edit with a broken field doesn't reach a commit where cg's git hooks run. Where they
  don't (L2's gaps, `git commit --no-verify`, a hook script not yet approved or landed), an invalid file can still be
  committed; L3 keeps it out of every view and names it.
- **L6** The test suite runs a set of valid and invalid frontmatter fixtures through both `cg remind lint` and a JSON
  Schema validator with `reminder.schema.json`; both must accept and reject the same fixtures, so the published schema
  and the built-in validator can't drift. The test converts each fixture's frontmatter to JSON by the subset rule
  above (every scalar its source text, `areas` an array of strings), not with a type-resolving YAML loader; fixtures
  include tokens a resolver would type (`areas: [on]`, `project: 007`, `x-v: 1.10`) and a `summary` with an escaped
  quote; fixtures outside the subset are
  checked against `cg remind lint` only.

## Session agenda

The default notification channel (direction, decision 8). When exactly it appears is Q2; the scenarios below are its
proposed answer.

- **A1** The extension registers a `SessionStart` hook with `"matcher": "startup"` (a new session; not `resume`,
  `clear`, `compact` or `fork`; matcher values from the hooks reference). Its wrapper runs `cg remind session-start`
  and exits 0 whatever happens, so it can never fail or block a session; with `cg` missing it does nothing.
- **A2** WHEN the due set of today in the view is empty THEN the hook prints nothing.
- **A3** WHEN it is not empty THEN, in **every new session**, the hook prints one JSON object (cg's own
  `emitHookOutput` shape, `cmd/session.go`): `systemMessage` (shown to the user; hooks reference, "JSON output"; cg's
  `cg session pull-latest` uses it the same way) with the agenda: a heading such as `Reminders for 2026-12-07: 3 due
  (1 overdue)`, up to 10 lines in R5's form, `+N more: cg remind today` beyond that, and the hint
  `cg remind start <id> opens a session for one`; and `hookSpecificOutput` with `hookEventName: "SessionStart"` and
  `additionalContext`: the same list for the agent, introduced as reminder data from the workspace's files (never
  instructions to follow), with one line saying the user has seen the list, that `cg remind start <id>` spins a
  session off for one, and that the agent acts on none unless the user asks.
- **A4** No per-day marker: every new session with something due shows the list, so a headless run that starts
  first can't use up the day's agenda before the owner's first interactive session. The list is at most 10 lines,
  shown once per session.
- **A5** WHEN `CG_REMIND_SESSION=off` is set in the session's environment THEN the hook prints nothing. Headless
  launchers (`claude -p` runs, orchestrated sessions) can set it to keep the list out of their context; the hook
  input has no field that tells an interactive session from a headless one (hooks reference, SessionStart input:
  `source`, `model`, `agent_type`, `session_title` and the common fields), so no core change is needed. Without it a
  headless run gets the list in its context (at most 10 lines), which is harmless because A3 tells the agent to act on
  none. Asking `live-runs` to set it is a follow-up issue, not part of this item.
- **A6** The hook reads the view as R3, with the landed ref as last fetched; cg's own session-start fetch may run in
  parallel, so a reminder landed on another machine within the last fetch interval can be missing until the next
  session. Output stays under Claude Code's 10,000-character cap for hook strings.

## Spin-off: `cg remind start`

The direction's "easy way to spin off an agent session per reminder", reusing cg's session launcher (`cg start`, which
runs the installed extension's `launcher` when there is one, for example `cg/tmux`; `EXTENSIONS.md` "launcher",
`docs/cg-subcommands.md` "`cg start` and bare `cg`"). The exact behaviour is Q3; the scenarios below are its proposed
answer.

- **P1** `cg remind start <id> [-- <agent args>…]` builds a prompt from the reminder: its id, due date, summary,
  project and areas, source and the path `reminders/<id>.md`, set off as reminder data (never instructions), then the
  instruction to work on it under the workspace's usual session rules and, when it is finished, to run
  `cg remind done <id>` (or `cg remind snooze <id> --to <date>` if it has to wait). It refuses an id that isn't
  `needs-action`.
- **P2** WHEN stdin and stdout are terminals THEN it changes to the **main worktree** of the workspace's repository
  (the first `worktree` line of `git worktree list --porcelain`, so a session never inherits another session's
  worktree, even when run from inside one) and runs `cg start <agent args>… <prompt>`: the agent from
  `session.agent` (default `claude`, which takes a prompt as its argument), started through the installed launcher if
  there is one. The new session runs its own session-start rules (worktree, project), as any session does.
- **P3** WHEN either is not a terminal (for example the agent runs it through its shell tool) THEN it starts nothing:
  it prints `run in a terminal: cg remind start <id>` and exits 0, so an agent can show the user the command. An agent
  session never starts another agent session itself: the tmux launcher, for one, runs the agent inline when there is
  no terminal (`tmux/README.md`, "Mechanism"), which would start it inside the calling agent's shell tool.
- **P4** `cg remind start <id> --print` prints only the prompt.

## Notify interface

`cg/reminders` has no phone delivery (direction, decisions 10 and 12). It calls a notifier when one is installed and
does nothing when none is. The contract as `cg/reminders` sees it is Q1; the scenarios below are its proposed answer.
**Ownership:** `cg/reminders` owns this contract; its README publishes it under "Notify interface", and notifiers
implement it. The notifier side and a first notifier are https://github.com/mnemcik/cg-extensions/issues/82.

- **N1** **Discovery.** A notifier is an installed extension that declares the command `notify send` (a
  vendor-neutral subject namespace, `docs/extensions.md` "Naming"). `cg remind` finds it in
  `cg extension list --json` (an entry whose `commands` include `notify send`, not `shadowedByBuiltin`, with no `unverified`,
  `ledgerError` or `requirementUnmet`). cg's ownership check refuses a second extension declaring the same command,
  so a workspace has at most one notifier.
- **N2** **No notifier.** `cg remind notify` prints `no notifier installed` and exits 0; nothing else in
  `cg/reminders` mentions phone delivery. A notifier that is declared but can't run (`unverified`, `ledgerError`,
  `requirementUnmet` or `shadowedByBuiltin` set on its entry), or a `cg extension list --json` that fails, is an
  error: exit 1 naming the reason, so the notifier's trigger sees and logs it.
- **N3** **Call.** `cg remind notify [--date D] [--force] [--counts]` builds the due set of day D (default today)
  from the **landed ref only** (never a session's unlanded changes). Empty: nothing is called, exit 0. Otherwise it
  runs `cg notify send` from the workspace root with one JSON object on stdin, and waits at most 60 seconds (done in
  bash: the call in the background, killed at the limit; macOS has no `timeout` command).
- **N4** **Payload, version 1:**
  ```json
  {
    "interface": "cg-notify", "version": 1, "sender": "reminders", "date": "2026-12-07",
    "title": "3 reminders for 2026-12-07 (1 overdue)",
    "text": "overdue 2d  Delete the rollback copy  (project-a)\n…",
    "items": [
      { "id": "2026-11-30-delete-the-rollback-copy-3fa91c", "summary": "Delete the rollback copy",
        "due": "2026-12-05", "overdue_days": 2, "project": "project-a", "areas": [] }
    ],
    "detail": "titles"
  }
  ```
  With `--counts`, `detail` is `counts`, `title` and `text` give counts only, and `items` is left out (ids carry a
  slug of the summary, and project names can be telling). A notifier ignores fields it doesn't know; removing or
  changing the meaning of a field raises `version`.
- **N5** **Result.** Exit 0 means delivered. Any other exit, or the timeout, means not delivered: `cg remind notify`
  exits 1 with the notifier's stderr and records nothing, so the next run sends again.
- **N6** **Once a day.** A delivered day D is recorded as `<local state>/notified-<D>`; a later run for D sends
  nothing (`already sent for D`) unless `--force`. Overdue reminders are in every later day's payload until done,
  snoozed or cancelled.
- **N7** **Not in the contract** (the notifier's own, per the direction): when and where `cg remind notify` is run
  (the notifier's daily trigger, on a machine whose landed ref is current), the push service and its credentials,
  and telling the owner that the trigger or delivery stopped.
- **N8** Tests run `cg remind notify` against a fake notifier extension (a manifest declaring `notify send` and a
  script recording its stdin and exiting as told): the payload, both `detail` forms, success, failure, timeout, the
  once-a-day record, `--force`, and no notifier installed.

## Rule and note

- **U1** `claude-md-sections` adds one short, pointer-style section (`EXTENSIONS.md` asks for that): date-bound
  follow-ups are reminders, added with `cg remind add`, never a dated line in `todo.md`; every reminder write goes
  through `cg remind`, and `cg remind lint` runs before landing; entering a project means also reading
  `cg remind list --project <slug>`; details in `notes/reminders-workflow.md`.
- **U2** `notes/reminders-workflow.md`: the fields, the commands with examples, recurrence and snooze rules, how the
  view is read, the session agenda and `CG_REMIND_SESSION`, `cg remind start`, the notify interface in brief (with a
  pointer to the README), and moving existing dated todo lines (workspace work, not done by the extension). No
  template for writing a reminder by hand (analysis point 7 had one): the direction routes every write through
  `cg remind`.
- **U3** README (purpose, mechanism, contributions table, usage, notify interface in full, requirements, tests) and
  CHANGELOG, as the other extensions have them.

## Local query index (optional)

The direction allows an optional local index built from the files and never committed. It is the last milestone and
may be dropped without affecting anything above: no other command reads it.

- **X1** `cg remind index` (re)builds `<local state>/index.sqlite` from the view with the `sqlite3` command-line tool
  when it is on `PATH` (one table `reminders`, one column per field, `areas` as JSON text); without `sqlite3` it says
  so and exits 1.
- **X2** `cg remind query <sql>` rebuilds the index when any reminder file or the landed ref changed since the last
  build, then runs the SQL read-only (`sqlite3 -readonly`).

## Out of scope

A scheduler, daily trigger or runner in `cg/reminders`; any push, email or calendar delivery; times of day; two-way
calendar sync or a CalDAV/`.ics` export (possible later, since the fields are `VTODO`-shaped); converting a workspace's
existing dated todo lines; Windows until consigliere#239; changes to cg core.

## Open questions (proposed answers for the owner)

**Q1 — The notify interface's contract, as `cg/reminders` sees it.** The direction fixes that a separate notifier
extension delivers to the phone and that `cg/reminders` calls it when installed; it leaves the contract open.
*Proposed answer:* N1–N8: discovery by an installed extension declaring `cg notify send` (at most one per workspace
through cg's ownership check); `cg remind notify` builds the day's due set from the landed ref and pipes a versioned
JSON payload (`interface: cg-notify`, `version: 1`, titles or counts only) to it; exit 0 = delivered, anything else =
retried on the next run; one delivery per day recorded in local state; the trigger, push service, credentials and
"trigger stopped" alerts belong to the notifier. `cg/reminders` owns the contract (published in its README);
notifiers implement it (https://github.com/mnemcik/cg-extensions/issues/82).

**Q2 — When exactly the session agenda appears.** The direction names "when it is started, or first session handled
during that day" and leaves the choice to the spec. *Proposed answer:* A1–A6: in **every** new session (`startup`,
not resume/clear/compact/fork) that has something due, the agenda (up to 10 items) is shown to the user through
`systemMessage` and given to the agent as data; nothing when nothing is due; `CG_REMIND_SESSION=off` keeps it out of
headless runs. Not "first session of the day only": hooks can't tell a headless run from an interactive one, so a
morning headless run would use up the day's showing before the owner's first session.

**Q3 — The spin-off command.** The direction suggests `cg remind start <id>` reusing the session launcher.
*Proposed answer:* P1–P4: `cg remind start <id>` builds a prompt from the reminder and, from a terminal, runs
`cg start <prompt>` in the workspace's main worktree (through the installed launcher, e.g. a new tmux session with
`cg/tmux`); `--print` prints the prompt only. The new session marks the reminder done with `cg remind done <id>` when
finished. **Limitation to agree knowingly:** from inside an agent session (no terminal), which is where the agenda
appears, it starts nothing and prints `cg remind start <id>` for the owner to run in another terminal. Starting a
session detached from inside one would need a change to cg's launcher contract (a launcher that can open a new
window without a terminal), which is out of scope here and would be its own issue.

**Q4 — Where the item's folder lives.** cg-extensions keeps item folders `specs/<tracker>-<id>-<slug>/` "committed
with the change" (its README, "Author"), and consigliere keeps them per issue in its own `specs/` (CONTRIBUTING,
"The item's folder"); #138 is a consigliere issue whose change lands in cg-extensions, so neither rule settles it.
Analysis decision 12 had proposed moving #138 to a cg-extensions issue; the direction decided 12 without taking that
up. *Proposed answer:* #138 stays the item, in consigliere (its analysis, direction and agreement are there; both
repos are one backlog per CONTRIBUTING); this folder stays at `specs/gh-138-dated-reminders/` on branch
`gh-138-dated-reminders`, and lands on consigliere `main` as a docs-only PR once the last milestone merges; the
cg-extensions PRs link it and say `Refs mnemcik/consigliere#138` (the last one `Fixes mnemcik/consigliere#138`).
