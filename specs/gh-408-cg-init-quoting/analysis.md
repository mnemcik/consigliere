# Analysis — `/cg-init` passes its arguments to the shell unquoted (#408)

Size **S**. Written against `main` at `d458711`.

## Problem

Step 1 of `templates/commands/cg-init.md` tells the agent to run:

```text
cg init $ARGUMENTS
```

Claude Code replaces `$ARGUMENTS` with the argument string as typed, with no quoting or escaping
(https://code.claude.com/docs/en/skills, "Pass arguments to skills"). Whatever the user types after `/cg-init`
therefore reaches the shell as command syntax: an unbalanced quote breaks the command, `$`, `$(…)`, backticks and globs
expand, and `;`, `&&` or `|` end `cg init` and start another command. `/cg-init --force; echo hi` makes the agent
run a second command.

This is the class #397 fixed for `/match-project`. That fix passes the whole input as one single-quoted argument,
which fits free text but not flags: `cg init '--force'` works, but `cg init '--force --wizard'` is one unknown flag.

## What `cg init` accepts

From `cmd/init.go` and `cmd/root.go`:

- `--force`: re-initialize (keeps `CLAUDE.md` and `PROFILE.md`). The one flag the command advertises
  (`argument-hint: "[--force]"`).
- `--wizard` / `-i`: needs a TTY and fails without one (`--wizard requires a TTY`). The agent's Bash tool has no TTY,
  so through `/cg-init` it can only fail.
- `--no-auto-update` (persistent, from the root command), `--help`: no use in this command.
- Positional arguments: accepted and ignored (`initCmd` has no `Args` check).

So the only input `/cg-init` has a use for is nothing or `--force`.

## Recommendation

Replace the pasted `$ARGUMENTS` with a fixed choice:

1. The user's text is shown as data, outside any shell fence, as `/match-project` does since #397.
2. The step lists the two commands the agent may run, each in its own fence: `cg init` when the text is empty, and
   `cg init --force` when the text is exactly `--force` (surrounding whitespace ignored).
3. The agent runs exactly that one command. `cg init` on an existing workspace prints "Use `cg init --force` to
   re-initialize."; the step says not to follow that hint, so `--force` runs only when the user typed it.
4. For any other text, the agent runs nothing and tells the user that `/cg-init` accepts only `--force` (a user who
   asked for the wizard can be pointed to `cg init --wizard` in their own terminal).

No text from the user ever enters a command, so there is nothing left to quote. The input set is so small that an
allowlist is both simpler and stricter than an escaping rule.

## Alternatives

- **Single-quote each word (`cg init '<arg>' '<arg>'`)**: keeps the shell from interpreting the text, but the agent
  has to split and escape words, and any word still reaches `cg init`, which ignores positional arguments silently.
  More rules for no extra use.
- **One single-quoted argument (the #397 shape)**: breaks more than one flag and keeps the escaping rule for no gain.
- **Also make `cg init` reject positional arguments (`cobra.NoArgs`)**: a Go behaviour change for direct CLI users,
  not needed once the template passes no user text. Left out; it can be its own issue if wanted.

## Impact

- `templates/commands/cg-init.md` changes. On `cg sync`, workspaces that never edited it get the new version;
  workspaces that edited it show it as drifted.
- `cmd/claude_file_history_gen.go` is regenerated (`go generate ./cmd`), as for every command change.
- The agent runs `cg init` or `cg init --force` only; `/cg-init` with anything else now runs nothing and says what it
  accepts. Before, extra text was passed on (and, if positional, ignored by `cg init`).
- No platform-specific code; the two commands are the same on every platform.

## Open decisions

None beyond agreeing the spec. Calls proposed in the spec: `--force` matched exactly (no `-f`, no "force"); `--wizard`
not offered, as it can't work without a TTY.
