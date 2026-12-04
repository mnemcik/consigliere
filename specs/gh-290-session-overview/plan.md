# Plan — #290

Size **M** overall, in three PRs across three repos, in this order. Each PR gets the author's independent review
before it opens and after each substantive push; each merge is the maintainer side's. Scenarios are the spec's
([spec.md](spec.md)): A (core), B (extension), C (registry), acceptance criteria 1–16.

**Base:** each branch starts from its repo's `main` as it is when the step starts; line references in the spec are
re-checked then. After any rebase, compare `git diff <old-base>...<old-head> | git patch-id --stable` with the same
for the new base and head, list the files that landed since and overlap the branch, and say both on the PR.

## Step 0 — split out the todo question (decision 2)

When implementation starts, the author files one issue in mnemcik/consigliere: "cg doesn't record who acts next for
a todo", taken from #290's second note (the problem only, no solution), and links it from #290. The maintainer side
triages it.

## Step 1 — core: `cg active --all` (this repo, size S)

Branch `gh-290-session-overview` (this one), PR title `feat(active): --all lists every badge with a stale state, an
RFC 3339 time and the worktree`. The description says `Part of #290` (the issue closes with step 2).

- `internal/session/active.go`: `ActiveOptions` gains `All bool`; with it, `ActiveProjects` keeps badges without a
  project and outside their window, marks the latter `StateStale` (new constant `"stale"`), and doesn't apply
  `ExcludeSessionID`. `ActiveSession` gains `Worktree string` from the badge. Without `All`, the code path and
  results stay as they are (A4).
- `cmd/active.go`: the `--all` flag; refusal with `--slugs` (A5); the JSON record gains `mtime_rfc3339`
  (`time.RFC3339`, local zone) and `worktree` after the existing six keys (A3); `--all` passes `All` and no
  excluded ID.
- Tests (`internal/session/active_test.go`, `cmd/session_test.go` or a new `cmd/active_test.go`): criteria 1–6, with
  file times set by `os.Chtimes` and an injected `Now`; existing tests updated only for the added JSON keys. Each new
  test fails before its change; the A5 refusal and the A4 unchanged-default test also get a mutation check (remove
  the guard, see the test fail, restore). Windows rules from CONTRIBUTING: paths built with `filepath`, JSON compared
  decoded.
- Docs (A8): `cg active --help`, `docs/cg-subcommands.md`, `templates/notes/selecting-next-project.md`.
- `make check` green; CI green on the three platforms.

Then the cg release that ships it, through the usual release PR and the owner's go (Q3).

## Step 2 — the extension (mnemcik/cg-extensions, size M)

After the step-1 release exists. Its own worktree of cg-extensions on a fresh branch `gh-290-session-overview` from
`origin/main`; PR title `feat(session-overview): cg overview, sessions grouped by who acts next (0.1.0)`; description
`Fixes mnemcik/consigliere#290`.

- `specs/consigliere-290-session-overview/` with byte-identical copies of the agreed `analysis.md`, `spec.md` and
  `plan.md` (Q10), `session-overview/cg-extension.json` (B1), `bin/cg-overview` (B2–B16), `README.md`, `CHANGELOG.md` (B17), the row
  in the repo README, `tests/run.sh` and its CI job (B18).
- `bin/cg-overview` structure: argument parsing; one `draw` function that runs both sources (B3) into temp files
  removed on exit, joins and groups them with one `jq` program (B4–B10), and prints; `--watch` loops over `draw` with
  a "first seen waiting" record keyed on `sessionId`, else the background `id` (B15), kept as a JSON object in a temp file that each draw's `jq` reads and
  rewrites (bash 3.2 has no associative arrays; B18). The 10 s limit on `claude agents` is a background job killed
  after 10 s (no `timeout` on macOS). The workspace root is settled first (Terms) and
  both `cg active` (without `CG_WORKSPACE`) and `git -C <workspace> worktree list --porcelain` run there; paths are canonicalised with `cd -P` before the at-or-under test
  (B5, the check saw `cwd` reported with symlinks resolved).
- `tests/run.sh`: fake `claude` and `cg` print fixtures chosen by environment variables; a fake workspace with a
  linked worktree for B5; criteria 8–16. Each test fails before its code exists.
- Live check (spec, "Live"): one scratch session on a private tmux socket and a scratch folder, never a workspace or
  the default or `cg` tmux servers; result recorded on the PR.
- Security (cg-extensions README, Safety): a command the user types, no hooks, no writes, runs `cg` and `claude`
  from `PATH`, no new dependency beyond `jq` (already used by other extensions).

## Step 3 — registry entry (mnemcik/cg-extensions-registry, size S)

After step 2 merges: the `session-overview` entry at the merged commit (C1), PR `feat: add session-overview`,
validated by the registry CI.

## Risks

- **Claude Code changes `claude agents --json`** (agent view is a research preview). Mitigation: only the
  documented fields are read; anything unexpected is "status unknown" or "agent status unavailable", never idle
  (B12, Q8); the runner-up (hook-recorded state) stays the exit path (analysis, Durability).
- **Step 2 waits on a cg release.** Only the extension's merge waits; its code and tests can be written earlier
  against fakes, but the PR opens after the release (Q3).
- **`cg active` readers that compare whole JSON records** would see two new keys (A3). None in this repo or
  cg-extensions does (searched for `active --json` and `cg active` at `21ff738` / `c13c4f9`: only the
  note's table row); searched again at implementation and listed on the PR.
- **Badges outside their window pile up** in `--all` output on machines where sessions crash often; they show only
  with `--all` and in the overview only with `--stale`.
