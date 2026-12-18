# Spec — `/cg-init` runs only fixed commands (#408)

Implements the recommendation in [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against
`main` at `d458711`.

## The change

- **C1** In `templates/commands/cg-init.md`, no shell fence contains `$ARGUMENTS`. The user's text is given as data,
  with `$ARGUMENTS` outside any fence.
- **C2** The step has exactly two command fences, `cg init` and `cg init --force`, and says which to run: `cg init`
  when the user's text is empty or only whitespace, `cg init --force` when it is exactly `--force` apart from
  surrounding whitespace.
- **C3** For any other text, the step says to run no command and to tell the user that `/cg-init` accepts only
  `--force`.
- **C4** The rest of the file is unchanged in substance (frontmatter including `argument-hint: "[--force]"`, the
  not-found rule and its install pointers, reporting the output).
- **C5** `cmd/claude_file_history_gen.go` is regenerated with `go generate ./cmd`.
- **C6** A test in `templates/` fails if a shell fence in `commands/cg-init.md` contains `$ARGUMENTS`, if a shell fence
  there runs any command other than `cg init` or `cg init --force`, or if either of those two fences is missing.

Not changed: `cg init` (Go), `templates/commands/match-project.md`, and the shipped-text guard.

## Acceptance criteria

- **A1 — no user text in a command.** No shell fence in `templates/commands/cg-init.md` contains `$ARGUMENTS`, and
  its shell fences are exactly `cg init` and `cg init --force`; the C6 test shows it and fails on the old step
  (checked by running it against the old text, shown in the PR description).
- **A2 — the guard passes.** `TestShippedTextRunsNoWorkspaceProgram`, `TestCheckDoc` and
  `TestMatchProjectQuotesThePrompt` pass unchanged.
- **A3 — history current.** `TestClaudeFileHistoryCoversEmbed` passes.
- **A4 — end to end.** In a Claude Code session in a throwaway directory, `/cg-init` runs `cg init`,
  `/cg-init --force` runs `cg init --force`, and `/cg-init --force; echo hi` runs no command and names `--force` as
  the only accepted argument. Shown in the PR description; marked not run if no session is available.
- **A5 — CI.** `make check` passes locally; CI is green on Linux, macOS and Windows.
- **A6 — scope.** The diff touches only `templates/commands/cg-init.md`, `cmd/claude_file_history_gen.go`, the test
  file of C6 and `specs/gh-408-cg-init-quoting/`.
