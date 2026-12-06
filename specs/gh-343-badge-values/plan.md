# Plan — #343

Size **M**, delivered as **two PRs** under this issue (decision 7), each with an independent review before it opens
and after each substantive push. Each PR description has the "Impact on workspaces" section CONTRIBUTING asks for.

| PR | Branch | Title (Q5) | Scenarios | Description says | Release |
|---|---|---|---|---|---|
| 1 | `gh-343-badge-values` | `fix: neutralise badge values on output and build paths only from path-safe ones` | O1–O8, P1–P7, D1 (read part), D2 (`cg active`), T1 (helper, path-safety test), T2, T3 (PR 1 part), T4 | `Part of #343` | patch |
| 2 | `gh-343-badge-values-write` | `fix!: cg session set-context accepts only names for --area and --project` + `BREAKING CHANGE:` footer | N1–N5, X1–X4, D1 (write part), D2, D3, T1 (name rule), T2, T3 (PR 2 part), T4 | `Fixes #343` | major; merges only on the owner's go (spec Q5) |

PR 1 says `Part of #343` rather than CONTRIBUTING's `Fixes #NNN` because the issue stays open for PR 2 (decision 7).
PR 2's "Impact on workspaces" names the changed set-context line in every workspace's session-start gate (D3) and the
refusal of non-name values.

**Order and base.** PR 1 starts after the agreement, on this branch (the specs folder is committed with it). PR 2
starts from `main` once PR 1 has merged (it uses PR 1's helper for its error text and its tests sit next to PR 1's).
After every update from `main`: compare `git diff <base>...<head> | git patch-id --stable` before and after, list
the files that landed since and overlap the branch, and say both on the PR.

**Every milestone:** each new test fails before its change; guard tests get the mutation check of T4. `make check`
passes. Neither PR touches `templates/` hook wrappers, skills or the status-line script (D3's gate text is a Go constant),
so `go generate ./cmd` isn't needed. Both PRs have platform-specific
rules (P6, device names, case-insensitive file systems in X1), so CI runs on the pushed branch (`gh workflow run
ci.yml --ref <branch>`) before each PR opens. The Windows rules of CONTRIBUTING apply: paths through `filepath`;
files closed before removal in tests.

## PR 1 — read side (M1)

- `internal/session/sanitize.go` (new): `Neutralise(s string) string` (O1, Q1). `pathSafe(v string, windows bool)
  bool` and `PathSafe(v string) bool` (passes `isWindows`); `isDeviceName(v string) bool` shared with PR 2.
- `internal/session/lifecycle.go`: `findResume` returns nothing for a project that isn't path-safe (P1); that covers
  `IsPaused`, `pausedIn`, `FindResume`, `HandOver` and `EndSession` (P2, P3, P5).
- `internal/session/statusline.go`: `renderBadge` neutralises area and project before the replacer (O5);
  `resolveColor` reads a file only for a path-safe value (P4, P6).
- `internal/session/gate.go`: `pausedNotice` neutralises its lines (O7, Q3).
- `cmd/active.go`: text and `--slugs` print neutralised values; the duplicate check keys on the stored value (O2,
  O3, O7); `--json` untouched (O4). Help text (D2).
- `cmd/session.go`: confirmation line and `printResumeNotice`'s project name (O6).
- `cmd/worktree.go`: the other-session warning's project (O6); with Q2 agreed, its repo and paths, and `cg worktree
  list --session`'s columns.
- `docs/cg-subcommands.md`: "Session badge file" (D1, read part).
- Tests: table tests for `Neutralise` (each range's edges, a kept ZWJ / variation selector, invalid UTF-8 per Q1,
  plain text unchanged) and `pathSafe` with both platform values; `cg active` text / `--slugs` / `--json` with a
  hand-written badge holding an escape, a tab and a newline; a status-line test of the same badge; `cg active` and
  `cg session end` with a badge project `../x` and a `resume.md` planted at the escaped location (P2, P3); a
  `MyProject` badge with `projects/MyProject/resume.md` and a coloured README (P5); `con` on both platform values
  of `pathSafe`, and a status-line test on Windows only (P6); a `projects/<dir with ESC>/resume.md` in the gate and
  `cg active` (O7; skipped on Windows, which can't create such a name).

## PR 2 — write side (M2)

- `internal/session/sanitize.go` (or `names.go`): `ValidName`, `ValidAreaList` (T1, Q4).
- `internal/session/context.go`: `WriteContext` checks the claim before `MkdirAll` (N1).
- `cmd/session.go`: `runSessionSetContext` trims and joins the area list (N2), reports rule errors naming the flag
  (N3), then after the claim runs the existence check over `session.Checkouts(wsRoot)` and prints X2's warnings to
  stderr (X1–X4). Flag help and `Long` (D2).
- `internal/session/gate.go`: the set-context block's `--area` form (D3).
- `docs/cg-subcommands.md`: "Session badge file" and the subcommand table row (D1, write part).
- Existing tests that claim non-name values: switch them to names, or write their badge files directly where they
  test read-side behaviour (T4).
- Tests: the N3 table (each refused class, on all platforms), `a, b` → `a,b`, empty elements, the badge file
  unchanged after a refusal, `--worktree` not recorded after a refusal; X2 warnings for a missing project and a
  missing area, none when the folder exists only in another worktree (a second worktree of a temp repo), a
  differently cased folder still warned (runs on all three platforms); `WriteContext` refusing directly (N1).

## Risks

- **Agents blocked at session start (PR 2):** an agent that passes a non-name gets an error instead of a badge. The
  error says the rule, and existence only warns, so a fresh or unlanded project can still be claimed. The
  `BREAKING CHANGE` footer and the major release keep it from reaching auto-updating users silently.
- **The extension's list drifts:** O1 copies cg-extensions `1fe901a`'s list. If the extension changes its list
  later, the two differ until one is updated; the helper's comment names the source and commit.
- **#352** (a status line of cg's own, open) renders the same values; whichever lands second uses the helper.
