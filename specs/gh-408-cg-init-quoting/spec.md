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
- **C7** A new test file `templates/cg_init_test.go` holds an exact copy of the agreed text of
  `templates/commands/cg-init.md`, and a test that fails unless the embedded file, with line endings normalised to
  LF, equals that copy byte for byte. Any edit to the template changes the copy in the same PR, which puts the edit
  in front of the maintainer's review. The test has no rule list and parses no Markdown or YAML.

  (Amendment 3, agreed on #408 in https://github.com/mnemcik/consigliere/issues/408#issuecomment-7844378941:
  replaces the checker of amendments 1 and 2 and its table test. Review rounds kept finding constructs that the
  checker's hand-written Markdown and YAML reading saw differently from Claude Code: indented or BOM-opened
  frontmatter, a second YAML document, code in list items and blockquotes.)

Not changed: `cg init` (Go), `templates/commands/match-project.md`, and the shipped-text guard.

## Acceptance criteria

- **A1 — no user text in a command.** No fence in `templates/commands/cg-init.md` contains `$ARGUMENTS`, and its
  fences are exactly `bash` fences for `cg init` and `cg init --force`, once each (by reading the agreed copy); the C7
  test passes on the template and fails on any other text, the old step included (shown in the PR description).
- **A2 — the guard passes.** `TestShippedTextRunsNoWorkspaceProgram`, `TestCheckDoc` and
  `TestMatchProjectQuotesThePrompt` pass unchanged.
- **A3 — history current.** `TestClaudeFileHistoryCoversEmbed` passes.
- **A4 — end to end.** In a Claude Code session in a throwaway directory, `/cg-init` runs `cg init`,
  `/cg-init --force` runs `cg init --force`, `/cg-init` in an existing workspace runs only `cg init` (not `--force`
  after its hint), and `/cg-init --force; echo hi` runs no command and names `--force` as
  the only accepted argument. Shown in the PR description; marked not run if no session is available.
- **A5 — CI.** `make check` passes locally; CI is green on Linux, macOS and Windows.
- **A6 — scope.** The diff touches only `templates/commands/cg-init.md`, `cmd/claude_file_history_gen.go`, `templates/cg_init_test.go` and `specs/gh-408-cg-init-quoting/`.
