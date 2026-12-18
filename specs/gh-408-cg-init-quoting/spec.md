# Spec — `/cg-init` runs only fixed commands (#408)

Implements the recommendation in [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against
`main` at `d458711`.

## The change

- **C1** In `templates/commands/cg-init.md`, no shell fence contains `$ARGUMENTS`. The user's text is given as data,
  with `$ARGUMENTS` outside any fence, and the step says that if nothing appears there, the text is empty.
- **C2** The step has exactly two command fences, both `bash`: one whose body is `cg init` and one whose body is
  `cg init --force`. It says which to run: `cg init` when the user's text is empty or only whitespace,
  `cg init --force` when it is exactly `--force` apart from surrounding whitespace.
- **C3** The step says to run exactly one command, the one the text selects, and never `cg init --force` unless the
  text is `--force`, even when `cg init`'s output suggests it (on an existing workspace it prints
  "Use `cg init --force` to re-initialize."): report the output instead.
- **C4** For any other text, the step says to run no command and to tell the user that `/cg-init` accepts only
  `--force`. It may point a user who asked for the wizard to run `cg init --wizard` in their own terminal, as inline
  code in prose, never in a fence.
- **C5** The rest of the file is unchanged in substance (frontmatter including `argument-hint: "[--force]"`, the
  not-found rule and its install pointers, reporting the output).
- **C6** `cmd/claude_file_history_gen.go` is regenerated with `go generate ./cmd`.
- **C7** A new test file `templates/cg_init_test.go` holds a checker `checkCgInit(doc string) []string`, built on the
  existing `splitFences` and `shellFences` helpers, and two tests:
  - a file test that runs it on `commands/cg-init.md` and fails on any problem;
  - a table test with one good case and bad cases for at least: the old fence `cg init $ARGUMENTS`;
    `cg init "$ARGUMENTS"`; a third shell fence (`cg init --wizard`); a missing `cg init --force` fence; a duplicated
    fence; both commands in one fence; the two commands in a `text` fence instead of a shell fence; an untagged fence
    holding `cg init $ARGUMENTS` next to the two correct fences; an untagged fence holding `echo $ARGUMENTS` (not a
    `cg` line); an unclosed fence; the `$ARGUMENTS` data line missing; `$ARGUMENTS` in an inline code span; `$0`,
    `$1` or `$ARGUMENTS[0]` anywhere (prose, inline code or a fence); an untagged fence holding `echo $0`.

  The checker reports:
  - `$ARGUMENTS` inside any fence, whatever its info string;
  - a shell fence whose trimmed body is not exactly `cg init` or `cg init --force`;
  - a fence that is not a shell fence (untagged, `text` or other) with a line that, trimmed, starts with `cg` or
    `$ cg`;
  - either of the two bodies missing or appearing more than once among the shell fences;
  - a file whose fences don't parse (the `bad` result of `splitFences`);
  - `$ARGUMENTS` not appearing exactly once outside the fences, on a line of its own (the data line), or appearing in
    an inline code span;
  - any of Claude Code's other argument placeholders anywhere in the file: `$ARGUMENTS[`, or `$` followed by a digit
    (https://code.claude.com/docs/en/skills, "Available string substitutions");
  - any untagged fence (the file needs none; a fence without an info string is not checked as a shell fence).

  (Amendment 1, from the author's own security review of the implementation: the first five rules missed indexed
  placeholders, inline code spans and non-`cg` lines in untagged fences.)

Not changed: `cg init` (Go), `templates/commands/match-project.md`, and the shipped-text guard.

## Acceptance criteria

- **A1 — no user text in a command.** No shell fence in `templates/commands/cg-init.md` contains `$ARGUMENTS`, and
  its shell fences are exactly `cg init` and `cg init --force`, once each; the C7 file test shows it, and the C7
  table test shows the checker reports the old step and the other bad cases.
- **A2 — the guard passes.** `TestShippedTextRunsNoWorkspaceProgram`, `TestCheckDoc` and
  `TestMatchProjectQuotesThePrompt` pass unchanged.
- **A3 — history current.** `TestClaudeFileHistoryCoversEmbed` passes.
- **A4 — end to end.** In a Claude Code session in a throwaway directory, `/cg-init` runs `cg init`,
  `/cg-init --force` runs `cg init --force`, `/cg-init` in an existing workspace runs only `cg init` (not `--force`
  after its hint), and `/cg-init --force; echo hi` runs no command and names `--force` as
  the only accepted argument. Shown in the PR description; marked not run if no session is available.
- **A5 — CI.** `make check` passes locally; CI is green on Linux, macOS and Windows.
- **A6 — scope.** The diff touches only `templates/commands/cg-init.md`, `cmd/claude_file_history_gen.go`, `templates/cg_init_test.go` and `specs/gh-408-cg-init-quoting/`.
