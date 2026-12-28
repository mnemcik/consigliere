# Analysis — which workspaces the session commands follow

Size **M**, one pull request. Written against `main` at `e7bd323`.

## What this is about

A session started with `cg start` carries its workspace W in `CG_WORKSPACE`. When its agent changes into another
Consigliere workspace X, the session commands (the start gate, `set-context`, `pause`, `release`, `cg active`) use X's
state instead of W's. That was decided in #259 (S38c, Q11), because `CG_WORKSPACE` can be inherited by accident, for
example from a tmux server.

cg takes any folder with a valid `.cg.json` for such a workspace, also a repository cloned from somebody else. #259
accepted that and left the hardening to this issue.

## What still comes from X today

Since #259, the gate's text and the settings come only from the session's own workspace or project folder, not from X.
The issue's text is older. What is left in `main`:

- the gate's list of paused projects: folder names and paths of `resume.md` files, which the agent is told to read
- the resume notice of `set-context`
- the entries of `cg active`
- the session's badge, which is read from and written to X

A session started with plain `claude` in W, without `CG_WORKSPACE`, takes over the same things from X. I tried the three
cases with a planted checkout, cg built from this branch, and hook input written by hand:

| Session | Paused projects, badge, `cg active` | Gate text |
|---|---|---|
| `cg start` in W, now in X | X's | W's |
| plain `claude` in W, now in X | X's | W's |
| started directly in X | X's | X's |

One function decides all of these: `sessionCommandsRoot` (`cmd/external.go`). The hooks `end` and `mark-dirty` and the
status line use it too. So one check there covers every command.

## The rule

**X counts once a session was started in it on this machine.** cg remembers that in the user's own config folder, which a
repository can't write to.

Why starting a session is the right sign:

- It is what the owner does with a workspace anyway, so there is nothing to set up.
- It gives a cloned repository nothing it didn't have. An agent started in a folder loads that folder's own instructions
  and hooks.
- In an interactive session, Claude Code runs no hook before the user has trusted the folder
  ([hooks](https://code.claude.com/docs/en/hooks), read on 2026-12-28). Without a terminal (`claude -p`) it asks nobody,
  but then it runs the folder's own hooks too. So the gate hook records the workspace. `cg start` does it only for other
  agents, which have no such hook: with Claude Code it runs before the trust question, and the user can still say no.
- An agent that changes into a folder with `cd` isn't such a sign, and neither is a command run there. The project folder
  that Claude Code gives a hook stays the one the session started in. Only the user can move it, with `/cd`, and Claude
  Code then asks whether to trust the new folder.

A linked worktree counts with its repository, so a new worktree of X needs no session of its own.

## Choices

- **Where X isn't known, the session keeps W**, as before #259, and cg says so. Not taken: an error, which would stop the
  gate in every cloned checkout.
- **One small file per workspace** in the config folder. Two sessions that start at once can't undo each other's entry,
  and no lock is needed.
- **Plain `claude` sessions are covered too.** Claude Code gives the project folder to hooks only. But a hook at session
  start can set a variable for the commands the agent runs later
  ([hooks](https://code.claude.com/docs/en/hooks), "Persist environment variables"), and cg ships such a hook already.
  The variable names its session, so one inherited from another session is ignored.
- **No new command or setting.** Starting a session does it.

Not taken:

- **A mark in the workspace or its `.git` folder:** a repository can bring the first, and an unpacked archive both.
- **Asking git who wrote the files, or where `origin` points:** neither tells the owner's repository from another one.
- **cg's session records in X:** they are inside the checkout, so a repository can bring them.
- **A note per session** in the config folder, for the plain `claude` case: it can go stale, needs cleaning up, and has to
  be found by a session ID.
- **Setting `CG_WORKSPACE` itself at session start:** it would also change which extension commands serve such a session.
- **The folders the user trusts in Claude Code** (`~/.claude.json`): that would count existing workspaces from the start. But a folder that
  somebody once trusted only to look at it would count too, and cg's core would read one agent's own file.
- **A command that marks a workspace without a session:** text in a checkout can ask the agent to run it. cg could demand
  a terminal, which stops an agent's normal shell but not one that sets up a terminal on purpose.
- **Only the project folder, with nothing recorded:** the hooks could do without a record, but the session of W could then
  never follow the agent into the owner's own X.
- **Going back to W always:** it undoes the decision of #259 for the owner's own workspaces.
- **A list the owner keeps by hand:** one more thing to know about, for the same result.

## What changes for a working setup

After the update no workspace is known yet. For somebody with two workspaces, the first day looks like this:

- **Sessions started in either of them:** nothing to see. cg records the workspace at the first message, or at the next
  one in a session that was already open.
- **A session of the first that changes into the second, before any session was started there:** it keeps the first one's
  project, badge and list of sessions. The gate and the commands say so in one line.
- **What to do, once per workspace:** start a session in it and send a message. Worktrees need nothing.
- **A session of the first that had already claimed a project in the second:** cg no longer reaches that badge from it, so
  the claim stays in the second one's `cg active` until its time runs out (4 hours, or 48 with unsaved work, by default).

## Limits

- When X becomes known while a session of W is in it, `release` there leaves W's badge until the session ends.
- A workspace that Claude Code uses without cg's gate hook doesn't become known.
- A folder keeps its entry when its content is replaced. A repository cloned to the path of a former workspace counts
  until the user deletes the entry.
- `claude -p` started in a cloned repository records it, also when a script or an agent starts it.
- In a plain `claude` session, a command can lack the variable: after a resume, `/clear` or a fork, because existing
  workspaces run cg's start hook only at a new start, and in PowerShell on Windows, where Claude Code doesn't pass on values
  with a path. The gate still keeps its own workspace. The commands go by the current folder, as today, and say so. The
  same holds for an agent without cg's hooks that wasn't started with `cg start`.
- A script around `claude` in `session.agent` counts as another agent, so `cg start` records the workspace before the trust
  question.
- Extension commands keep the rules of #259 (S19 to S26): W comes first there already.

## Related issues

- **#259** (closed): S38c and Q11 stay for every workspace that counts. This change adds the condition.
- **#277** (closed): worktrees of other repositories. They are recorded in the session's own workspace, which stays.
- **#290** (closed): the overview reads `cg active`. In an unknown X it now shows W's sessions.
- **#568** (closed, #575): the hooks find the session's workspace in one way, `hookWorkspace`. This change uses that
  way of looking for the project folder. A `.cg.json` in X that can't be read gives no workspace X, as today.
- **#574:** a workspace folder that can't be opened. It is about the push check, which never looks at the current folder.
  It stays its own item.
- **#570, #572, #576:** also the push check, about how it reads clones and table rows. Nothing in common but the word
  workspace. They stay their own items.
- **#307, #382, #422:** gaps in the gate and in the resume notice. They stay their own items; after this change they
  concern only workspaces that count.
- **#337:** links and special files around `.cg.json`. It stays its own item.
- **#204, #232:** when a session's record is written and how long it counts. Not touched.

Searched: the titles of all open issues and of those closed since 29 September in consigliere, cg-extensions and
claude-marketplace, and the text of their issues for "planted", "trust", "untrusted", "S38c", "cloned checkout" and
"CG_WORKSPACE". The registry has no issues of its own; its problems are filed in cg-extensions.
