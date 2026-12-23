# Spec — `/match-project` passes any prompt as literal text (#410)

Implements the recommendation in [analysis.md](analysis.md), with D1 as proposed. Size **S**: this spec only, plan:
none. Written against `main` at `f8ff9b1`.

## The change

- **C1** In `templates/commands/match-project.md`, Step 1's shell fence runs `cg match -- '<prompt>'`. The step says
  to keep the `--`, and why: a prompt that starts with `-` would otherwise be read as flags.
- **C2** Step 1 says that the prompt is everything up to the last "End of the user's prompt." line, and has that line
  after `$ARGUMENTS`. A copy of the line inside the prompt is part of the prompt. (D1)
- **C3** Step 2 refers to the prompt from Step 1 instead of inserting `$ARGUMENTS` again, so `$ARGUMENTS` appears
  once in the file. (D1)
- **C4** The rest of the file is unchanged, the escape rule (`'` as `'\''`) included.
- **C5** `templates/match_project_test.go` holds an exact copy of the new text and a test that fails unless the
  embedded file, with line endings normalised to LF, equals it. This replaces `checkMatchProject` and its table test.
- **C6** The comparison in `templates/cg_init_test.go` moves to a helper both tests use. What the `/cg-init` test
  accepts, and its agreed text, don't change.
- **C7** `cmd/claude_file_history_gen.go` is regenerated with `go generate ./cmd`.
- **C8** A test in `cmd/match_test.go` runs `cg match -- <prompt>` through the root command for prompts that start
  with `-`, and checks that each is matched as text.

Not changed: `cg match` and every other command (Go), `templates/commands/cg-init.md`, and the shipped-text guard.

## Acceptance criteria

- **A1 — any first character.** With `--`, the prompts `-x garden`, `--help garden`, `-- garden` and
  `--no-auto-update garden` match the project Garden, and `-h` gives `NO_MATCH`, not the help text (C8).
- **A2 — the shell form works.** In a shell, the documented form with the escape rule passes a prompt that starts
  with `-` and holds `'`, `"`, `$`, `$(…)`, a backtick, `*`, `;`, `&&` and `|` to `cg match` as one literal argument.
  Shown in the PR description (a manual check, as in #397: Go tests don't shell out).
- **A3 — the test catches the gap.** The C5 test fails when an untagged fence holding `cg match $ARGUMENTS` is added
  to `match-project.md`, and when `--` is removed. Shown in the PR description.
- **A4 — other guards.** `TestShippedTextRunsNoWorkspaceProgram`, `TestCheckDoc`, `TestCgInitMatchesAgreedText` and
  `TestClaudeFileHistoryCoversEmbed` pass.
- **A5 — end to end.** In a Claude Code session on a throwaway workspace, `/match-project -x garden` returns the
  match. Shown in the PR description, or marked not run if no session is available.
- **A6 — CI.** `make check` passes locally; CI is green on Linux, macOS and Windows.
- **A7 — scope.** The diff touches only `templates/commands/match-project.md`, `templates/match_project_test.go`,
  `templates/cg_init_test.go`, `cmd/match_test.go`, `cmd/claude_file_history_gen.go` and
  `specs/gh-410-match-literal-prompt/`.
