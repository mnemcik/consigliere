# Analysis — `cg start` chooses the Claude config folder from `.cg.local.json` (#334)

The author's analysis as posted on the issue (https://github.com/mnemcik/consigliere/issues/334#issuecomment-7375963613),
agreed as written: https://github.com/mnemcik/consigliere/issues/334#issuecomment-7375970800. Size **S–M**; the
acceptance criteria below are the spec, plan: none.

**Recommendation:** an uncommitted local settings file, **`.cg.local.json`**, in the main checkout of the workspace, holding one key for now:

```json
{ "session": { "claudeConfigDir": "~/.claude-other" } }
```

- **Lookup:** `cg start` reads it from the workspace's main checkout (from a worktree, found through `git rev-parse --path-format=absolute --git-common-dir`, as cg already does for hooks and the land lock), so every worktree of the workspace uses the same setting.
- **Effect:** `cg start` sets `CLAUDE_CONFIG_DIR` (with `~` expanded) for the agent it starts. The `tmux` extension passes it into the tmux session (mnemcik/cg-extensions#92).
- **A seat that ended:** when the folder doesn't exist, cg prints a one-line warning and starts the agent without the setting. A forgotten entry then costs nothing, and deleting the folder is the whole cleanup.
- **Scope of the file:** only `session.claudeConfigDir` for now. Any other key is an error that names the file, so the file doesn't turn into a second `.cg.json` without a decision.
- **Kept out of git:** `cg init` adds `.cg.local.json` to `.gitignore`. When the file exists but is tracked or not ignored, `cg start` warns.
- **Precedence:** the file wins over a `CLAUDE_CONFIG_DIR` inherited from the environment. An inherited value can leak from a parent session (e.g. `cg` started from inside another account's Claude session), and the file is the workspace's stated choice. An explicit per-launch override is not part of this.

**Alternatives considered**

- `env` in Claude Code's `.claude/settings.local.json`: Claude reads its settings from inside the config folder, so a setting there can't choose the folder.
- direnv / `.envrc`: an extra tool, and worktrees sit next to the main checkout, not inside it, so a `.envrc` there doesn't cover them.
- `git config cg.…` in the repo's `.git/config`: shared by every worktree and never committed, but hidden. Users wouldn't find it, and other tools can't see it.
- A per-workspace map in cg's user config (`~/.config/consigliere/`): keyed by path, and it lives outside the workspace.
- A general `session.env` map: works with any agent and any variable, but cg couldn't tell which values are folders (no fallback when the seat ends), and it would need a list of refused variables (`PATH`, `CG_*`). Can be added later next to the dedicated key if a second variable is ever needed.
- `cg --seat <name>` per launch, or asking at start: the account has to be chosen at every launch, which is what this is meant to avoid.

**Acceptance criteria**

- In a workspace with `.cg.local.json` naming an existing folder, `cg start` and bare `cg`, from the main checkout and from a worktree, start the agent with `CLAUDE_CONFIG_DIR` set to it, with and without the `tmux` extension.
- Without the file, behaviour is unchanged.
- A missing folder gives one warning and starts without the setting. An unknown key or invalid JSON stops with an error naming the file.
- `cg init` puts the file in `.gitignore`. A tracked or unignored file gives a warning.
- The docs (README / configuration reference, `cg help start`) describe the file, its one key, the precedence and the fallback.

**Size:** S–M (new file and lookup, one key, init and docs). **Decisions for the owner:** the file name, the key name, and the precedence above.

## Amendments

Owner's answers to the author's two questions
(https://github.com/mnemcik/consigliere/issues/334#issuecomment-7376690528), agreed as proposed on 2026-12-03:
https://github.com/mnemcik/consigliere/issues/334#issuecomment-7381571777.

1. **A `.cg.local.json` that git tracks:** fail closed. When git tracks the file, cg warns and starts the agent
   **without** the setting, as for a missing folder. An unignored but untracked file keeps the plain warning.
2. **Existing workspaces:** `cg sync` adds the `.gitignore` entry too, the way it adds cg's `.gitattributes` block
   (listed in the dry run and the summary; an existing `.cg.local.json` or `/.cg.local.json` line counts as present).
