# Spec — CI time: Windows test shards, then the docs-only skip (#284)

Implements the owner's decisions 1–9 on [analysis.md](analysis.md#open-decisions) (section "Refresh — 2026-11-30",
commit `b3987f9`; agreed on the issue: https://github.com/mnemcik/consigliere/issues/284#issuecomment-7340068502).
Size **M**: two PRs, each a workflow change plus measurement. The steps are in [Plan](#plan) below, so there is no
separate `plan.md` (plan: none). Each criterion is one observable result and says how it is shown. Q1–Q8 at the end
are gaps the decisions don't settle; each has a proposed answer for the owner's agreement.

Written against `main` at `cffa1ff`.

## Terms

- **The workflow:** `.github/workflows/ci.yml` (name `CI`).
- **Required CI checks:** the check runs `Lint`, `Test (ubuntu-latest)`, `Test (macos-latest)`,
  `Test (windows-latest)`, required on `main` and pinned to GitHub Actions. (`Validate PR title` and `impact-review`
  are required too, but come from elsewhere and are not touched.)
- **Experiment PR:** the first PR (`Refs #284`): Windows shards, measured knobs, the `concurrency` group, the
  `CONTRIBUTING.md` clarification.
- **Docs-only PR:** the second PR (`Fixes #284`), opened after the experiment PR merges: the docs-only skip.
- **Wall time** of a run attempt: from the attempt's start (`run_started_at`; for a first attempt this equals the
  run's creation, as the analysis measured) to the `completed_at` of the last of the four required CI checks.
- **Queue time** of a job: its `started_at` minus its `created_at`.
- **Split package:** a package whose tests are spread over several shards by test name. **Rest:** every other package.

## Facts this design relies on

Checked against the GitHub docs on 2026-12-02 unless marked as observed:

- A workflow skipped by a `paths` or branch filter leaves its required checks "Pending" and blocks the merge; a job
  skipped by a conditional reports success, and "the dependent job is skipped and may not block merging" when a job
  it needs fails; the advice is "Use `always()` with `needs` for required checks that depend on other jobs"
  ([troubleshooting required status checks](https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks)).
  `skipped` counts as a successful check status (same page).
- `always()` runs "even when canceled"; the docs recommend `!cancelled()` for tasks that could hang, which doesn't
  apply to a job that only reads results
  ([expressions](https://docs.github.com/en/actions/reference/workflows-and-actions/expressions)). A cancelled run
  must not leave a skipped (= successful) `Test (windows-latest)`, so the aggregate uses `always()`.
- `needs.<job_id>.result` is `success`, `failure`, `cancelled` or `skipped`
  ([contexts](https://docs.github.com/en/actions/reference/workflows-and-actions/contexts)). How a matrix job's legs
  roll up into that one value is **not documented**, so the aggregate doesn't rely on it alone (C4).
- Concurrency: a new run in a group cancels the group's *pending* run by default, and with `cancel-in-progress: true`
  also its *running* one; `cancel-in-progress` takes an expression; `github.run_id` is unique per run
  ([control workflow concurrency](https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency)).
  So every run that is not a `pull_request` run gets a group of its own, or two quick merges to `main` would cancel
  the first `push` run's pending successor.
- On `pull_request`, `GITHUB_SHA` is the PR's merge commit and `GITHUB_REF` is `refs/pull/<n>/merge`
  ([events](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows)). The
  docs don't state the merge commit's parent order; *observed:* the first parent is the base branch tip. The
  docs-only check (D2) therefore fails safe when that doesn't hold.
- `actions/download-artifact` (first party, `@v8`) downloads artifacts of the current run with no token or extra
  permission (its README).
- *Observed:* a matrix job `name: Test` over `os` produces the checks `Test (ubuntu-latest)` etc. (today's required
  check names). A job's `name:` is the check run's name.

## Experiment PR

### The change

- **C1 Shards.** `windows-latest` leaves the `test` matrix, which keeps `ubuntu-latest` and `macos-latest`, its name
  `Test` and its steps (`go test -v -race -coverprofile=coverage.out ./...`, coverage upload). A new matrix job runs
  the Windows tests as shards, `fail-fast: false`, with one matrix entry per shard (`include:`): a split package, the
  shard's index and the package's shard count, or the rest. Its name is `Windows shard (<package> <i>/<k>)` (or
  `Windows shard (rest)`), which no required check uses. The starting plan is `cmd` ×5, `internal/worktree` ×1,
  `internal/share` ×1, rest ×1, so N = 8 jobs (Q1).
- **C2 What a split-package shard runs**, in bash, from the package directory:
  1. `go test -c` with the run's flags (`-race`, `-cover` unless C6 drops them) builds the package's test binary
     once.
  2. The binary lists its tests (`-test.list '.*'`); the list is sorted. The shard's slice is entry *j* of that list
     where *j* mod *k* = *i* − 1. (No package in the repo has `Fuzz` or `Example` functions today; the list keeps
     whatever it prints, so one added later is not dropped.)
  3. The binary runs with `-test.run '^(<slice names>)$'`, `-test.v`, `-test.timeout=10m` and, with coverage,
     `-test.coverprofile`. An empty slice is a failure, not a pass.
  4. The full list and the slice are written to an artifact `windows-shard-<package>-<i>`, uploaded only after the
     tests passed.
- **C3 The rest shard** runs `go test -v -race -coverprofile=… <packages>` over `go list ./...` minus the split
  packages, computed at run time, so a new package lands there automatically and the light packages keep Go's test
  cache. It writes the package list to an artifact `windows-shard-rest`.
- **C4 The aggregate.** A job with `name: Test (windows-latest)`, `runs-on: ubuntu-latest`, `needs:` the shard job,
  `if: always()`. It fails unless `needs.<shards>.result` is `success` **and** all N shard artifacts are present
  **and**, per split package, the slices are disjoint and their union equals the full list (every shard's full list
  identical). It checks nothing out and runs no repository code. `Build` then `needs: [lint, test, <aggregate>]`.
- **C5 Concurrency.** At the workflow level:
  `group: ci-${{ github.event_name == 'pull_request' && github.event.pull_request.number || github.run_id }}` and
  `cancel-in-progress: ${{ github.event_name == 'pull_request' }}` (decision 8). `push` and `workflow_dispatch` runs
  each get their own group and are never cancelled by it.
- **C6 Windows-only knobs** (decision 3), each tried as an A/B variant on the branch before the PR, adopted only by
  the Q2 rule: no `-race` on Windows; no coverage on Windows; `setup-go` cache variants (`cache: false`; the default);
  Go cache and temp directories on another drive if the runner has one. Linux and macOS keep `-race` and coverage
  whatever the result. Coverage, if kept on Windows, is uploaded per shard (`coverage-windows-<shard>`); nothing reads
  these artifacts.
- **C7 `CONTRIBUTING.md`**, "Safety", workflows bullet (decision 7): the sentence on a job named like a required
  check gains an exception: an aggregate job that `needs` every job it stands for, runs with `always()`, and fails
  unless all of them succeeded (`Test (windows-latest)` over the Windows shards) is allowed; a job named
  `impact-review` is always rejected. Nothing else in `CONTRIBUTING.md` changes; the "CI (… tests on Linux, macOS and
  Windows …)" line stays true.
- **C8 Comments.** `ci.yml` says, next to the shard job and the aggregate, why Windows is sharded, that the aggregate
  carries the required name and why it uses `always()`, and how to change the shard plan.

Not changed: the triggers, `permissions: contents: read`, `Lint`, the Linux and macOS test steps, `Build`'s steps,
every other workflow, branch protection and the required check names (decisions 4, 7). No new third-party action.

### Measurement (decision 6)

- **M1 Baseline:** wall time, per-job durations and critical path of the last ≥ 10 successful `pull_request` runs on
  `main`'s `ci.yml` before the branch's first push, by the analysis's API method. A small script does it; it is
  committed as `specs/gh-284-ci-time/measure.sh` (history, like the analysis) (Q3).
- **M2 A/B of the knobs and the plan:** `workflow_dispatch` runs on the branch, one at a time (so the 20-job cap
  doesn't skew them), ≥ 3 runs per variant; metric: the slowest Windows shard's duration per run.
- **M3 Result:** after the PR is opened, its final head's `pull_request` run plus full re-runs
  (`gh run rerun <id>`, all jobs) until there are ≥ 10 successful attempts; wall time p50/p90, per-shard durations,
  shard queue p90, critical path. The numbers go in the PR description.

### Acceptance criteria

- **A1** Branch protection is untouched and the PR's checks show `Lint`, `Test (ubuntu-latest)`,
  `Test (macos-latest)` and `Test (windows-latest)` (the aggregate) green; no job other than the aggregate is named
  like a required check. *Shown by:* the PR's checks list and `ci.yml`.
- **A2 No test dropped:** on every M3 attempt the aggregate's coverage check passed, and the rest shard's package
  list plus the split packages equal `go list ./...` on Windows. *Shown by:* the aggregate's log, linked in the PR.
- **A3 The aggregate fails closed:** a `workflow_dispatch` run on the branch with one shard made to fail (a temporary
  commit, reverted before the PR) shows `Test (windows-latest)` failed, and a cancelled run shows it failed or
  cancelled, never skipped or successful. *Shown by:* the two run links in the PR.
- **A4 Concurrency:** a second push to the PR while a run is in progress cancels the first run; `push` runs on `main`
  are never cancelled by the group. *Shown by:* the cancelled run's link (from M3 or a push during review); the
  expression in `ci.yml`.
- **A5 Target (decision 6):** M3 wall p50 ≤ 240 s and shard queue p90 ≤ 10 s. A target, not a gate.
- **A6 Keep-or-drop rule (decision 6):** shards are kept if M1 p50 − M3 p50 ≥ 60 s, even when A5 is missed. If they
  save less, the PR drops C1–C4, C7 and the shard parts of C8 before merge and keeps only C5 (and any C6 knob that
  still applies to a single Windows job), and says so. *Shown by:* the PR description's numbers and its final diff.
- **A7 Knobs:** each C6 knob's M2 numbers are in the PR description with "adopted" or "not adopted" by the Q2 rule.
- **A8 macOS (decision 9):** not sharded. If M3 wall p50 > 240 s with macOS last in most attempts, the PR says so,
  as input for a follow-up the owner decides.
- **A9** `CONTRIBUTING.md` changes only as C7. *Shown by:* the diff.

## Docs-only PR (decision 2)

### The change

- **D1** On `pull_request` runs only, in every job of the workflow that checks out (`Lint`, `Test`, the Windows
  shards, `Build`; the aggregate checks nothing out and passes on the shards' results), a step right after checkout
  decides whether the PR is docs-only; checkout uses `fetch-depth: 2`. When it is, the job's remaining steps are
  skipped by step-level `if:` and the job succeeds. There is no job-level `if:` and no `paths` filter, since either
  can leave a required check pending or unexpanded.
- **D2 Docs-only** means: `HEAD` has two parents, and `git diff --name-only --no-renames HEAD^1 HEAD` lists at least
  one path, every path ends in `.md`, and no path is code. Code is everything under `templates/` and every Markdown
  file a test reads (Q4). If the command fails, `HEAD` isn't a merge, or the list is empty, the job runs everything.
  `--no-renames` makes a file moved out of a code path count as a deletion there. The step reads no event fields.
- **D3** `push` and `workflow_dispatch` runs always run everything. The skip is safe only while `main` requires
  up-to-date branches (decision 4); the step's comment says so.
- **D4 Issue note (decision 5):** when this PR merges, #284 gets a comment that the macOS no-runner cancellations are
  out of scope (GitHub-side; re-run is the workaround).

### Acceptance criteria

The docs-only PR's own diff changes `ci.yml`, so it can never be docs-only itself; the skip is first seen live on the
next docs-only PR after it merges. So the classification (D2) is a small bash script,
`.github/scripts/docs-only.sh`, that reads a path list on stdin and prints `docs-only` or `code`; the workflow step
feeds it the diff and logs the list and the decision. It reads no event field and needs nothing beyond
`contents: read`.

- **B1 Classification:** the script gives `docs-only` for root, `docs/` and `.github/` Markdown, and `code` for: a
  path under `templates/`; a test-read Markdown file (Q4); any non-`.md` path; a mixed list; an empty list. *Shown
  by:* the script's own check over these cases (`.github/scripts/docs-only.sh --self-test`), run in the `Lint` job
  before the skip decision and locally, with output in the PR.
- **B2** The PR's own head runs everything, and the step's log shows `code` with the diff it read. *Shown by:* its
  checks and log.
- **B3 Fail safe:** with the script made to fail, or a non-merge `HEAD`, the step decides `code`. *Shown by:* the
  self-test cases for both.
- **B4 Live:** the first docs-only PR after the merge shows the four required CI checks green with the lint and test
  steps skipped, and the next `push` run on `main` ran everything. *Shown by:* both run links, posted on #284 with D4
  (#284 is closed by the merge, the comment still goes there).

## Plan

1. Experiment branch: C1–C4 with the starting plan; A3 runs; M1 baseline.
2. M2: the plan variant(s) of Q1 and the C6 knobs, one at a time; adopt per Q1/Q2.
3. C5, C7, C8; own independent review until clean; open the experiment PR with the M1/M2 numbers.
4. M3 on the head; apply A6; update the description with the numbers; carry the PR to merge.
5. Docs-only branch from `main` after the experiment merges: D1–D3 and the script; B1–B3; review; PR `Fixes #284`;
   to merge; B4 and D4 on the issue.

## Questions for the owner (gaps, each with a proposed answer)

- **Q1 Shard plan and N.** The analysis puts N at 6–8 without saying how jobs are spread over packages. *Proposed:*
  per-package shard counts, starting at `cmd` ×5, `internal/worktree` ×1, `internal/share` ×1, rest ×1 (N = 8); M2
  also tries `cmd` ×4 (N = 7); the smaller N is kept unless the larger one's slowest-shard p50 is ≥ 15 s lower.
- **Q2 "Clear win" for a knob (decision 3).** *Proposed:* adopted if its slowest-shard p50 over ≥ 3 runs is lower
  than without it by ≥ 15 s **and** ≥ 10 %, and no run of it is slower than the slowest run without it.
- **Q3 How "≥ 10 PR runs" are obtained (decision 6).** *Proposed:* the baseline is M1 (≥ 10 recent PR runs on `main`,
  recomputed, not the analysis's figures); the result counts full re-run attempts of the final head's `pull_request`
  run (M3); `workflow_dispatch` runs (M2) count only for the knob and plan choice.
- **Q4 Test-read Markdown outside `templates/` (decision 2).** The analysis said no test reads `docs/` or root
  Markdown; on `cffa1ff` `internal/extension/skills_template_test.go` reads `docs/templates/extension-skill/SKILL.md`
  and `EXTENSIONS.md`. *Proposed:* code also includes `docs/templates/` and `EXTENSIONS.md`, listed next to
  `templates/` in the step with a comment naming the test; a later test that reads another Markdown file adds it there
  (the `push` run on `main` is the backstop).
- **Q5 `Build` and the skip.** Decision 2 says "each job"; `Build` is not required. *Proposed:* `Build` skips too (it
  builds only Go, which a docs-only PR doesn't change).
- **Q6 If the shards are dropped (A6).** *Proposed:* the `CONTRIBUTING.md` clarification is dropped with them, since
  no aggregate job would remain; the experiment PR then carries C5 (and any applicable knob) only.
- **Q7 Which PR closes #284.** *Proposed:* the experiment PR says `Refs #284`, the docs-only PR `Fixes #284`.
- **Q8 Plan document.** *Proposed:* size M with the plan as this spec's [Plan](#plan) section, so the agreement names
  "plan: none".
