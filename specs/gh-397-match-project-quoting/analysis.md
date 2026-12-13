# Analysis — `/match-project` passes the prompt to the shell unquoted (#397)

Size **S**. Written against `main` at `1ffc104`.

## Problem

Step 1 of `templates/commands/match-project.md` tells the agent to run:

```text
cg match $ARGUMENTS
```

Claude Code replaces `$ARGUMENTS` with "the full argument string as typed", with no quoting or escaping
(https://code.claude.com/docs/en/skills, "Pass arguments to skills"). So `/match-project what's next for the garden`
gives the agent `cg match what's next for the garden`: the shell sees an unterminated quote and the match step fails
with a shell error instead of a result.

The apostrophe is the visible case. The class is wider: whatever the shell does with unquoted text happens to the
prompt. `$HOME`, `$(…)` and backticks expand, `*` globs against the workspace, and `;`, `&&` or `|` end the `cg match`
command and start another. The prompt is usually the user's own text, but nothing in the step keeps it data.

`cg match` itself is not affected: it joins its arguments with spaces (`cmd/match.go`, `runMatch`), so one quoted
argument matches the same as the words passed separately.

## Recommendation

Keep the prompt out of the shell command's syntax:

1. Step 1's fence shows the command with a placeholder, `cg match '<prompt>'`: the prompt as **one single-quoted
   argument**. Inside single quotes the shell expands nothing.
2. The step says how to write the prompt there: every `'` in it is written as `'\''` (close the quote, an escaped
   quote, reopen). That is the only character single quotes can't hold.
3. The prompt itself is given as data on its own line next to the step (`$ARGUMENTS` outside the fence), like the
   workspace text the command already marks as data, so the template never shows a command with the raw prompt
   pasted in.

If the agent ever skips the escaping, an apostrophe gives a shell syntax error, as today; with it, no prompt text
reaches the shell as syntax.

## Alternatives

- **Double quotes (`cg match "$ARGUMENTS"`):** fixes the apostrophe, but `$`, `$(…)`, backticks and `\` still expand
  inside double quotes, so the class stays open.
- **A quoted heredoc (`cg match "$(cat <<'END' … END)"`):** expands nothing, but breaks when the prompt holds the
  delimiter on a line of its own, and the shipped-text guard (`TestShippedTextRunsNoWorkspaceProgram` in
  `templates/workspace_program_test.go`) checks heredoc bodies as commands, so the fence fails the guard by design.
- **A new input channel in `cg match` (`--stdin`, a file):** takes the prompt out of the shell entirely, but needs a
  Go change, a flag, docs and the heredoc above (or a file the command would have to write) to feed it; larger than
  the defect.

## Impact

- `templates/commands/match-project.md` changes. On `cg sync`, workspaces that never edited it get the new version;
  workspaces that edited it show it as drifted.
- `cmd/claude_file_history_gen.go` is regenerated (`go generate ./cmd`), as for every command change.
- The agent runs `cg match '<prompt>'` with the prompt escaped instead of pasting it raw. Output and behaviour of
  `cg match` are unchanged.
- No platform-specific code. On Windows the command runs in the Bash tool (Git Bash), where single-quote rules are
  the same.

## Open decision

- **D1 — `/cg-init`.** `templates/commands/cg-init.md` runs `cg init $ARGUMENTS` the same way. Its arguments are
  flags (`argument-hint: "[--force]"`), so wrapping them in one quoted argument would break them; it needs a different
  shape. Proposed: out of scope here; a follow-up issue for it.
