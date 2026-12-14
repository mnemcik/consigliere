# Spec — `/match-project` keeps the prompt out of the shell (#397)

Implements the recommendation in [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against
`main` at `1ffc104`.

## The change

- **C1** In `templates/commands/match-project.md`, Step 1's shell fence runs `cg match '<prompt>'`. No shell fence in
  the file contains `$ARGUMENTS`.
- **C2** Step 1 says, next to the fence: run the command with the user's prompt as one single-quoted argument, every
  `'` in it written as `'\''`, and nothing else in it changed. The prompt is given right there as data, with
  `$ARGUMENTS` outside any fence.
- **C3** The rest of the file is unchanged (the data notice, the not-found rule, Step 2's three formats).
- **C4** `cmd/claude_file_history_gen.go` is regenerated with `go generate ./cmd`.
- **C5** A test in `templates/` fails if a shell fence in `commands/match-project.md` contains `$ARGUMENTS`, or if the
  file loses the `cg match '<prompt>'` fence or the `'\''` rule.

Not changed: `cg match` (Go), `templates/commands/cg-init.md` (D1 in the analysis), and the shipped-text guard.

## Acceptance criteria

- **A1 — no unquoted prompt.** No shell fence in `templates/commands/match-project.md` contains `$ARGUMENTS`; the C5
  test shows it and fails on the old Step 1 (checked by running it against the old text, shown in the PR description).
- **A2 — the guard passes.** `TestShippedTextRunsNoWorkspaceProgram` and `TestCheckDoc` pass unchanged.
- **A3 — history current.** `TestClaudeFileHistoryCoversEmbed` passes.
- **A4 — quoting works.** In a shell, the documented form with the escape rule passes prompts holding `'`, `"`, `$`,
  `$(…)`, a backtick, `*`, `;`, `&&` and `|` to `cg match` as one literal argument: shown in the PR description by
  running it against a throwaway workspace (a manual check; Go tests don't shell out, per CONTRIBUTING).
- **A5 — end to end.** `/match-project what's next for the garden` in a Claude Code session on a test workspace runs
  `cg match` without a shell error. Shown in the PR description.
- **A6 — CI.** `make check` passes locally; CI is green on Linux, macOS and Windows.
- **A7 — scope.** The diff touches only `templates/commands/match-project.md`, `cmd/claude_file_history_gen.go`, the
  test file of C5 and `specs/gh-397-match-project-quoting/`.
