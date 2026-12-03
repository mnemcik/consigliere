# `cg` subcommands — promoted shell mechanics

This document tracks the subcommands that promote an earlier workspace's bash
helpers (`scripts/*.sh`, `.claude/hooks/*.sh`, `.claude/statusline.sh`) into the
`cg` Go binary, and the `.cg.json` configuration they read. Promoting these into
Go removes the Bash 3.2 portability constraint, drops the hardcoded
workspace-path assumptions, and makes the mechanics work on
Windows.

Hooks themselves ship as tiny bash **wrappers** that `exec cg …` (see the
project decision log): the wrapper is user-readable and editable, degrades to a
no-op when `cg` is missing, and survives `cg init --force` rewrites without
clobbering a user's `settings.json`. `cg init` installs the whole `.claude/`
tree — `hooks/*.sh` + `statusline.sh` (framework-owned, rewritten on `--force`,
executable), `settings.json` and `cg/session-gate.md` (user-owned, never
clobbered) — and points `.cg.json`'s `session.gateTemplate` at the gate
template.

## Subcommand surface

| Subcommand | Promotes | Status |
|------------|----------|--------|
| `cg start [agent args…]`; bare `cg` in a workspace from a terminal (through an extension's `launcher` when one is installed) | none | **shipped** |
| `cg worktree create <slug> [--force]` | `create-session-worktree.sh` | **shipped** |
| `cg worktree land [<sha>] [--strategy …]` | `land-worktree-commit.sh` | **shipped** |
| `cg worktree remove <slug> [--force]` | `remove-session-worktree.sh` | **shipped** |
| `cg worktree list` | `git worktree list` parsing | **shipped** |
| `cg session start-gate` | `session-start-gate.sh` | **shipped** |
| `cg session mark-dirty` | `mark-session-dirty.sh` | **shipped** |
| `cg session pull-latest` | `pull-latest-main.sh` | **shipped** |
| `cg session statusline` | `statusline.sh` | **shipped** |
| `cg session set-context [--session-id …] --area … --project …` | manual badge-file write | **shipped** |
| `cg session release [--session-id …]` | wrap's `jq` `dirty: false` edit | **shipped** |
| `cg session end` (SessionEnd hook body) | none | **shipped** |
| `cg session pause [--session-id …]` | none | **shipped** |
| `cg push-policy lookup <owner/repo>` | `lookup-push-policy.sh` | **shipped** |
| `cg push-policy gate` | `external-repo-push-policy.sh` | **shipped** |
| `cg active [--slugs\|--json] [--all] [--session-id …]` | `active-projects.sh` | **shipped** |
| `cg tags` | `area-tags.sh` | **shipped** |
| `cg colors check` | `colors-check.sh` | **shipped** |

## `cg start` and bare `cg`

`cg start [args…]` runs the workspace's AI session: the argv in `.cg.json` `session.agent` (default `["claude"]`) in the current directory, with `args` appended. Bare `cg` does the same when it runs inside a workspace or worktree with stdin and stdout on a terminal; otherwise it prints help, as before.

- **The command comes from the workspace.** `session.agent` is read from the workspace's own `.cg.json`, so typing `cg` in a workspace you cloned runs whatever that file names, before the agent's own folder-trust prompt. Check `session.agent` in a workspace you didn't create.
- **No agent, no error.** When the agent can't be started (not on `PATH`, an empty program name, or it is found but fails to start), bare `cg` prints help plus a one-line hint and exits 0; `cg start` prints the error and exits 1.
- **Exit code and output.** On Unix the agent replaces the cg process, so its exit code and signals are its own. On Windows cg waits for it and exits with its code, printing nothing of its own.
- **Root hooks.** Bare `cg` now runs the root pre-run hook (the one-time "cg updated" notice and the background update check), also when it falls back to help. The post-run notice (a new major version) runs only when cg is still there afterwards: not on Unix, where the agent replaces cg, but on Windows it can print after the session ends.
- **The session carries its workspace.** The agent (or launcher) runs with `CG_WORKSPACE` set to the absolute workspace root `cg start` resolved (a worktree's root when started in one), and without `CG_COMMAND`, `CG_EXTENSION_WORKSPACE` and `CG_SESSION_WORKTREE`, which describe one extension-command run. Extension commands use it to find the workspace from other directories: see [Extension commands](extensions.md#which-workspace-serves).
- **The session's Claude config folder.** A workspace can choose the Claude config folder, and with it the Claude account, its sessions use, in an uncommitted `.cg.local.json` (see [Machine-local settings](#machine-local-settings-cglocaljson)). The agent (or launcher) then runs with `CLAUDE_CONFIG_DIR` set to that folder, replacing any value it would inherit.
- **`start` is a built-in verb.** It takes precedence over an extension subcommand with the namespace `start` and over a `cg-start` executable on `PATH`.
- **Flags.** Root flags go before `start` (`cg --no-auto-update start`); everything after `start` goes to the agent unchanged. A root flag before `start` that doesn't parse is an error; `cg --help start` shows `start`'s help and `cg --version start` the version.

## Exit-code contract

Promoted from `land-worktree-commit.sh`; callers (e.g. the wrap skill) branch on
these. Defined in `internal/cgerr`:

| Code | Name | Meaning |
|------|------|---------|
| 1 | `ExitUsage` | argument / usage error |
| 2 | `ExitDirty` | unlanded or uncommitted work blocks the operation |
| 3 | `ExitConflict` | rebase conflict; a rebase is left in progress |
| 4 | `ExitPushFail` | push to the remote (or, under `local`, the move of the landing branch) failed after retries |
| 5 | `ExitAssertFail` | a post-operation assertion failed |
| 6 | `ExitLandingBlocked` | `local` land only: the checkout holding the landing branch cannot fast-forward (a file in the way, or a rebase in progress) |
| 7 | `ExitRemote` | a fetch or push against `origin` failed because the remote could not be reached or did not accept the credentials (`cg worktree create`, `remove`, `land`). From `land` the push was never accepted or git reported it as failed: usually nothing landed, but a connection that drops mid-push can leave the remote updated, and re-running is safe either way |

`cg worktree create` exits **2** when the target branch/worktree has unlanded
commits (unless `--force`). A paused worktree or branch, one that carries a
`projects/*/resume.md` left by `/wrap pause` and not on the landing branch, is
reused instead: its WIP commits are the pause and stay unlanded.
`cg worktree land` exits **2** while HEAD carries such a cursor: on the landing
branch it would mark the project paused from every checkout. The resuming
session deletes it with `git rm -f` (the pause edits it after its WIP commit) and commits the deletion first.

### Remote failures

Git invocations go through `internal/gitx`, which classifies the stderr of a
failed remote command (`fetch`, `pull`, `push`, `clone`, `ls-remote`): `gitx.ErrRemoteUnreachable` (name resolution, a refused,
timed-out, closed or reset connection) and `gitx.ErrRemoteAuth` (ssh
`Permission denied (…)`, host key verification, HTTPS authentication or a
401/403). Callers test the class with `errors.Is`. A classified error ends with
a line naming the class and what to check; the text names no tool or vendor.
The match leans on ssh and libcurl messages, which are not translated; git's
own messages are, so those commands run with `LC_ALL=C`. Local commands are
not classified. Any other failure, and one with no stderr, is unclassified and
keeps its previous exit code (git's own, usually 128).

When the verification fetch after a successful `direct-to-main` push finds the
remote unreachable, or gets no answer within 20 seconds (the attempt is then
killed), `cg worktree land` retries it twice, then exits **0** with
the landed SHA and a warning, `push succeeded; could not verify`, naming
`git fetch origin <landingBranch> && git merge-base --is-ancestor <sha> origin/<landingBranch>`,
with the landed SHA filled in, to confirm once the remote is back (from any
directory of the repository; the session worktree may be gone by then). The fetch is needed: the push already moved
the local `origin/<landingBranch>`, so `merge-base` alone passes without asking
the remote. Any other verification failure exits **5** and also says the
push succeeded.

An unverified land is visible on stdout too, so a script does not have to
read the warning: the landed SHA is still the first line, and a second line
reads `unverified`. A verified land prints the SHA alone.

```bash
out=$(cg worktree land) || exit $?
sha=$(printf '%s\n' "$out" | head -n 1)
case $out in
  *unverified*) echo "pushed $sha, not yet confirmed on the remote" ;;
esac
```

## Remote-free workspaces (`local` strategy)

A workspace with no `origin` remote lands sessions onto its local landing
branch. This is the default when `worktree.landingStrategy` is unset and the
repository has no `origin`; set `"landingStrategy": "local"` to choose it
explicitly. An explicit `direct-to-main` or `pr` on a repository without an
`origin` is a usage error that names the fix.

Under `local`:

- `cg worktree create`, `remove` and `list` use the local landing branch as
  the "is it landed?" reference and do not fetch.
- `cg worktree land` rebases onto the local landing branch when needed and
  fast-forwards it to the session's HEAD, together with the worktree that has
  it checked out (usually the main one), so git's `post-merge` hook runs there.
  An uncommitted change the fast-forward does not touch is kept, as with
  `git pull`. When that checkout cannot fast-forward, the land fails with
  exit 6 instead of reporting success over a stale checkout. Lands are
  serialised by an OS file lock on `cg-land.lock` in the shared git dir, which
  the OS releases when the holding process exits, however it exits; a land
  gives up after waiting 60 seconds.
- `cg session pull-latest` does nothing: the land already moved the main
  worktree.
- `pr` is unavailable (it needs a remote).

## `.cg.json` v1.1 schema

All three blocks below are **optional and additive**. An absent block (or an
absent `.cg.json`) yields the documented defaults, so existing workspaces need
no migration. Existing top-level fields (`type`, `version`, `indexes`) are
unchanged.

```jsonc
{
  "type": "consigliere",
  "version": "1.x.y",
  "indexes": { "...": "..." },

  "worktree": {
    "root": "",                          // override the worktree path prefix;
                                          //   "" = the main workspace root.
                                          //   Worktree dir = "<root>--<slug>".
    "branchPrefix": "session/",          // branch = "<branchPrefix><slug>"
    "landingBranch": "main",             // sessions land onto origin/<this>
                                          //   (the local branch under "local")
    "landingStrategy": "direct-to-main"  // or "pr", or "local" (no remote);
                                          //   unset = "local" when the repo has
                                          //   no origin remote
  },

  "session": {
    "activeWindowMin": 240,              // clean-session liveness window (4h)
    "dirtyWindowMin": 2880,              // dirty-session liveness window (48h)
    "pruneDays": 7,                      // stale session-context cleanup age
    "gateTemplate": "",                  // path to a user-owned gate template;
                                          //   "" = built-in framework-neutral text
    "statuslineUpstream": "",            // shell command (run via `bash -c`; Git Bash on Windows) whose
                                          //   stdout is prepended to the badge; `cg
                                          //   init` seeds it from the user's prior
                                          //   statusLine command. "" = badge only
    "badgeFormat": "[{area}/{project}]", // status-line badge format
    "agent": ["claude"]                  // argv `cg start` / bare `cg` runs to start the
                                          //   workspace's AI session (program, then its args)
  },

  "pushPolicy": {
    "source": "areas"                    // where external-repo push policies are
                                          //   declared (the areas/ directory)
  }
}
```

### Defaults (baked into the binary)

| Field | Default |
|-------|---------|
| `worktree.root` | main workspace root |
| `worktree.branchPrefix` | `session/` |
| `worktree.landingBranch` | `main` |
| `worktree.landingStrategy` | `direct-to-main`; `local` when the repository has no `origin` remote |
| `session.activeWindowMin` | `240` |
| `session.dirtyWindowMin` | `2880` |
| `session.pruneDays` | `7` |
| `session.badgeFormat` | `[{area}/{project}]` |
| `session.agent` | `["claude"]` |
| `pushPolicy.source` | `areas` |

### Machine-local settings (`.cg.local.json`)

Some settings belong to one person on one machine, such as a path in their home folder, and so can't go in the
committed `.cg.json`. They go in `.cg.local.json`, next to `.cg.json` in the workspace's **main checkout**. A session
started in a worktree of the workspace reads the main checkout's file (found through `git rev-parse --git-common-dir`),
so one file serves every worktree. (A worktree of a bare repository has no main checkout: it reads its own.)

**It stays out of git.** `cg init` adds the file to `.gitignore`, and `cg sync` adds it to the `.gitignore` of a
workspace made before that (listed by the dry run, added by `--apply`). `cg start` warns when git doesn't ignore the
file. A file **git tracks** (under any name that is the same file on this file system, such as another case) can only have come with the repository, so `cg start` warns and doesn't use it, as for a
folder that doesn't exist; it isn't even read, so its content can't stop the session. Inside a repository, when git
can't tell (it isn't installed, refuses the repository, fails, or takes longer than 10 seconds), cg treats the file the same way.
A `.cg.local.json` that is a **link** is not followed (it could lead to a file the repository holds): `cg start` warns
and starts without it.

```jsonc
{
  "session": {
    "claudeConfigDir": "~/.claude-other"  // CLAUDE_CONFIG_DIR for the sessions `cg start` starts:
                                          //   an absolute path, or one starting with ~/
  }
}
```

- **`session.claudeConfigDir`** is the only key allowed for now. Any other key, a key written twice, or a file that isn't valid JSON, is an
  error naming the file: `cg start` stops, and bare `cg` prints help with its hint.
- **It wins over the environment.** The session gets `CLAUDE_CONFIG_DIR` set to the folder even when `cg` was started
  with another value, which can be left over from a parent session.
- **A folder that doesn't exist** (a temporary account that ended, say) gives one warning, and the session starts
  without the setting, as if the file named none. Deleting the folder is enough to stop using it.
- **A launcher** (such as the `tmux` extension's) gets the value in its environment, and passes it on to the agent it
  starts.

Workspace-specific gate wording and status-line behavior stay **out of the
binary**: the binary emits framework-neutral defaults, and a workspace supplies
its own wording via `session.gateTemplate` (a file it owns). This keeps the
framework/workspace boundary clean — the binary ships mechanics, the workspace
ships its content.

The one exception is the **set-context block**: the session ID, the badge file
path and the `cg session set-context` command that creates the badge. The binary
adds it to every gate, whatever the template says, because the template is
user-owned and never updated. A template places it with `{{set_context}}` (at
the first one, if there are several); without the placeholder it goes on its own
lines before `{{worktree_warning}}`, or at the end. A template that contains
`set-context --session-id` (the command with its flag, as the 2026-09-25 default
has it) and no `{{set_context}}` is left as it is; a mention of the command
without that flag doesn't count. A template whose command puts `--session-id`
after other flags gets the block as well, so the command appears twice. Otherwise, lines of the block the template already has are not
repeated (a line counts as present only when its text matches exactly).

## Session badge file

Each session's badge state lives in `.claude/session-context/<session-id>.json`
under the **main worktree root** of the session's workspace, so a session in a
linked worktree reads and writes the same file. The session's workspace is the
one `CG_WORKSPACE` names (set by `cg start`), else the current directory's, so
a session working in an external repo still reaches its own file.
`cg session set-context` creates it; the directory is git-ignored.

The session commands (the start gate, `set-context`'s claim, `pause`,
`release`, `cg active`) make one exception: run in another Consigliere
workspace (not `CG_WORKSPACE`'s and not one of its linked worktrees), they use
that workspace's file, gate and paused projects, not those of the workspace
`CG_WORKSPACE` names. The hooks that follow the session reach both files the
current directory leads to (that workspace's and the session's workspace's):
`mark-dirty` marks the session's file in each, so no work goes unflagged (an
older claim marked too stays listed until pruned), `cg session end` releases
each clean claim in them, and the status line shows that workspace's claim,
else the session's workspace's. That covers a
`CG_WORKSPACE` inherited by accident, for example from a tmux server a `cg
start` session set up. The trade-off: a session started in a workspace that
changes into a cloned checkout with a planted `.cg.json` gets that checkout's
gate text, paused-project prompts and `cg active`, as an agent started there
would. The worktree record and extension dispatch are unaffected: they always
use the session's workspace.

```jsonc
{
  "area": "platform",       // area slug, set by `cg session set-context`
  "project": "api-gateway", // project slug, set by `cg session set-context`
  "dirty": false,           // true once the session edits files
                            //   (`cg session mark-dirty`)
  "paused": true,           // only on the badge of the session that paused
  "pausedAt": "2026-09-29T14:00:00Z", //   its project (`cg session pause`);
                            //   cleared by `cg session set-context`
  "worktree": "/home/me/ws--api-gateway" // the session's worktree (absolute):
                            //   set by `cg worktree create` and `cg session
                            //   set-context --worktree`, cleared from every
                            //   session's file by `cg worktree remove` of
                            //   that worktree
}
```

- The session ID must match `[A-Za-z0-9_-]+`; cg reads and writes no file for
  any other ID. `cg worktree create` takes it from `CG_SESSION_ID`, else
  `CLAUDE_CODE_SESSION_ID`, and records nothing without a valid one. It records
  only a linked worktree of the session's workspace repo: one created in an
  external repo the session works in leaves the record unchanged.
  `cg worktree remove` clears the removed worktree from every session's file,
  with or without a session ID.
- A file with only `worktree` (no area or project) shows no badge and no
  session in `cg active` (it is listed only with `cg active --all`).
- `cg session set-context --worktree <path>` records a worktree the
  workspace's own scripts created; it must be one of the workspace repo's
  linked worktrees (in `git worktree list`, and not the main checkout, so
  writers are never sent there; symlinks are resolved). It may be given alone
  or with `--area` and `--project`. The worktree is recorded in the session's
  workspace's file wherever the command runs; in another Consigliere workspace
  the claim goes to that workspace's file (above).
- Writers merge into the existing file and keep fields they do not own.
- Each read-modify-write holds a per-session OS advisory lock (`flock` on
  Linux and macOS, `LockFileEx` on Windows) on `<session-id>.lock` next to the
  badge, so concurrent writers (hook bodies and agent commands run as separate
  processes) never drop each other's changes. The OS releases the lock when
  its holder exits, so a crashed writer leaves nothing to clean up. The lock
  waits at most 1 s and then proceeds without it, because a hook must never
  hang the session. Lock files stay in place; the session gate removes one
  only when its badge is gone and nobody has locked it for
  `session.pruneDays`, and only while holding its lock. A writer that opened
  the file before it was removed notices after locking and retries on the
  new file, so two writers never hold locks on different files.
- `cg session statusline` renders `area` and `project` through
  `session.badgeFormat`.
- The session ID comes from `--session-id`, else `$CG_SESSION_ID`, else
  `$CLAUDE_CODE_SESSION_ID`.

### Lifecycle

| Step | Command | Effect |
|------|---------|--------|
| Claim | `cg session set-context` | Creates or updates the badge and clears its pause marker. If the project is paused (`projects/<slug>/resume.md` exists in any worktree of the workspace), the pausing session's badge is deleted: this session is resuming it, and the `cg worktree create <session-slug>` command for the worktree that holds the paused work is printed with the path of each `resume.md`. |
| Work | `cg session mark-dirty` (PostToolUse hook) | Sets `dirty` on the first file edit. |
| End | `cg session release` (end-mode wrap) | Deletes the badge. |
| Session closes | `cg session end` (Claude Code `SessionEnd` hook: exit, `/clear`, `/resume`, logout) | Deletes the badge if it is clean and the session did not pause its project. A dirty badge stays, because the worktree may hold unlanded work. |
| Pause | `cg session pause` (pause-mode wrap) | Sets the pause marker (`"paused": true`, `"pausedAt"`) on the badge, which stays. `cg active` reports the project as paused while `resume.md` exists. |

`resume.md` is looked up in the caller's checkout and in the same workspace
directory of every other worktree of the repository (`git worktree list`). The
pause-mode wrap leaves it in the session worktree on an unlanded branch, so a
session started in the main checkout finds it there. The session-start gate
lists every paused project with the path of its `resume.md`, whatever gate
template the workspace uses. An unreadable directory in another worktree is
skipped; only an error in the caller's own checkout is reported.

`cg active` never lists the caller's own session (except with `--all`,
below). It lists the pausing session's badge as `paused` while its project
has a `resume.md`, whatever the badge's age. The pausing session is the one
whose badge carries the pause marker. Any other badge for the project is `live`, including a parallel
session that never paused and a session resuming it before it has deleted
`resume.md`. A pause made with a cg release that predates the marker has no
marked badge: its badge counts as `live` until its window expires. A paused project with no badge, and no live session
resuming it, is listed from its `resume.md`. Otherwise a badge is
`live` while its modification time is within `session.activeWindowMin`, or
within `session.dirtyWindowMin` when `dirty` is true. The windows only matter
for claims that were never released (crash, closed terminal, no wrap). Files
older than `session.pruneDays` are removed by the session gate.

`cg active --all` lists every badge instead: badges without a project, the
caller's own session (`--session-id` has no effect), and badges outside their
window, with the state `stale`. A badge is `paused` or `live` under the rules
above, else `stale`; a badge without a project follows the same window rule.
Paused projects without a badge are listed as without `--all`: only a `live`
or `paused` badge covers its project, so a `stale` badge doesn't hide the
project's paused entry. `--all` can't be combined with `--slugs`, which stays
"live projects only". Entries sort by project (badges without one first), then
state, then session ID; the text output keeps its six columns, an empty
project or area as an empty field.

Each `cg active --json` record, with or without `--all`, has the keys
`project`, `area`, `dirty`, `mtime` (`2006-01-02 15:04`), `session_id` and
`state`, then `mtime_rfc3339` (the same time in RFC 3339 with the local offset,
`2026-12-03T17:12:42+01:00`, or `Z` when the local zone is UTC) and `worktree`
(the badge's recorded worktree, in the OS's path form, or `""`). A paused entry
without a badge has `session_id` and `worktree` `""`.

### Claude Code adapter: the `SessionEnd` hook

The lifecycle commands work with any agent that can run a command. For
Claude Code, `cg init` also installs `.claude/hooks/session-end.sh` and wires
it to the `SessionEnd` event, so a session that closes without a wrap releases
a clean claim on its own. The windows then only cover crashes and dirty
sessions that ended without a wrap.

A workspace created before this hook shipped needs two manual steps, because
`cg init` never rewrites `.claude/settings.json` and `cg sync` does not add
hooks. (`cg init --force` would install the wrapper, but it also re-runs the
setup and rewrites the other framework-owned files.)

1. Create `.claude/hooks/session-end.sh` and make it executable
   (`chmod +x`):

   ```bash
   #!/usr/bin/env bash
   if ! command -v cg >/dev/null 2>&1; then
     exit 0
   fi
   exec cg session end
   ```

2. Add this entry under `"hooks"` in `.claude/settings.json`:

```json
"SessionEnd": [
  {
    "matcher": "",
    "hooks": [
      { "type": "command", "command": "$CLAUDE_PROJECT_DIR/.claude/hooks/session-end.sh", "timeout": 3 }
    ]
  }
]
```
