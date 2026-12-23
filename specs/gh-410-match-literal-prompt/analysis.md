# Analysis — `/match-project`: prompts starting with `-`, and the template test (#410)

Size **S**. Written against `main` at `f8ff9b1`.

## Problem

Two gaps left by #397 (PR #409), which made Step 1 of `templates/commands/match-project.md` run
`cg match '<prompt>'`.

**1. A prompt that starts with `-` is read as flags.** Single quotes keep the prompt from the shell, but `cg match`
still parses its arguments for flags (cobra's default). Checked with a build of `f8ff9b1`, in a workspace with one
project, Garden:

| Prompt | `cg match '<prompt>'` | `cg match -- '<prompt>'` |
|---|---|---|
| `-x garden` | `unknown shorthand flag: 'x'` | matches Garden |
| `--help garden` | `unknown flag: --help garden` | matches Garden |
| `-h` | prints the help text | `NO_MATCH` with the project list |
| `--no-auto-update` | `requires at least 1 arg(s)` | `NO_MATCH` with the project list |
| `-- garden` | `unknown flag: -- garden` | matches Garden |
| empty | `NO_MATCH` with the project list | the same |

The result is a failed match, nothing worse: no flag `cg match` accepts changes anything in the workspace.

**2. The template test misses fences an agent may run.** `checkMatchProject` in `templates/match_project_test.go`
looks only at fences whose language is in `shellFences`. An untagged fence holding `cg match $ARGUMENTS` passes.

This is one case of a wider gap. #408 built the same kind of checker for `/cg-init`, and four review rounds each found
more forms it missed: indexed and named placeholders, Claude Code's `!` command syntax, odd info strings, fences in
list items. The cause was the test's own reading of Markdown, which differs from Claude Code's. The owner then agreed
to drop the checker and pin the template's exact text (#408, amendment 3; `templates/cg_init_test.go`).

## Recommendation

1. **Step 1 runs `cg match -- '<prompt>'`.** `--` ends the flags, so whatever follows is the prompt. It is the
   standard convention, needs no Go change, and works with every `cg` version already installed.
2. **Pin the text of `match-project.md`**, as #408 did for `cg-init.md`, in place of `checkMatchProject`. Any edit
   then has to change the agreed copy in the same PR, where it is reviewed. This covers the untagged fence and every
   other form, with no list of forms to maintain. Both tests share one comparison helper.

## Alternatives

- **Turn off flag parsing in `cg match` (`DisableFlagParsing`):** direct CLI users would no longer need `--`, but
  `cg match --help` and `cg match --no-auto-update …` would stop working, and the template would depend on the
  installed `cg` version. Someone typing `cg match` by hand can use `--`, as with any other command.
- **Only add untagged fences to `checkMatchProject`:** closes the reported form and leaves the others; #408 showed
  that this doesn't converge.

## Related issues

Searched: titles of all open issues and of those closed since 2026-09-24, and the text of all issues, in
`mnemcik/consigliere`, `mnemcik/cg-extensions`, `mnemcik/cg-extensions-registry` and `mnemcik/claude-marketplace`.
The last three have none in common with this item.

| Issue | In common | What happens to it |
|---|---|---|
| #397 (closed) | The quoting this item completes | Its form stays, with `--` added; its test is replaced |
| #408 (closed) | The same class in `/cg-init`, and the pinned-text test | Its approach is reused; its test keeps its behaviour |
| #403 | The shipped-text guard also skips untagged fences | Own item: it guards every shipped file against workspace programs, where exact text can't be pinned |
| #425 | `allowed-tools: Bash` in `/cg-init`; `/match-project` has the same line | Own item; the frontmatter isn't changed here |
| #380 | How `cg match` scores a prompt | Own item: scoring is unchanged here |
| #355 | Could replace how a project is matched | Own item, undecided; nothing here limits it |

## Impact

- `templates/commands/match-project.md` changes. On `cg sync`, workspaces that never edited it get the new version;
  workspaces that edited it show it as drifted.
- `cmd/claude_file_history_gen.go` is regenerated, as for every command change.
- The agent runs `cg match -- '<prompt>'`. `cg match` itself doesn't change.
- Later edits to `match-project.md` also change its copy in the test.
- Nothing is platform-specific: `--` is handled by cg, not by the shell.

## Open decision

- **D1 — two small wording fixes in the same file.** Step 1 inserts the prompt with no end marker, so in a prompt of
  several lines the agent can't tell where it ends and the instructions resume. Step 2 inserts the prompt a second
  time, in the middle of a sentence. `/cg-init` got an end marker in #408 for the first reason. Proposed: fix both
  here, since the text is being pinned: an "End of the user's prompt." line after the prompt, and "the user's prompt
  from Step 1" in Step 2.
