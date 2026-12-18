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

  The checker reports, as an allowlist of what the file may hold rather than a list of forms to refuse:
  - a file whose fences don't parse (the `bad` result of `splitFences`);
  - frontmatter keys other than `description`, `allowed-tools` and `argument-hint` (an `arguments` key would declare
    named placeholders);
  - any fence other than a `bash` fence whose trimmed body is exactly `cg init` or `cg init --force`, whatever its info
    string (untagged, `text`, `{}`, `!` and the other shell tags included);
  - either of the two command fences missing or appearing more than once;
  - any `$` in the file except the one data line: a line that is exactly `$ARGUMENTS`, outside the fences, with a
    blank line before and after it (this covers `$ARGUMENTS` anywhere else, `$ARGUMENTS[N]`, `$N`, named
    placeholders and multi-line code spans);
  - `` !` `` anywhere in the file (Claude Code's inline dynamic context, which runs a command before the agent sees the
    file).

  The table test has a case for each rule, including the old step, an untagged fence, a `!` fence, inline `` !` ``,
  `$0`, `$ARGUMENTS[0]`, a named `$flag` with an `arguments:` key, `$ARGUMENTS` in inline code, a multi-line code
  span around the data line, and the data line missing or doubled.

  (Amendment 1 added rules for indexed placeholders, inline code and untagged fences. Amendment 2 replaces the rule
  list with this allowlist: the author's review rounds kept finding further forms a refuse-list missed, named
  placeholders and `!` injection among them.)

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
