# Plan — `cg/reminders` (#138)

How [spec.md](spec.md) is delivered. Size **L** (CONTRIBUTING's scale: several milestones, a new extension). The
direction on #138 replaces the analysis's two milestones (decision 13); they are re-cut here around the session as
the default channel, with phone delivery moved to a separate notifier
(https://github.com/mnemcik/cg-extensions/issues/82).

## Where the work lands

- **cg-extensions:** the extension `reminders/` (manifest, `bin/cg-remind`, hook and git-hook wrappers, fragment,
  note, schema, tests, README, CHANGELOG), a row in the README's extension table, and a CI job running
  `reminders/tests/run.sh` on the same OS matrix as the `shopping` job. The job installs Python with `jsonschema`
  (for L6, as the `manifests` job does) and a released cg (for M3's tests, which install a fake notifier
  extension and dispatch `cg notify send`): the job pins one exact cg release (v2.0.0 when this was written; a later
  version only by a deliberate bump, never below 2.0.0), downloads its asset for the runner's OS and architecture
  (`consigliere_<version>_<os>_<arch>.tar.gz`) and checks it against that release's `checksums.txt`. A test whose tool is missing locally skips and says so.
- **cg-extensions-registry:** the `index.json` entry (step R below).
- **consigliere:** this folder, landed as a docs-only PR (Q4). No cg core change.

One PR per milestone in cg-extensions, each opened when its milestone is done and reviewed, each bumping the manifest
`version` and the CHANGELOG. Each says `Refs mnemcik/consigliere#138`; the last one merged says
`Fixes mnemcik/consigliere#138`.

## Milestones

### M1 — Store, schema, commands, lint (`0.1.0`)

Scope: spec Terms, Extension shape (commands, `pre-commit` git hook, fragment, note; no session hook yet), Store
(S1–S6), Writes (W1–W8), Recurrence (R1–R2), Reading (R3–R4, R6–R7), Lint (L1–L6), Rule and note (U1–U3, the parts that
exist at M1).

Steps:
1. `reminders/schema/reminder.schema.json` and the valid/invalid frontmatter fixtures.
2. `bin/cg-remind`: root resolution (the `shopping` writer order), frontmatter read/write, the validator, day-number
   date arithmetic, ids, the landed ref from `.cg.json`, the view (R3) with one `git cat-file --batch` read.
3. `add`, `edit`, `done`, `snooze`, `cancel` with the W6 landed-state check; `list`, `show`; `lint`, `lint --staged`.
4. Recurrence engine with the R2 cases.
5. `git-hooks/lint.sh`, fragment, `notes/reminders-workflow.md`, README, CHANGELOG, manifest.
6. `tests/run.sh`: every scenario of the scope; the schema/validator agreement check (L6); two real worktrees
   adding and changing reminders and landing without conflict (S3); the timing of R7, reported in the PR.

Acceptance: every M1 scenario has a passing test on Linux and macOS; `cg extension install` of the branch into a
scratch workspace applies cleanly and `cg remind add`/`list`/`done` work there.

### M2 — Session agenda and spin-off (`0.2.0`)

Scope: Session agenda (A1–A6), Spin-off (P1–P4), `today` (R5, whose hint names `cg remind start`), the note and
README parts.

Steps: `cg remind session-start` and its `SessionStart` wrapper (`matcher: startup`); `CG_REMIND_SESSION=off`;
`cg remind today`; `cg remind start` with the terminal check, the main-worktree change and `cg start`; tests feeding
fixture hook input and checking the JSON output (something due, more than 10 due, nothing due, off, invalid files
skipped, a second session the same day getting the full list again: A4), and `start` with a fake `cg start` (terminal and non-terminal paths, run from a linked worktree, `--print`).

Acceptance: every M2 scenario has a passing test; in a scratch workspace a new Claude Code session shows the agenda
to the user (checked by hand, reported in the PR); a follow-up issue is filed asking
`live-runs` to set `CG_REMIND_SESSION=off` for its headless runs.

### R — Registry entry (after M2 merges)

A PR to `mnemcik/cg-extensions-registry` adding to `index.json`:
`name: "reminders"`, a description in the registry's style ending `(cg 2.0+)`, `repo:
"https://github.com/mnemcik/cg-extensions"`, `path: "reminders"`, `latestVersion` = the merged manifest version,
`manifestUrl: "https://raw.githubusercontent.com/mnemcik/cg-extensions/main/reminders/cg-extension.json"`, validated
by the registry's schema check. Later milestones bump `latestVersion` in a PR of their own. From then on
`cg extension install cg/reminders` works.

### M3 — Notify interface (`0.3.0`)

Scope: Notify interface (N1–N8), the README's "Notify interface" section (the published contract), the note's
pointer.

Steps: notifier discovery through `cg extension list --json`; payload builder (both `detail` forms); the call with a
60-second timeout; the once-a-day record and `--force`; tests with a fake notifier extension installed into a scratch
workspace.

Acceptance: every N scenario has a passing test; https://github.com/mnemcik/cg-extensions/issues/82 is told on the
issue that the contract is published, with a link to the README section.

### M4 — Local query index (`0.4.0`, optional)

Scope: X1–X2. Done only if the owner still wants it after using M1–M3; dropping it changes nothing else. Tests skip
when `sqlite3` is missing and say so.

## Order and dependencies

M1 → M2 → R → M3 → M4. M3 needs nothing from M2 and may go before it if the notifier
(https://github.com/mnemcik/cg-extensions/issues/82) is ready first. The notifier itself is not part of this plan.

## Risks

- **Bash recurrence arithmetic** is the most intricate part; R2's cases are written first and drive it.
- **The view (R3)** depends on reading the landed ref correctly under each landing strategy; tests cover `local` and a
  remote-tracking ref.
- **`systemMessage` display at SessionStart** is documented generally (hooks reference, "JSON output") and used by cg's
  own session hook; M2's manual check confirms it in a real session.
- **Windows** waits on consigliere#239; the README says so.
