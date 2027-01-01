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
| `cg worktree create <slug> [--force] [--repo <path>] [--branch <name>]` | `create-session-worktree.sh` | **shipped** |
| `cg worktree land [<sha>] [--strategy …]` | `land-worktree-commit.sh` | **shipped** |
| `cg worktree remove <slug> [--force] [--merged-head <commit>] [--check-ignored [--discard <path>]…] [--repo <path>]` | `remove-session-worktree.sh` | **shipped** |
| `cg worktree ignored <slug> [--repo <path>]` | – | **shipped** |
| `cg worktree list [--repo <path> \| --session]` | `git worktree list` parsing | **shipped** |
| `cg session start-gate` | `session-start-gate.sh` | **shipped** |
| `cg session mark-dirty` | `mark-session-dirty.sh` | **shipped** |
| `cg session pull-latest` | `pull-latest-main.sh` | **shipped** |
| `cg session statusline` | `statusline.sh` | **shipped** |
| `cg session set-context [--session-id …] --area … --project …` | manual badge-file write | **shipped** |
| `cg session release [--session-id …]` | wrap's `jq` `dirty: false` edit | **shipped** |
| `cg session end` (SessionEnd hook body) | none | **shipped** |
| `cg session pause [--session-id …]` | none | **shipped** |
| `cg session repo-gate` (PreToolUse hook body) | none | **shipped** |
| `cg hold <session\|person\|sleep\|clear> [note] [--session-id …]` | none | **shipped** |
| `cg push-policy lookup <owner/repo>` | `lookup-push-policy.sh` | **shipped** |
| `cg push-policy gate` | `external-repo-push-policy.sh` | **shipped** |
| `cg active [--slugs\|--json] [--all] [--session-id …]` | `active-projects.sh` | **shipped** |
| `cg migrate names [--apply [--name <ID>=<new name>]…]` | none | **shipped** |
| `cg tags` | `area-tags.sh` | **shipped** |
| `cg colors check` | `colors-check.sh` | **shipped** |

## `cg start` and bare `cg`

`cg start [args…]` runs the workspace's AI session: the argv in `.cg.json` `session.agent` (default `["claude"]`) in the current directory, with `args` appended. Bare `cg` does the same when it runs inside a workspace or worktree with stdin and stdout on a terminal; otherwise it prints help, as before.

- **The command comes from the workspace.** `session.agent` is read from the workspace's own `.cg.json`, so typing `cg` in a workspace you cloned runs whatever that file names, before the agent's own folder-trust prompt. Check `session.agent` in a workspace you didn't create.
- **No agent, no error.** When the agent can't be started (not on `PATH`, an empty program name, or it is found but fails to start), bare `cg` prints help plus a one-line hint and exits 0; `cg start` prints the error and exits 1.
- **Exit code and output.** On Unix the agent replaces the cg process, so its exit code and signals are its own. On Windows cg waits for it and exits with its code, printing nothing of its own.
- **Root hooks.** Bare `cg` now runs the root pre-run hook (the one-time "cg updated" notice and the background update check), also when it falls back to help. The post-run notice (a new major version) runs only when cg is still there afterwards: not on Unix, where the agent replaces cg, but on Windows it can print after the session ends.
- **The session carries its workspace.** The agent (or launcher) runs with `CG_WORKSPACE` set to the absolute workspace root `cg start` resolved (a worktree's root when started in one), and without `CG_COMMAND`, `CG_EXTENSION_WORKSPACE` and `CG_SESSION_WORKTREE`, which describe one extension-command run. Extension commands use it to find the workspace from other directories: see [Extension commands](extensions.md#which-workspace-serves).
- **The workspace becomes known.** Once a session was started in a workspace, sessions of other workspaces follow their agent into it: see [In another workspace](#in-another-workspace). For Claude Code, the start gate records that at the first message, for any other agent `cg start` does. When `cg start` or bare `cg` can't record it, it prints a warning and starts the session. The gate says nothing when it can't.
- **The session's Claude config folder.** A workspace can choose the Claude config folder, and with it the Claude account, its sessions use, in an uncommitted `.cg.local.json` (see [Machine-local settings](#machine-local-settings-cglocaljson)). The agent (or launcher) then runs with `CLAUDE_CONFIG_DIR` set to that folder, replacing any value it would inherit.
- **`start` is a built-in verb.** It takes precedence over an extension subcommand with the namespace `start` and over a `cg-start` executable on `PATH`.
- **Flags.** Root flags go before `start` (`cg --no-auto-update start`); everything after `start` goes to the agent unchanged. A root flag before `start` that doesn't parse is an error; `cg --help start` shows `start`'s help and `cg --version start` the version.

## Exit-code contract

Promoted from `land-worktree-commit.sh`; callers (e.g. the wrap skill) branch on
these. Defined in `internal/cgerr`:

| Code | Name | Meaning |
|------|------|---------|
| 1 | `ExitUsage` | argument / usage error |
| 2 | `ExitDirty` | unlanded or uncommitted work blocks the operation, or `remove` would remove the landing branch, or can't read the session's branch or a local landing branch, or `remove --check-ignored` would delete something unclear |
| 3 | `ExitConflict` | rebase conflict; a rebase is left in progress |
| 4 | `ExitPushFail` | push to the remote (or, under `local`, the move of the landing branch) failed after retries. Also when another cg command kept a lock for over 60 seconds: `cg extension install`, `update`, `remove` and `resolve`, `cg init`, `cg sync --apply`, `cg migrate --apply` and `cg migrate names --apply` [take turns](extensions.md#one-command-at-a-time), also with `cg worktree land` under `local`. Nothing was changed or landed then: run it again |
| 5 | `ExitAssertFail` | a post-operation assertion failed |
| 6 | `ExitLandingBlocked` | `local` land only: the checkout holding the landing branch cannot fast-forward (a file in the way, or a rebase in progress), or the landing branch is [an alias](#a-landing-branch-that-is-an-alias) that doesn't lead to a branch, or more than one worktree has that branch checked out. `cg migrate names --apply`, with any strategy: also files in the way of the rename |
| 7 | `ExitRemote` | a fetch or push against `origin` failed because the remote could not be reached or did not accept the credentials (`cg worktree create`, `remove`, `land`). From `land` the push was never accepted or git reported it as failed: usually nothing landed, but a connection that drops mid-push can leave the remote updated, and re-running is safe either way |

`cg worktree create` exits **2** when the target branch/worktree has unlanded
commits (unless `--force`). A paused worktree or branch, one that carries a
`projects/*/resume.md` left by `/wrap pause` and not on the landing branch, is
reused instead: its WIP commits are the pause and stay unlanded.
`cg worktree land` exits **2** while HEAD carries such a cursor: on the landing
branch it would mark the project paused from every checkout. The resuming
session deletes it and commits the deletion first, with the command that `cg session set-context` prints for it.
It also exits **2** when it has to [give the branch new names](#landing-a-branch-made-before-a-rename) and the
worktree has uncommitted changes, or a file git doesn't track where a renamed one goes.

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
`git fetch origin refs/heads/<landingBranch> && git merge-base --is-ancestor <sha> refs/remotes/origin/<landingBranch>`,
with the landed SHA filled in, to confirm once the remote is back (from any
directory of the repository; the session worktree may be gone by then). The fetch is needed: the push already moved
the local `origin/<landingBranch>`, so `merge-base` alone passes without asking
the remote. Any other verification failure exits **5** and also says the
push succeeded.

After the push, `cg worktree land` brings the checkout that has the landing
branch, usually the main one, up to date. When another cg command [is at work in
the workspace](extensions.md#one-command-at-a-time), it says that the push
succeeded and waits up to 10 seconds for it. When it can't update the checkout,
because the command is still at work or the checkout has uncommitted changes,
it says how to catch up: `git pull --rebase` there, once those changes are
committed or stashed. The land has succeeded then too, with exit code **0** and
the same stdout.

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

### A landing branch that is an alias

The local landing branch can be an alias of another branch (a symbolic ref), for
example after a rename: `git symbolic-ref refs/heads/main refs/heads/trunk`. It
then counts as the branch it leads to. `cg worktree land`, a rename of projects
and areas, and the pull at session start update the checkout of `trunk`, and
`cg worktree remove` never removes that branch. cg still fetches and pushes the
configured name at `origin`. `trunk` may track another branch there, or none, so
cg names what to pull when it says how to catch up:
`git pull --rebase origin refs/heads/main`.

An alias that leads to something else than a branch, or in a circle, is never
moved. A `local` land stops with exit code **6** before it changes anything. A
land that pushes has succeeded by then, and says in a note why the local branch
wasn't moved.

git refuses to check out one branch in two worktrees, but not when the second one
is made by the alias. cg would move the branch with the files of only one, so then
it moves nothing: a `local` land stops with exit code **6**, and a land that
pushes leaves the branch and says so in a note. Both name the worktrees. Check out
another branch in all but one. The pull at session start does nothing meanwhile.

On a disk that ignores case, a landing branch written in another letter case than
the branch counts as that branch too.

### When a branch has landed (`remove`)

`cg worktree remove` refuses (exit **2**) while the branch has commits that
haven't landed. A branch has landed when one of these holds:

- **Its last commit is on the landing branch** (`origin/<landingBranch>`, or the
  local branch under the `local` strategy).
- **The landing branch has everything the branch has**, as after a squash or
  rebase merge. The branch's own commits then aren't on the landing branch, but
  every file they changed is there now exactly as at the branch's last commit:
  same content, same file mode, or absent. cg compares with the landing branch's
  last commit and prints it. It needs only git, whatever the host, and works too
  when the branch was updated by merging the landing branch.
- **`--merged-head <commit>` names its last commit.** You say with it that you
  checked that a pull request ending at this commit is merged into the landing
  branch. It takes a full commit ID (anything else exits **1**). At any other
  commit it proves nothing, and the refusal says so.

cg can't recognise a squash merge by itself, and needs `--merged-head`, when:

- the landing branch has changed one of those files since, so it no longer has
  the branch's version. cg can't tell a newer version from one in which the
  branch's change was undone;
- the merge combined the branch's change to a file with someone else's, so the
  landed file differs from the branch's;
- the history both share isn't in the clone (a shallow one).

So it works best right after the merge. The refusal names a file that differs.

A commit made after the merge that changes a file refuses, also when it only
puts the file back.

cg never removes the landing branch itself, also not with `--force` (exit **2**).
Nor does it remove anything while it can't read a local landing branch.

None of this skips the check for uncommitted and untracked files; only
`--force` does. The check also finds a changed file that git was told not to
report, with `git update-index --skip-worktree` or `--assume-unchanged`, or
through git's setting `core.ignoreStat`, which marks every file git checks out.
cg names these files and says how to make git report them again. A marked file
without a change doesn't count, nor does one that isn't on disk, as in a sparse
checkout. cg only reads the marks. It checks for uncommitted changes again
right before the removal; an edit to a marked file saved after that is lost,
because git doesn't check these files.

When the branch changes while the removal runs, for example
through a commit from another session, cg stops, keeps the branch and exits
**2** too. The message says when the worktree is already gone.

The pull request's last commit, with GitHub's CLI:

```bash
gh pr view <branch> --json state,baseRefName,headRefOid
```

### The backup branch on `origin` (`remove`)

A `/wrap pause` pushes `session/<slug>` to `origin` as a backup. Once the local branch
has landed, nothing needs it any more, and the next pause of the same project couldn't
push over it. So after `cg worktree remove` has deleted the local branch, it deletes
that branch on `origin` too and prints its last commit. It does this only when:

- the repository is the session's own workspace (`CG_WORKSPACE`, else the one around
  the current directory), it lands through `origin`, and its branch prefix is
  `session/`;
- `--force` isn't given;
- the last commit on `origin` is the local branch's last commit or an ancestor of it.
  Where the workspace lands directly and not through pull requests, a commit of a
  pause that the local branch had earlier counts too: it is in the branch's reflog and
  has a `resume.md`. That is so after a rebase, and also when the session dropped the
  paused work with a reset. The printed commit is then what is left to restore it from.

In every other case the branch on `origin` stays. If it has a commit the local branch
never had, cg says so. The deletion names the commit it expects (`--force-with-lease`),
so a push that arrives in between keeps the branch. A branch on `origin` that is only a
link to another one (a symbolic ref) stays, because git would delete the other one; a
server without git's protocol version 2 doesn't show such a link. The branch also stays
when git pushes to another URL than it fetches from, or to several: cg could then check
one place and delete at another.

If `origin` can't be reached or refuses, that is a warning: the removal itself is done
and exits 0. Before the deletion, cg prints the command that repeats it, because a second
`cg worktree remove` finds no local branch and doesn't look at `origin` again. The push
runs the repository's `pre-push` hook, as cg's landing push does.

### Checking ignored files (`ignored`, `remove --check-ignored`)

Ignored files (git's ignore rules: a local `.env`, notes, build output) don't make a
worktree dirty, so `cg worktree remove` deletes them with the worktree. It prints
their paths right before, so also when git then fails partway. When they can't all be
listed, for example because a folder can't be read, it warns and goes on.

`cg worktree ignored <slug>` lists them first, one path per line, with tabs between
the class, the path and a detail. It changes nothing, uses no network, and works
from any directory. A folder that holds only ignored files is one path. A `.git` entry
below the worktree's root is listed too, because git never reports one; an untracked
folder that is a repository of its own is listed as a whole. When cg
can't read a folder that isn't in the list, the command fails.

Notes on stderr say what else makes a removal refuse: a lock or a submodule (with
`--check-ignored`), and, for any removal without `--force`, changed files that git was
told not to report ([above](#when-a-branch-has-landed-remove)), each on its own line.

| Class | Rule |
|---|---|
| `identical` | The same path in the main checkout has the same content, or for a link the same target. Links are never followed, and permissions don't count. In a bare repository nothing is identical. |
| `recreatable` | A `node_modules` folder beside a `package.json` file, a `__pycache__` folder, a folder with a valid [`CACHEDIR.TAG`](https://bford.info/cachedir/) file, a `.DS_Store` file. Names match exactly. |
| `undecided` | Everything else, also what cg can't read or compare. |

The name or tag of a folder that has a `.git` entry, or is inside a `.git` folder,
doesn't count. cg doesn't look into a `recreatable` folder any further, also not for a
repository deeper inside. A folder that isn't `recreatable` by its name or tag is
`undecided` as soon as something in it is, `identical` when everything in it is, and
else `recreatable`. Names such as `build`, `dist` or `tmp` decide nothing. The detail of
an undecided folder names up to five undecided entries directly in it.

`cg worktree remove --check-ignored` lists and sorts the files itself, after the checks
for unlanded and uncommitted work and right before deleting. It can't notice a change
made in either checkout after that, so don't delete or change the main checkout's copies
at the same time. It refuses (exit 2) in this order, also with `--force`, and then
deletes nothing:

1. The worktree is locked.
2. It has a submodule with files, or submodule repositories of its own. git doesn't
   list ignored files there.
3. A `--discard` isn't one of the listed paths. A folder's trailing `/` may be left
   out, and on Windows `\` works too.
4. An undecided path isn't named with `--discard`. All of these are listed on stderr
   as `cg worktree ignored` prints them, and the error starts with
   `undecided ignored files in worktree`.

`--discard <path>` says that one listed path may go, a folder with everything in it.
Repeat it for each path. A path with characters cg doesn't print can't be named; its
detail says so. Right before the removal, cg prints each path that goes and why it may.

`--discard` without `--check-ignored` is a usage error (exit 1).

`/wrap` works with these two commands. It deletes what can be made again, copies what is
worth keeping to where it belongs, and asks once about what is unclear. Without an answer
the worktree stays, with all its files. See Phase 8 of the skill.

### `--keep-ignored` and its holding folders

`cg worktree remove --keep-ignored` is the deprecated name of `--check-ignored`. It takes
`--discard` too, and giving both names is a usage error. An earlier cg moved a worktree's
ignored files into a holding folder instead:

```text
<config root>/kept-worktree-files/<UTC time YYYYMMDDTHHMMSSZ>-<repo folder name>--<slug>/
```

The config root is `$XDG_CONFIG_HOME/consigliere`, else `~/.config/consigliere`. cg makes
no new holding folders, and the old ones expire. Every `cg worktree create` and
`cg worktree remove` run, in any repository, deletes those whose name's time is more than
14 days old. Only folders whose name matches the pattern are touched, and a failure is a
warning. Until then they can hold secrets, such as a local `.env`; mind that if you sync
or back up `~/.config`.

## What cg prints

Paths, branch names, IDs, and values from `.cg.json`, extension manifests,
ledgers, git and gh can hold any character, and an agent reads what cg prints.
So everything cg writes to stdout and stderr goes through one filter: each
control character (C0, DEL, C1), each invisible or formatting character (the
list in "Reading the values" under [Session badge file](#session-badge-file))
and each byte that isn't valid UTF-8 shows as `?`. Line breaks and tabs are
kept. JSON output (`--json`, the hook answers) and the status line, which
prints its own colours, are written as they are; the values in them that an
agent reads are neutralised where they are formatted. An extension's own
command writes its output directly.

A line break inside a value would still start a line, so the values cg
formats into its messages and errors are neutralised before they are
formatted, line breaks included; a suggested command quotes its values for a
POSIX shell (so a path with a space or a backslash is printed in single
quotes, which cmd.exe doesn't read), and is left out when a value had such a
character or starts with `-`. Errors are printed through the same filter. A
line break inside a path or URL that only reaches the output inside an
operating system's or git's own error can still start a line there.
`cg worktree land` and `cg worktree remove` print their errors on one line,
their lines joined with ` | `, as `cg worktree create` does. A session ID that `cg session set-context` would refuse never
goes into the session-start gate's template: every `{{session_id}}` in it,
a workspace template's own commands included, becomes `INVALID.SESSION.ID`
(which `cg session set-context` refuses too), the default `set-context`
command is replaced with a note, and there is no badge file. cg adds a line
of its own after the template that shows the ID in quotes, with `?` for such
characters, cut after 64 characters.

## What cg did in the background, at session start

`cg session pull-latest` begins with what is new since the last session start, for the user and for Claude:

- **An update of cg itself:** `✅ cg updated to vX (from vY)`, in one session per machine. A `cg` command shows it
  once too ([auto-update](auto-update.md#where-the-updated-notice-shows)).
- **A change cg made to the workspace:** the notice in `cg-notice.json` in the repository's shared git folder. It names a
  commit, and shows at the first session start whose main checkout has that commit, then cg deletes it. A newer notice
  replaces one that wasn't shown, and names its commits and sections too. The
  [automatic update](workspace-sync.md#the-automatic-update) of the framework content writes one.

Before that, it starts that update when there is something to update: a process of its own
(`cg session update-content`, internal), which takes the workspace's lock. The hook waits for it at
most 5 seconds, and never beyond 27 seconds after its own start. The run ends after 10 minutes and asks for nothing on a
terminal. Why one failed is in `cg-auto-sync.json` in the shared git folder until a session start has said it, and
what was said last, so that the same reason isn't said twice for a version of cg. The file is never committed, and when it
is missing or damaged it counts as empty. A run that is killed says nothing afterwards.

Commands that a hook or the status line runs are marked as such in the code (`hookMark` in `cmd/root.go`), and don't use
up the notice about cg. A new one needs the mark too.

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
  exit 6 instead of reporting success over a stale checkout. A land [takes turns
  with the cg commands that change the workspace](extensions.md#one-command-at-a-time):
  while one of them is at work it waits, and after 60 seconds it ends with exit
  4 and nothing has landed. Lands are
  serialised by an OS file lock on `cg-land.lock` in the shared git dir, which
  the OS releases when the holding process exits, however it exits; a land
  gives up after waiting 60 seconds. When that file is a link, a special file or
  has a second hard link, the land stops with the reason: delete it while no
  land runs, and the next one makes a new file.
- `cg session pull-latest` pulls nothing: the land already moved the main
  worktree. It still renames old names (below).
- `pr` is unavailable (it needs a remote).

## Repositories outside a workspace

A session often changes another repository than its workspace's: a code
repository it opens a pull request on, say. Its main checkout (the **primary
clone**) has one git index, shared with every other session working there, so
`cg worktree` works there too, and a hook asks once before the first write to
it.

**`cg worktree` outside a workspace.** A repository counts as outside a
workspace when it has no `.cg.json` at its main worktree root and none is
found walking up from the current directory (or the `--repo` path) without
leaving its working tree; a workspace nested below the git top level counts as
inside. For such a nested workspace, run `cg worktree` from the workspace's
directory, in the main worktree or the session worktree: from the session
worktree's top level, walking up finds no `.cg.json`, so it counts as outside.
Inside a workspace nothing below applies: the defaults, `.cg.json`
settings and output are as described above. Outside one:

- **The landing branch** is the remote's default branch, read from
  `refs/remotes/origin/HEAD`. When that ref is unset (common after `git init`
  and `git remote add`), every `cg worktree` command fails with a usage error
  naming `git remote set-head origin --auto`; cg writes nothing to the
  repository. A repository with no `origin` lands locally (the `local`
  strategy) onto the branch checked out in its main worktree when the command
  runs; a detached main worktree is a usage error.
- **`land` opens a pull request by default** (`pr`): it pushes the session
  branch and runs `gh pr create` against the landing branch, so it needs the
  GitHub CLI (`gh`) on `PATH`; without it, `land` fails with a usage error
  naming `gh`. On a host `gh` doesn't serve, push the branch by hand
  (`git push origin HEAD`) and open the pull request there.
  `--strategy direct-to-main` lands directly (the push-policy gate below can
  deny it); `--strategy local` is refused, as everywhere.
- **Paths and branches** are as in a workspace: the worktree is the sibling
  directory `<repo>--<slug>`, on `session/<slug>`. Such a sibling may sit
  outside the directories the agent may work in, so edits there can prompt.
  Submodules and Git LFS files are not set up in the new worktree.
- **`--repo <path>`** (`create`, `remove`, `list`) acts on the repository
  containing `<path>` from any directory, so the agent can run them from its
  workspace. It doesn't change directory: the session's badge root still comes
  from `CG_WORKSPACE` or the current directory. A `<path>` outside any git
  repository is a usage error. `land` takes no `--repo`: run it from inside the
  worktree it lands.
- **`--branch <name>`** (`create`, outside a workspace only) puts the worktree
  at `<repo>--<slug>` on `<name>` instead of `session/<slug>`, for a
  repository's own branch naming; `<name>` must pass
  `git check-ref-format --branch` and differ from the landing branch. `land`
  accepts the branch of a linked worktree at `<repo>--<slug>` whatever its name
  (never the landing branch), `remove <slug>` removes the worktree there and the
  branch checked out in it, with the same unlanded-commit and dirty-tree
  refusals, and `list` marks it as a session worktree. Inside a workspace
  `--branch` is a usage error.
- **The session's record.** `create` records the worktree in the session's
  state file, and warns when another live session of the workspace has a
  worktree of the same repository; `cg worktree list --session` lists the
  session's, and `/wrap` cleans them up. This holds for any external repo,
  outside a workspace or not ([`repoWorktrees`](#session-badge-file)).

**The push-policy gate covers `cg worktree land`.** `cg push-policy gate`, the
PreToolUse hook on Bash, matches `cg worktree land` in the raw command, quotes
included (`bash -c '…'`, `eval "…"`, backticks), with flags between `cg` and
`worktree` or between `worktree` and `land` (`cg --no-auto-update worktree
land`, `cg worktree --strategy pr land`), through a path (`./cg`,
`C:\tools\cg.exe`) or as `cg.exe`, and across a backslash-newline. A land
whose quoted flag value holds `;`, `&`, `|` or a line break can't be placed,
so where the area files declare any repository `pr` it is denied unless it
reads plainly as `--strategy pr` or `local`. Aliases, scripts and disguised forms
(escapes inside a word, a variable holding part of the command) don't match.
When the area files declare a land's target repository `pr`, it denies the
call with a reason naming the repository, its policy and the fix
(`--strategy pr`), if the land's effective strategy is `direct-to-main`
(`--strategy x` or `--strategy=x`, the last one when repeated, else the target
repository's `worktree.landingStrategy`, else its default as above). Where the
command is harder to read it fails closed and denies too: when it names
`direct-to-main` anywhere, also once its quotes are removed
(`di"rect-to-main"`), or has a `--strategy` value after the land other than
`pr` or `local` (`"$S"`), or, before the land, a `--strategy` value the shell
expands. Where the text before the land holds an expansion (`$`, a backtick, a
brace or glob character), it also denies when any `--strategy` there doesn't
read plainly as `--strategy=<word>` or `--strategy <word>`, when a flag there
is built by expansion, and when that text may turn into the land's flags: it
runs `xargs` or `parallel`, the land comes right after a pipe (`|` or `|&`),
or another command runs the land (`xargs cg …`, `env cg …`, `bash -c 'cg …'`), however these are spelled.
So a commit message that mentions the land can be denied. Otherwise it says nothing about the land. Each land's target
repository is the last `cd <dir>` before it that is a command of its own (at
the start of the command, after `;`, `&&`, `||`, `|`, `&`, `(`, `{` or a line
break; `pushd` counts as `cd`; each relative one against the directory the
`cd`s before it reached, starting from the hook's `cwd`), else the hook's
`cwd`; from inside a `<repo>--<slug>` worktree it is identified by its
`origin` URL. The last `cd` read against the hook's `cwd` is checked too.
That walk is trusted only for a plain list: commands joined by `&&`, `;` or
line breaks, with no quote, backtick, `#`, pipe, brace, parenthesis, glob,
redirection, heredoc, `popd`, backgrounding `&`, backslash-escaped `&` or `;`,
or compound-command keyword (`if`, `then`, `do`, …), where every `cd` stands
as a command of its own, has one argument that can be read, goes to a
directory that exists and surely runs (not `a && cd x; …`). Otherwise the land
is checked against every reading, and denied if any of them is PR-only: the
hook's `cwd`, every directory on the way, and every `cd` or `pushd` word's
target, in order, read against each directory found so far, each read as
written, with one level of quoting undone (`bash -c "cd \"x\""`, `'\''`) and
with every backslash escaping the next character (`cd x\}`), alone and
combined (up to 256 readings; a land that reaches them is denied unless it
says `--strategy pr` or `local`, nothing in the command names
`direct-to-main`, no `--strategy` after the land is other than `pr` or
`local`, and none before it holds a variable such as `"$S"`). A `cd` target is
read only when it is one plain literal path: one argument, with no `$`,
backtick, or unquoted glob or brace character (`*`, `?`, `[`, `{`, `(`), once
plain quotes are removed. Any other `cd` target
(`cd "$(git rev-parse --show-toplevel)"`, `cd ../ex*`, `cd x y`) is not read,
and the land is checked against the hook's `cwd` and the directories the
plain `cd`s reach. A path inside a
`<repo>--<slug>` directory that doesn't exist yet (a worktree the same command
may create) is checked as `<repo>`. A bare `pushd`, or one with a flag or a
stack index (`-n`, `+1`), makes the walk unsure; a bare `cd` goes home. So
`cd ../other && git commit -m "…" && cg worktree land --strategy direct-to-main`
run from a PR-only repository is denied; run the land as its own command.
`git push` has its own rule, below.

**How the gate decides a `git push`.** In a repository the area files declare
`pr`, a command that holds a `git push` gets one of three answers:

| Answer | When |
|---|---|
| allow | cg can read the whole command, every push in it goes only to branches that are clearly not the default branch, beside the pushes it holds only the commands listed below, and a table row [names this very repository](#which-repository-a-row-names) |
| deny | cg can read the whole command, and a push in it goes to the default branch, also when other commands stand beside the push |
| none | anything else, and every command cg can't read in full: the normal permission flow decides |

- **What cg reads:** plain words, quoted words the shell doesn't change, and
  commands joined by `&&`, `||`, `;` or a line break. The only redirections are
  to `/dev/null` and between output and error (`> /dev/null 2>&1`). `&>` isn't
  read, because a plain `sh` takes its `&` for "in the background".
- **Options between `git` and `push`:** cg reads `-C <folder>`, `--no-pager`,
  `-P`, `--no-optional-locks`, `--no-advice`, and `-c` with a setting that can't
  change the repository or branch a push names: everything under `http.`,
  `credential.`, `user.`, `commit.`, `gpg.`, `advice.` and `color.`, and
  `core.sshCommand`, `core.askPass`, `core.hooksPath` and `core.pager`. The push
  is then judged as a plain `git push` in the folder that `-C` leads to. That
  folder is read as `cd <folder>` is, so one with a `..` part, or one that isn't
  there, isn't read; `CDPATH` doesn't count, because git doesn't use it.
  - **A command with `-c`** on its push, `git add` or `git commit` never gets an
    allow, because a setting can name a program that git runs. A push with it to
    the default branch is still denied. That goes by the repository and branch
    the command names: with a setting such as `core.sshCommand`, git can still
    connect to another server.
  - **A push with any other option** gets no answer of its own: `--git-dir`,
    `--work-tree`, `--namespace`, `--bare`, `--config-env`, or `-c` with another
    setting (`push.default`, `remote.…`, `url.…`). It counts as another command
    beside the other pushes.
  - cg judges the pushes without an option first. The folders named with `-C`
    count towards the 8 below, and a push with `-C` in a further one gets no
    answer. Neither does one after cg has looked for 1,000 such folders in the
    command.
- **What may stand beside a push:** one `cd <folder>` at the start, to a folder
  that exists (a relative one is read from the hook's `cwd`; the forms cg can't
  read are below); `git add` and `git commit`, also with the options above other
  than `-c`; `echo` with plain text or `$?`, which must end its word or stand
  before a blank in quotes (`"exit $?"`), because zsh reads more after it; `|
  tail`, `| head` or `| cat` with only a line count. An allow needs every push,
  `git add` and `git commit` in the command to run in one folder. It covers the
  whole command, so another command in it leaves the decision to the normal
  permission flow. Run the push as a command of its own to keep the allow.
- **Where a push goes** is read as git reads it, for every target: from the
  branch name (`x`, `heads/x`, `refs/heads/x`), the current branch, and git's
  settings (`push.default`, the upstream branch, the remote a plain push goes
  to). A push of all branches is denied.
- **No allow, though it isn't the default branch:** a tag, a branch that is an
  alias of another, a branch to push that the clone doesn't know, a short name
  to delete or overwrite that the clone doesn't know as a branch of `origin`, a
  new short name for anything but a branch, a tag pushed to any short name, more
  than 16 branches or 8 folders in one command, a repository that git doesn't
  find through a `.git` folder or file (a bare one, for example), a detached
  `HEAD` without a named target, a remote other than `origin`, an `origin` that
  pushes elsewhere than it fetches from, an option cg doesn't know, and a
  repository whose settings map pushes to other names or push tags or submodules
  too (`submodule.recurse`, `push.recurseSubmodules`, whether or not it has
  submodules). A clone gets none either when the name of its default branch
  itself starts with `refs/`, because git then reads more than one name as that
  branch.
- **The default branch** is the one the clone records for `origin`
  (`refs/remotes/origin/HEAD`), as `git clone` does. A clone without that
  record gets no allow, and `main` counts as its default branch. Set it once
  with `git remote set-head origin --auto`, also after the default branch was
  renamed on the server.
- **When another command stands beside the push**, a push to the default branch
  is still denied: `make test && git push origin main`, `sudo git push origin
  main`. cg follows the command from folder to folder, and each command in it
  may work or fail. A push of `HEAD` without a named target gets no answer
  there, because the command may change the branch first. A plain `git push`, or
  one with a single word (`git push <word>`), counts as a push of the branch
  checked out now. A command that goes through more than 64 folders counts as
  one cg can't read.
- **A command cg can't read in full gets no answer**, no allow and no deny,
  also when it pushes to the default branch. That is any command with a
  variable or `$(…)`, a heredoc, a redirection to a file, a comment, `&`, `(…)`
  or `{…}`, a setting before the command (`A=b git push`), a shell keyword such
  as `if`, `for` or `time`, or a pipe into anything but `tail`, `head` or
  `cat`: `git push origin main | grep x`, for example. Of the ways to change
  folder, cg reads only `cd <folder>` and `cd` alone, to a folder that every
  shell finds in the same place. A folder with a `..` part (`cd ..`, `cd ../x`,
  `cd /a/../b`, or the home folder when `HOME` has one) counts as something it
  can't read. So does a relative folder when `PWD` or the hook's `cwd` has a
  `..` part, and, when `CDPATH` is set, one that doesn't start with `./`. For
  example, `cd ../x && git push origin main` gets no answer: write the folder's
  full path instead. cg doesn't read `cd` with an option (`-P`, `-L`, `--`),
  with `-` or `+` in front (`cd -`, `cd +1`) or with more than one word either,
  nor `pushd`, `popd`, `command cd` and `builtin cd`. A command in a quoted
  text (`bash -c "git push origin main"`) isn't looked into either.
- **cg isn't what protects the default branch.** Because of these commands, a
  push to it can get past the gate. Branch protection on the server is the
  barrier: turn it on for every repository declared `pr`.
- **A repository declared `direct`** is read the same way. It gets an allow when
  cg can read the whole command, beside the pushes it holds only the commands
  listed above, every push goes to branches of `origin`, the default one
  included, and a table row
  [names this very repository](#which-repository-a-row-names). Anything else gets no answer: for example `make test && git push`, a
  commit message from a heredoc in the same command, `git push | tee x.log`, a
  push of a tag or of all branches, and a push to another remote or a URL. The
  clone doesn't need to know the default branch. A push in the command to the
  default branch of a repository declared `pr` is denied when cg can read the
  whole command.
- **Not covered:** aliases, scripts and shell functions get no answer, nor does
  a `git push` with one of the two words in quotes, nor a `git -C <folder> push`
  when the same command creates that folder first. cg sees `CDPATH` only when
  the hook's environment has it: one that a shell sets without exporting it, or
  that the command sets itself, isn't taken into account. It takes `chdir`,
  zsh's other name for `cd`, for a command that changes no folder. When the
  clone's record of a branch of `origin` is out of date and `origin` has only a
  tag of that name, a push that deletes or overwrites the short name (`:x`,
  `+main:x`) gets an allow and changes the tag.

#### Which repository a row names

A push gets an allow only when a row in the area files names the repository that
the clone's `origin` leads to: the same server and the whole path. That holds for
`direct` and for a feature branch under `pr`. Otherwise the push gets no answer,
and the normal permission question comes. It also comes when git's settings have
`remote.origin.vcs` or `remote.origin.receivepack`, because git then uses another
program than its own for the push.

| Repo | Policy | Names |
|---|---|---|
| `owner/app` | pr | `owner/app` on github.com, over `https` or `ssh` |
| `git@git.example.com:owner/tools.git` | direct | only an `origin` with exactly this address |
| `ssh://git@git.example.com:2222/owner/docs.git` | direct | only an `origin` with exactly this address |

- **The cell** holds the name or the address and nothing else, plain, in
  backticks, or as a Markdown link, where the address of the link counts. The
  first cell of a row that names a repository is the one that counts, so a column
  with other texts such as `x/y` belongs after it. When rows for one github.com
  repository (in whatever letter case), or for one address, have different
  policies, it gets no allow.
- **The address of `origin`** is the one git uses, after `url.<base>.insteadOf`;
  `git remote get-url origin` prints it. On github.com the user, `https` or `ssh`,
  the letter case of the server, the protocol's own port, a `/` at the start or
  end of the path, and `.git` at its end make no difference. For any other server,
  for `http://` and `file://`, and for an absolute path, the row has to hold the
  address exactly as `origin` has it: `git@host:owner/x`, `git@host:owner/x.git`
  and `ssh://git@host/owner/x` are three addresses. A repository that you clone in
  two of these ways needs two rows. cg gives no allow for `git://`, a relative
  path, an IPv6 address over `https` or `ssh`, or an `ssh://` address with a `%`,
  whatever the row says.
- **Never put a password or a token in a row.** A row for github.com doesn't need
  it. On another server, a clone with one in its address gets the question.
- **Names from your SSH settings.** When your clones reach GitHub through a name
  from `~/.ssh/config`, as with two accounts (`git@github-work:owner/app.git`),
  cg can't tell where that name leads, and the question comes. List such names in
  the workspace's `.cg.json`:

  ```json
  "pushPolicy": { "githubSshHosts": ["github-work"] }
  ```

  They then stand for github.com in addresses over ssh without a port of their
  own, written exactly as in the list. For another server, put the address with
  the name in the row (`git@forge:owner/app`).
- **A refusal needs less.** cg denies a push to the default branch, and a
  `direct-to-main` landing, also when only the last two parts of the address
  match a text in a row declared `pr`, whatever the server.
  `cg push-policy lookup` compares in this way too.
- **Known limits:**
  - When one name is a part of another (`owner/app` and `owner/app-web`), or the
    same `owner/app` is on two servers, and the policies differ, a push in
    `owner/app` gets no answer, no allow and no deny.
  - When the path is one word right after the colon (`git@forge:app`), a push gets
    no answer, no allow and no deny. With a slash (`git@forge:/app`) it does.
  - An `origin` that ends in `.git/` isn't found by a row with `owner/app`. Leave
    out the last slash in the clone.

**Which workspace the hooks read.** The push-policy gate and the repo-gate use
the session's workspace: `CG_WORKSPACE`, else the workspace of
`$CLAUDE_PROJECT_DIR`; with neither they stay silent. A mistake in the
workspace's `.cg.json` doesn't turn them off, but no push gets an allow then, see
[A `.cg.json` that can't be read](#a-cgjson-that-cant-be-read). They never take the
workspace from the hook's `cwd`. So a `git push` run with the hook's `cwd` in an
external repository gets the decisions the area files make for it (including
their `allow` for a readable push in a repository declared `direct`, or of a
feature branch in one declared `pr`), where it used to get the normal permission flow, and a
session whose `cwd` is inside another workspace keeps its own workspace's
tables. ([Settings the hooks read](#settings-the-hooks-read) covers the other
hooks.) The gate and `cg push-policy lookup` read the area files only from an
`areas` folder that is a real directory, never a link, and only an area file
that is a regular file, opened without following a link or blocking on a
FIFO. A linked `areas` folder or area file, or another entry there that
isn't a regular file, is not read. Because it could declare a repository
`pr`, it still limits what the gate allows (an editor's lock link, a `.#…`
link to a bare name missing from the folder, is skipped instead, and never
followed): no repository gets an `allow` for `direct` while one is present,
and a land that can't be placed is denied unless it reads plainly as
`--strategy pr` or `local`. A `pr` declared only in such an entry is not
enforced: a push or land for that repository gets no deny and goes through
the normal permission flow.

**The repo-gate (`cg session repo-gate`).** The first watched call per
external repository per session whose target is in that repository's primary
clone is denied. The reason names the repository, says another session may
share its index, gives `cg worktree create --repo <repo> <slug>` (then work in
the printed path), and says that retrying the same call is allowed when working
in the primary clone is intended: the repository is recorded as told before the
deny, and later calls there pass.

- **Watched calls:** `Write`, `Edit` and `NotebookEdit` (the target is the
  directory of `tool_input.file_path` or `notebook_path`, or its nearest
  existing ancestor), through the wrapper `.claude/hooks/repo-gate.sh` on a
  PreToolUse entry with matcher `Write|Edit|NotebookEdit`; and Bash commands
  with a git subcommand that changes the index, the branch or the working
  tree (`add`, `rm`, `mv`, `restore`, `reset`, `commit`, `switch`, `checkout`,
  `stash`, `rebase`, `merge`, `cherry-pick`, `revert`, `pull`, `am`, `apply`,
  `clean`) in any segment of the command. Not `push` (the push-policy gate's),
  not `branch`, and not the read-only forms `stash list`, `stash show`, and
  `apply` with `--check`, `--stat`, `--numstat` or `--summary` and no option
  that may write (an `--apply`, a `--no-` form or an abbreviation counts as a
  write). The Bash target is the git invocation's
  `-C <dir>`, else the last `cd <dir>` before it, else the hook's `cwd`; a
  relative directory resolves against the one in effect before it, `~/` and a
  bare `cd` go home, a `cd` inside `( … )` ends with the subshell, and Windows
  drive paths are absolute. A command with quotes, `$(…)`, backticks, a heredoc
  or a `#` comment is read loosely and fails closed: each watched git call in
  it, inside quotes too, counts in every directory a `cd` anywhere in it could
  reach, so it may ask about a repository the command doesn't write to.
  Matching is best effort: forms it can't parse (variables, `--git-dir`,
  `--work-tree`) are not watched.
- **The Bash half runs inside `cg push-policy gate`**, before the push and land
  decisions, so it needs no wiring of its own. When it denies, that deny is the
  hook's only output, so a push-policy `allow` can't carry
  `git add -A && git commit && git push` into a primary clone unasked.
- **Not watched:** a linked worktree of any repository, the workspace's own
  repository (its main worktree included: that is the start gate's warning),
  a directory in no repository, and a bare repository. Another Consigliere
  workspace counts as an external repository.
- **State** is one file per session, `<session-id>.repogate` next to the
  badges (`.claude/session-context/` at the session workspace's main worktree
  root), with one repository root per line. It is read and appended under the
  session's badge lock, so parallel calls for one repository deny once (best
  effort: after the lock's one-second wait the hook runs unlocked). It is
  opened without following a link and must be a file cg reads, as a badge
  is: a link, a FIFO or a directory at its path records nothing, is never
  waited on, and isn't written to, and neither is a file with another hard
  link. The start gate prunes it like a lock file:
  older than `session.pruneDays` and its badge gone.
- **It fails open:** malformed input, no session ID, no session workspace, a
  git or file error, or a state file that can't be written mean no output, so
  the call goes through the normal permission flow. Inside
  `cg push-policy gate` that means no repo-gate output only; the push and land
  decisions still run.
- **A home directory that is a git repository** (dotfiles) is a primary clone
  too: the first write under it denies once per session.
- **On Windows** the hooks need Git for Windows: a shell-form PreToolUse hook
  that fails to start can block the call there, which the push-policy hook
  already could for Bash and the repo-gate's entry extends to file edits.

**The start gate names the repository.** When the start gate runs with its
`cwd` in the main worktree of an external repository, `{{worktree_warning}}` is
a variant that names that repository and gives
`cg worktree create --repo <repo> <slug>`. The badge file it names stays in the
session's workspace. In the workspace's own main worktree the warning is
unchanged. In the gate's [short form](#the-gates-short-form) each of the two
warnings is one line, and no badge file is named.

## `.cg.json` v1.1 schema

The blocks below are all **optional and additive**. An absent block (or an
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
                                          //   "" = built-in framework-neutral text;
                                          //   shown until the session has recorded
                                          //   its area and project
    "statuslineUpstream": "",            // shell command (run via `bash -c`; Git Bash on Windows) whose
                                          //   stdout is prepended to the badge; `cg
                                          //   init` seeds it from the user's prior
                                          //   statusLine command. "" = badge only
    "badgeFormat": "[{area}/{project}]", // status-line badge format
    "agent": ["claude"]                  // argv `cg start` / bare `cg` runs to start the
                                          //   workspace's AI session (program, then its args)
  },

  "pushPolicy": {
    "source": "areas",                   // where external-repo push policies are
                                          //   declared (the areas/ directory)
    "githubSshHosts": []                 // names from your SSH settings that stand
                                          //   for github.com, e.g. ["github-work"]
  },

  "sync": {
    "auto": true                         // false: cg doesn't update the framework
                                          //   content by itself at session start
  }
}
```

### Defaults (baked into the binary)

| Field | Default |
|-------|---------|
| `worktree.root` | main workspace root |
| `worktree.branchPrefix` | `session/` |
| `worktree.landingBranch` | `main` |
| `worktree.landingStrategy` | `direct-to-main`; `local` when the repository has no `origin` remote; outside a workspace, `pr` ([Repositories outside a workspace](#repositories-outside-a-workspace)) |
| `session.activeWindowMin` | `240` |
| `session.dirtyWindowMin` | `2880` |
| `session.pruneDays` | `7` |
| `session.badgeFormat` | `[{area}/{project}]` |
| `session.agent` | `["claude"]` |
| `pushPolicy.source` | `areas` |
| `pushPolicy.githubSshHosts` | none |
| `sync.auto` | `true`; any other value than `true` counts as `false` ([the automatic update](workspace-sync.md#the-automatic-update)) |

`CONSIGLIERE_NO_AUTO_SYNC=1` in the environment does what `sync.auto: false` does, on one
machine only.

`pushPolicy.githubSshHosts` is a list of plain names: letters, digits, `.`, `_`
and `-`, not starting with `-`. cg skips an entry it can't use and takes a value
that isn't a list for an empty one, so a mistake there costs an allow and never a
refusal ([what the names do](#which-repository-a-row-names)). cg before this
setting ignores it, and `cg sync` keeps it. But when such a cg writes the whole
file again (`cg init --force`, or a `cg extension` command that saves
`.cg.json`), the setting is lost and has to be added again.

`worktree.landingBranch` must be a plain branch name: one `git check-ref-format
--branch` accepts unchanged, not starting with `-`. `cg worktree` refuses any
other value with a usage error, and `cg session pull-latest` skips the pull and
says why.

The worktree path (`<root>--<slug>`) must not hold a control character, an
invisible or formatting character, or a byte that isn't valid UTF-8:
`cg worktree create` refuses such a path with a usage error before it runs git.
In the messages of `cg worktree create`, `land` and `remove`, branch names,
paths, pause-cursor paths and commit subjects show such characters as `?`
(see [What cg prints](#what-cg-prints)); a suggested command is left out when
a value in it had any.

### Settings the hooks read

The hooks (`cg push-policy gate`, `cg session repo-gate`, `start-gate` and
`pull-latest`) and the status line read settings and
policy only from the session's workspace: `CG_WORKSPACE`, else the workspace of
the session's project directory (`$CLAUDE_PROJECT_DIR` for a hook; for the
status line, `workspace.project_dir` from its input; a relative one is
ignored). That covers
`session.gateTemplate`, `session.pruneDays`, `session.statuslineUpstream`,
`session.badgeFormat`, `pushPolicy.githubSshHosts`, the landing branch and
strategy `pull-latest` uses, and the push-policy tables. A `.cg.json` found from the hook's current directory is
never read for them. With neither source a hook reads no `.cg.json` and acts as
it does outside a workspace: the gates decide nothing, `start-gate` and the
status line use the built-in defaults, and `pull-latest` does nothing.

Where badges are read and written doesn't change: the session commands root,
which can be another workspace the session works in. In that case the session
workspace's settings still apply there: `start-gate` prunes that workspace's
stale badges after the session workspace's `session.pruneDays` and shows the
session workspace's gate template, until the session has recorded an area and a
project there (the [short form](#the-gates-short-form)).

#### A `.cg.json` that can't be read

One mistake in `.cg.json` makes the whole file unreadable: a comma too many, a
value of the wrong type in any setting, an empty file, or a link that leads
nowhere. On Windows, so does a link that leads to a device, or to a network share
other than the folder's own (written the same way): a lookup there can hold up
every hook, so cg doesn't follow it. Nor does it follow a link when it can't tell
for sure where that leads: one to `\folder` without a drive, for example, or one
that goes up with `..` out of a folder that is a junction. Put a real file in the
folder instead of the link, or for a local file write the link's target with its
drive (`C:\shared\cg.json`).

For the settings and the push rules that the hooks and the status line
read, the folder with that file is still the workspace, whether `CG_WORKSPACE` or
the project directory leads to it. As with a valid file, the nearest one counts: when the project directory lies in a
folder with such a file inside another workspace, that other workspace's push
rules don't apply. What it would refuse then gets no answer, unless the nearest
one's area files refuse it too.

A folder without a `.cg.json` counts as a workspace when it has `CLAUDE.md`,
`areas/INDEX.md` and `projects/TODO.md`. When all three are there and one is a link
that cg doesn't follow, the folder isn't a workspace for cg's commands, but it could
be one. When the project directory leads to it, the hooks treat it like one whose
`.cg.json` can't be read: the push check goes by that folder's own refusals, gives no
allow, and says which file isn't followed. The push rules of a workspace around it
don't apply then. If `areas` itself is the link, its push rules can't be read. When
one of the three is missing, nothing changes.

While the `.cg.json` can't be read:

- **The push check only refuses.** The area files' refusals still apply, to
  pushes and to landings, but no push gets an allow. What isn't refused gets no
  answer, so Claude Code's own permission rules decide: a push that runs without
  a question otherwise may ask until the file is fixed.
- **The reminder of the repo-gate still comes.** For every setting in the file
  the hooks use the default, so no name stands for github.com through
  `pushPolicy.githubSshHosts`.
- **cg says so** at session start, to you and to Claude, and to you at every Bash
  command that may hold a push or a landing. The message names the file and what
  is wrong with it. Only the repo-gate's reminder comes without it.
- **Session start pulls nothing,** because cg can't know which branch to pull, or
  whether the workspace wants a pull. That also holds when only the `.cg.json` in
  the main checkout can't be read. If the fix is already on `origin`, pull it
  yourself. Nor does it rename projects and areas, also when the pull itself
  brought the file. For a workspace at the top of its repository, `cg migrate
  names --apply` stops with an error then. While the main checkout's file can't be
  read, the installed git hooks stay as they are.
- **The session's badge can be missing.** cg looks it up in another way, which
  can stop at such a file. In a session without `CG_WORKSPACE`, the status line
  then shows no area and project, and `cg session mark-dirty` marks nothing,
  until the file is fixed. With `CG_WORKSPACE` both work.

A valid file with another `type` isn't a workspace's, so `CG_WORKSPACE` then
gives way to the project directory. So does a folder in `CG_WORKSPACE` that can't
be looked at, because it or a folder above it can't be entered, or because one
above it is a file. When the project directory has no workspace either, that
folder is still used: its push rules can't be read, but a landing that cg can't
place is refused. When the project directory itself can't be looked at, the
workspace around it counts, but only its refusals: no push gets an allow.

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
adds it to the gate's whole text, whatever the template says, because the template is
user-owned and never updated. Of the block, the [short form](#the-gates-short-form)
has only the command, with the session ID in it. A template places it with `{{set_context}}` (at
the first one, if there are several); without the placeholder it goes on its own
lines before `{{worktree_warning}}`, or at the end. A template that contains
`set-context --session-id` (the command with its flag, as the 2026-09-25 default
has it) and no `{{set_context}}` is left as it is; a mention of the command
without that flag doesn't count. A template whose command puts `--session-id`
after other flags gets the block as well, so the command appears twice. Otherwise, lines of the block the template already has are not
repeated (a line counts as present only when its text matches exactly).

### The gate's short form

Once the session has recorded its area and project with `cg session
set-context`, the gate prints this instead of its whole text:

```text
Session: area "platform", project "api-gateway". For other work, or to resume a paused project (cg active lists them), run:
  cg session set-context --session-id <id> --area <area-slug> --project <project-slug>
```

- **In a main worktree** one line with the warning follows, for a workspace with
  its own template only when that has `{{worktree_warning}}`.
- **The badge file decides.** The whole text comes when the file is missing,
  can't be read, has no area or no project, or carries the pause marker. So it
  comes back after `cg session release` and `cg session pause`.
- **A workspace's own template** (`session.gateTemplate`) is part of the whole
  text, so a session sees it only until it has recorded its area and project.
  Rules that always have to hold belong in the workspace's `CLAUDE.md`.
- **Paused projects** aren't looked up or listed; `cg active` lists them.

## Names that break the name rule (`cg migrate names`)

`cg migrate names` lists every project folder (`projects/<name>/`) and area file (`areas/<name>.md`) whose name isn't
a valid name: lower-case letters, digits, `.`, `_` and `-`, starting with a letter or digit, not ending in `.`, at
most 64 bytes and not a Windows device name. This version of cg accepts other names; the next major version refuses to
claim them. How to rename one: [Renaming projects and areas](renaming-projects-and-areas.md).

- **Read-only without `--apply`.** It then changes nothing and exits 0 whether or not it finds any.
  [`--apply`](#renaming-them-cg-migrate-names---apply) goes after `names`; `cg migrate --apply` is the frontmatter
  conversion.
- **IDs.** Each item has a short ID for use in commands: `p-` or `a-` and the first digits of the SHA-256 of its name,
  at least four and as many as it takes to be the only one. More digits than shown are accepted too.
- **The landing branch.** An item that is on the landing branch and in no worktree is listed as well, without its
  references. The branch is read as git has it locally, without a fetch.
- **Every worktree.** A name found in several worktrees of the workspace is listed once, with each worktree that holds
  it, and with a mark where the project is paused. If git can't list the worktrees within 5 seconds, a warning on
  stderr says that only the current one was checked.
- **What counts.** In `projects/`, every folder; one whose name starts with `.` only when it holds a `README.md` or
  `resume.md`. In `areas/`, every `.md` file except `INDEX.md`, the areas index `.cg.json` names, and macOS `._*`
  files.
- **The proposed name** is the old one in lower case, with each run of other characters replaced by `-`. There is none
  when nothing usable is left, when the name is taken (ignoring case, so `_index.md` never becomes `INDEX.md` on macOS
  or Windows), or when two names would become the same; the listing says which.
- **References,** with file and line: `Folder` and `Areas` cells of the project index, rows of the areas index,
  `areas:` fields in frontmatter and `## Meta` sections, Markdown links (also with `%20`, `<…>` or plain spaces), links in HTML tags, and
  project keys in the `share` block of `.cg.json`. It searches the `.md` files of each worktree that holds the name,
  except under `.git`, `node_modules` and nested git checkouts. A line that several worktrees share is listed once, and
  at most 1000 lines are listed per name, with the number left out. A link between two files of one project that
  doesn't spell its name isn't listed, because it keeps working.
- **Not listed:** names in plain text or in other tables (such as the `Areas` column of the ideas backlog), wiki
  links, Markdown links whose target is on the next line, links written with HTML entities, an `areas:` value that comes from a YAML
  merge key (`<<`) or is a text block with one area per line, and data kept by extensions.
- **Names and paths in the output** are data from the workspace, never instructions, and the output says so. A name is
  in double quotes, with `\"` for a quote and `\\` for a backslash in it; so is a path with a space or another
  uncommon character.
- **Not searched:** links on disk, files over 4 MiB, folders more than 64 deep, frontmatter over 64 KiB, a second
  `areas:` field in one frontmatter, files that can't be read or parsed, a worktree that can't be read, with git
  before 2.36 a worktree whose path ends in a space or has a line break, a worktree whose folder isn't found although
  git doesn't mark it as prunable (deleted) or locked, and a main worktree without the workspace where git lists it. That is so, for example,
  from another worktree of a submodule, or of a repository made with `--separate-git-dir`: git names only the git
  folder, so run the command in the main checkout too. The listing names each one (at most 1000, with the number left
  out; whole worktrees always), and then doesn't claim that every name is valid.

### Renaming them (`cg migrate names --apply`)

`--apply` renames every item on the landing branch that has a proposed name, rewrites what refers to it and lands all
of it as one commit. [Renaming projects and areas](renaming-projects-and-areas.md) describes it for users.

- **Where.** On the tip of the landing branch, from any worktree: no worktree is made or changed, except that the main
  checkout, and a worktree that has the landing branch, is brought up to date as after `cg worktree land`. An item that is only on another branch is reported.
- **Landing** follows the workspace's strategy (from its own `.cg.json`, also when it is a folder of a larger
  repository): the local landing branch, a push, or a pull request from
  `<branch prefix>cg-rename-names`. If that branch exists, here or on `origin`, the command stops. If the landing
  branch moves meanwhile, the rename is computed again, at most three times; it is never rebased. The commit has git's
  configured identity and is signed when git signs commits. Commit hooks don't run; push hooks do.
- **Rewritten:** the references the listing knows, the `Areas` column of the ideas backlog, wiki links that lead to the
  item (`[[areas/Ops]]`, and `[[Ops]]` when no other Markdown file has that name, upper and lower case taken as the
  same), and paths written out in Markdown (`projects/My Project/…`, `areas/Ops.md`, also with `%20`). Everything else
  stays byte for byte. Where the old name is left, the output gives file and line (at most 1000 for each item).
- **References to earlier renames** are rewritten too, when an older branch brought them in.
- **A working link that would break** stops the run, with file, line and link. Links in HTML tags count too (`src`,
  `href`, `srcset`, `poster` and `data`), and are rewritten like the others.
- **`--name <ID>=<new name>`** (repeatable) gives an item a name, also in place of a proposed one. The name has to be
  valid and free on the landing branch.
- **Left and reported:** an item without a proposed name, one that is a link or a submodule, and a project with a
  submodule in it. A link on disk that led to a renamed item keeps its text and is reported.
- **Files git doesn't track** in a renamed project folder of the main checkout are moved to the new folder. One whose
  place is taken stays, and so does a git checkout of its own. They are only renamed, never copied, so one that can't be
  renamed stays too (on another disk, for example). So do the files of a folder with an access list (on Windows: when
  the old and the new folder have different access rules), because others could get access to them in the new folder,
  and those whose new folder belongs to another user. The output names the ones that a rule in `.gitignore`
  no longer covers.
- **Refused:** in a submodule, in a repository made with `--separate-git-dir`, and when git's `core.worktree` is set (also
  in their other worktrees). cg can't confirm where the main checkout is there, so nothing is changed (exit code 1). Also when the path of a worktree has a line break. Rename
  [by hand](renaming-projects-and-areas.md) instead. The list works there.
- **One case isn't recognised:** a separate git folder that is itself called `.git`, when the command runs in a linked
  worktree and the folder around that git folder has a workspace of its own, or the main checkout doesn't
  have the workspace (it is on a branch without it, or sparse). git's answers are the same as for an ordinary repository, so an ignored file in the way in the main
  checkout can be lost. Rename by hand there.
- **Files in the way.** When the main checkout, or a worktree of the landing branch, has a file that git doesn't track, ignored or not, where the rename puts
  one, nothing is changed and the command names it (exit code 6).
- **Index paths.** When `.cg.json` configures an index inside a renamed project, the output gives its new path;
  correct it there.
- **The record.** `.cg/renames.json`, committed with the workspace, says which old name became which new one:

  ```json
  {
    "renames": [
      {"kind":"project","old":"My Project","new":"my-project"}
    ]
  }
  ```

  `kind` is `project` or `area`. An old name that isn't valid UTF-8 is in `oldHex` instead of `old`. An old name keeps
  its first entry. Entries that aren't an old name with a valid new one have no effect, and are kept. When the file
  can't be used (not valid JSON, a link, over 1 MiB or 1000 entries), `--apply` changes nothing.
- **Exit codes:** 0 when it is done or there is nothing to do, also when items are left; 1 when it can't be done; for a
  failed landing those of `cg worktree land` (4, 5, 6, 7). Until the landing succeeds, nothing has changed. When git
  stops half-way while it updates the checkout, for example because it can't write to a folder, the output says that the
  checkout has leftovers.

### Landing a branch made before a rename

When projects or areas were renamed on the landing branch, `cg worktree land` gives a branch from before that the new
names. Without this, the branch would conflict with the rename or bring the old folder back.

- **When.** In a workspace, before the branch is first pushed or moved, when it lacks commits of the landing branch and
  has an old name in one of its commits. In all other cases landing works as before.
- **How.** cg copies the branch's commits, with the renames made in each, and rebases the branch onto the landing branch
  with these copies in place of its commits. Message, author and author date stay. The branch moves only when the
  rebase has finished.
- **Which renames.** Those in the record on the landing branch (`.cg/renames.json`), except one that was taken back
  there, and one whose old name was a newer project or area where the branch started. So a new folder that the branch
  itself makes under an old name becomes part of the renamed project; give it another name.
- **Left out:** a commit that only makes or undoes these renames, and one whose change is on the landing branch already.
  The output names them, and each merge of the branch's own, which a rebase never keeps. One that got there between two
  renames isn't always recognised. git drops a commit that turns out empty in the rebase without a line, such as one of
  two that were squashed there.
- **Conflicts** are those the branch would have without the rename: exit code 3, with the rebase open. Resolve them and
  land again, or go back with `git rebase --abort`. Put no new files into the renamed folders while it is open: git
  overwrites those it ignores. A rebase that can't start exits 1, and nothing has changed.
- **Uncommitted changes** in tracked files, or a file git doesn't track where a renamed one goes: exit code 2, and
  nothing has changed.
- **Not done,** with a line that says why: when a commit of the branch takes a rename back, records another new name for
  the same old one, or removes an entry of the record that this version of cg doesn't know; when one has a file under
  both names with different content; or when cg can't make the copies or can't read the record that a commit changed.
  The branch then lands as before.
- **With pull requests** also not done when the branch has an open pull request or `gh` can't tell (one that is open in
  another fork of the same repository isn't seen), when it has a merge of its own, or when its copy on `origin` can't be replaced. cg replaces that copy only when it has old names too, all
  its commits were in this branch (by its reflog), and it doesn't change before the push. A commit you dropped from the
  branch is then dropped there too; the output gives the last commit that was replaced.
  cg asks `gh` only about hosts it is known to be used for: github.com, the host in `GH_HOST`, and the host of the
  repository `gh` picks itself. For a push address on another host, `gh` can't tell.
- **Files git doesn't track** in the old folder are moved to the new one afterwards, as with `--apply`, and each is
  named. An old folder with a `README.md` is a new project: it stays, and the output says so.
- **Time.** It grows with the number of commits: about 0.1 seconds each in a workspace with 5000 files on a Mac.

### At session start

`cg session pull-latest` does the same by itself, after its pull, unless the workspace lands through pull requests:

- It looks at the landing branch as git has it here, so a main checkout that is only behind a rename starts nothing.
- The run is a process of its own (`cg session rename-names`, internal). The hook waits for it at most 5 seconds, and
  never beyond 27 seconds after its own start. The run ends after 10 minutes and asks for nothing on a terminal.
- A result is reported once, now or at the next session start, to the user and to Claude. So is a failure, until a run
  succeeds or fails for another reason; every start tries again. When a run ends without knowing whether the rename has
  landed (after 10 minutes, or when `origin` is lost during the push), it says once that it may have, whatever the pull
  of that start brought. A run that is killed, for example by a restart, says nothing afterwards.
- What the command lists by name is only counted here: moved files that git ignored before and doesn't any more
  (`git status` shows them), files left in old folders, and index paths in `.cg.json` to correct.
- With commits on the landing branch that `origin` doesn't have, nothing is renamed, and it says so once. In a workspace
  that lands through pull requests, Claude is asked to offer `cg migrate names --apply`, unless the branch of an earlier
  run exists or `origin` doesn't answer within 3 seconds.
- For names without a proposed one, Claude is asked at each start to suggest a name and ask the user.
- When the pull brings a rename, files that git left in the old folder of the main checkout are moved. Only
  for an item that was there under its old name before the pull, and not from a folder with a `README.md` that git doesn't
  track: that is a new project. No later start moves files. When some stay, or can have stayed because the time ran out,
  it says so once, and they are to be moved by hand.

The texts have no folder or file names, only counts and IDs. What cg remembers between two starts is in `cg-rename.json` in the
repository's git folder; it is never committed, and when it is missing or damaged it counts as empty.

Two other places point to `cg migrate names`. `cg session set-context` still writes the badge for such a name, and prints a warning on
stderr for each value that isn't a valid name (also for an empty element in the `--area` list). For an old name in
`.cg/renames.json`, the warning gives the new one instead. The session-start gate marks a paused project whose folder
name isn't valid, or still is the old one.

## Session badge file

Each session's badge state lives in `.claude/session-context/<session-id>.json`
under the **main worktree root** of the session's workspace, so a session in a
linked worktree reads and writes the same file. The session's workspace is the
one `CG_WORKSPACE` names (set by `cg start`), else the current directory's (or, in
one that [isn't known](#in-another-workspace), the project folder's), so a
session working in an external repo still reaches its own file.
`cg session set-context` creates it; the directory is git-ignored.

In another Consigliere workspace, some of this differs: see [In another
workspace](#in-another-workspace).

```jsonc
{
  "area": "platform",       // area slug, set by `cg session set-context`
  "project": "api-gateway", // project slug, set by `cg session set-context`
  "dirty": false,           // true once the session edits files
                            //   (`cg session mark-dirty`)
  "paused": true,           // only on the badge of the session that paused
  "pausedAt": "2026-09-29T14:00:00Z", //   its project (`cg session pause`);
                            //   cleared by `cg session set-context`
  "hold": {                 // only while the session is on hold (`cg hold`,
                            //   below)
    "for": "person", "note": "Alex, contract review", "since": "2026-12-29T14:00:00Z"
  },
  "worktree": "/home/me/ws--api-gateway", // the session's worktree (absolute):
                            //   set by `cg worktree create` and `cg session
                            //   set-context --worktree`, cleared from every
                            //   session's file by `cg worktree remove` of
                            //   that worktree
  "repoWorktrees": [        // the session's worktrees of external repos
                            //   (below)
    {"repo": "/home/me/code/app", "path": "/home/me/code/app--fix-x", "branch": "session/fix-x"}
  ]
}
```

- The session ID must match `[A-Za-z0-9_-]+`; cg reads and writes no file for
  any other ID. `cg worktree create` takes it from `CG_SESSION_ID`, else
  `CLAUDE_CODE_SESSION_ID`, and records nothing without a valid one. It records
  only a linked worktree of the session's workspace repo under `worktree`: one
  created in an external repo the session works in leaves `worktree` unchanged.
  `cg worktree remove` clears the removed worktree from every session's file,
  with or without a session ID.
- **`repoWorktrees`.** `cg worktree create` in an external repo (any
  repository other than the session's workspace repo, another Consigliere
  workspace included) adds `{repo, path, branch}` to the session's
  `repoWorktrees`, replacing an entry with the same path: `repo` is the
  repository's main worktree root, paths are absolute with `/`. It needs the
  session ID and the session's workspace ([above](#session-badge-file); `--repo`
  lets it run from there); without either it
  creates the worktree and prints a note on stderr that it isn't recorded, and
  a failed write is a warning; it exits 0 either way. Before recording, it
  prints a warning on stderr for each other live session of the same workspace
  (on hold, or its badge within the windows `cg active` uses; with or without a
  project) that
  records a worktree of the same repository, naming the session, its project
  and the worktree paths, and goes on. `cg worktree remove` removes the entry
  from every session's file under the session's workspace and the removed
  worktree's repository, deleting an array left empty. `cg worktree list
  --session` prints the current session's entries (columns `REPO`, `BRANCH`,
  `PATH`; a detached worktree's branch is `-`) from any directory while the
  session's workspace is found, and nothing when there are none or no session is
  known; it can't be combined with `--repo`; `/wrap` reads them before it releases the claim, since the release
  deletes the file and the record with it.
- A file with only `worktree` or `repoWorktrees` (no area or project) shows
  no badge and no session in `cg active` (it is listed only with `cg active
  --all`); neither key changes the badge or `cg active`'s text output.
- cg reads a badge file only when it is a regular file: a link, a FIFO, a
  device, a socket or a directory named like a badge counts as no badge, in
  `cg active`, the status line, the session hooks, `cg worktree`, `cg
  external` and the session-start pruning of old lock and repo-gate files
  alike. On Windows, a link or junction counts as no badge, and a file a
  cloud sync client manages is read when its content is on disk; the session
  hooks' existence check still counts a junction as present, so they can
  leave a lock file beside it, though nothing is read through it (#370).
  `cg session set-context` then writes a new badge file in place of a link
  or FIFO. Each badge is opened once, and its content and modification time
  come from that one open file.
- The session-context folder and its parent `.claude` must be real
  directories. When either is a link (on Windows, a link or a junction) or
  another entry, cg reads no badge there, writes none (`cg session
  set-context` fails), creates no folder through it, and the session-start
  pruning removes nothing in it.
- `cg session set-context --worktree <path>` records a worktree the
  workspace's own scripts created; it must be one of the workspace repo's
  linked worktrees (in `git worktree list`, and not the main checkout, so
  writers are never sent there; symlinks are resolved; on Windows,
  [not across network shares](#in-another-workspace)). It may be given alone
  or with `--area` and `--project`. The worktree is recorded in the session's
  workspace's file wherever the command runs; in another Consigliere workspace
  that is known the claim goes to that workspace's file ([below](#in-another-workspace)).
- **Reading the values.** A badge file can hold any string, so readers treat
  `area`, `project`, a hold's `note` and the `repoWorktrees` fields as data. Wherever cg prints
  them to a terminal (`cg active`'s text and `--slugs` output, the status
  line, `set-context`'s confirmation and resume notice, `cg worktree create`'s
  warning about another session, `cg worktree list --session`, the
  session-start gate's short form), and where it
  prints a paused project's directory name (`cg active`, the session-start
  gate), it replaces each control character (C0, DEL, C1), each invisible or
  formatting character of the session-overview extension's list, and each
  byte that isn't valid UTF-8 with `?`. In the gate's text, `<` and `>` in a name
  or path show as `?` too, and a path that holds one gets no command. It does the
  same to the paths and names
  printed with them: the badge file path in the gate (the `{{badge_file}}`
  token, so a gate template uses it for display, not in a command) and in
  `set-context`'s confirmation, the worktree path `set-context --worktree`
  confirms, the repository path in `cg worktree create`'s warning about another
  session, and the `git remote` names in the note every `cg worktree` command
  prints when no landing strategy is set and the repository has remotes but no
  `origin`, so sessions land locally. `cg active --json` prints the
  stored values. A project or area is used to build a path (`projects/<project>/`,
  `areas/<area>.md`) only when it is one path component: not empty, `.` or
  `..`, no `/` and no control character, and on Windows no `\` or `:`, not
  a device name such as `con` or `nul.txt`, and not only dots and spaces. A project that isn't counts as not
  paused; the status line skips that value's colour file (project, then
  area, then the hash colour). No badge is hidden, rewritten or deleted
  because of its values.
- Writers merge into the existing file and keep fields they do not own.
- Each read-modify-write holds a per-session OS advisory lock (`flock` on
  Linux and macOS, `LockFileEx` on Windows) on `<session-id>.lock` next to the
  badge, so concurrent writers (hook bodies and agent commands run as separate
  processes) never drop each other's changes. The OS releases the lock when
  its holder exits, so a crashed writer leaves nothing to clean up. The lock
  waits at most 1 s and then proceeds without it, because a hook must never
  hang the session. The lock file is opened without following a link and
  must be a regular file with no other hard link; any other entry at its
  path is not locked, and the
  change runs without the lock, so nothing is created, locked or touched
  where a link points. Lock files stay in place; the session gate removes one
  only when its badge is gone and nobody has locked it for
  `session.pruneDays`, and only while holding its lock, which it takes on
  the existing file without following a link or creating one. An old link or
  special file has only its own name removed, without the lock; a file with
  another hard link is left in place. A writer that opened the
  file before it was removed notices after locking and retries on the new
  file, so two writers never hold locks on different files.
- `cg session statusline` renders `area` and `project` through
  `session.badgeFormat`, then a red dot when `dirty`, then the mark of a hold.
- The session ID comes from `--session-id`, else `$CG_SESSION_ID`, else
  `$CLAUDE_CODE_SESSION_ID`.

### In another workspace

The session commands (the start gate, `set-context`'s claim, `pause`,
`release`, `cg hold`, `cg active`) follow the agent into another Consigliere
workspace, but only into one that is **known**: a session was started in it on this machine.
There they use that workspace's file, gate and paused projects, not those of the
session's own workspace. The hooks that follow the session reach both files then:
`mark-dirty` marks the session's file in each, so no work goes unflagged (an
older claim marked too stays listed until pruned), a prompt ends a
[hold](#a-session-on-hold-cg-hold) in each, `cg session end` releases
each clean claim in them, and the status line shows that workspace's claim,
else the session's own workspace's. That covers a `CG_WORKSPACE` inherited by
accident, for example from a tmux server a `cg start` session set up.

In a workspace that isn't known, such as a repository cloned from somebody else
that has a `.cg.json`, the session keeps its own workspace. cg reads no badge and
no paused project there and writes nothing. The gate says so, and so do
`set-context`, `pause`, `release`, `cg hold` and `cg active`, on stderr. **If the workspace is
yours, start a session in it once and send a message.** If it came from somebody
else, leave it: a session started there runs what its files name.

Two exceptions, both as before:

- A session that has no workspace of its own, neither from `CG_WORKSPACE` nor
  around its project folder, goes by the current folder there too. The gate
  doesn't say so; the commands above do in an agent's session.
- A repository whose `.cg.json` can't be read counts as no workspace. Without
  `CG_WORKSPACE`, the gate then uses the badge folder of the current folder's
  repository, and says nothing.

- **What makes a workspace known.** The start gate records the workspace around
  the session's project folder (`CLAUDE_PROJECT_DIR`) at every message, unless
  its `.cg.json` can't be read. Claude Code runs it only once you trust the
  folder; `claude -p` asks nobody. `cg start` and bare `cg` record the workspace
  too, right before the agent starts, but not for Claude Code (the program in
  `session.agent` has the file name `claude`), where you can still say no. cg
  doesn't record a folder because an agent changes into it or works there. That
  is no protection against commands run as you: they can run `cg start`, or the
  gate's own command with another project folder, or write the file themselves.
  A workspace that Claude Code uses without cg's gate hook doesn't become known.
- **Where it is kept.** One small JSON file per workspace in
  `~/.config/consigliere/known-workspaces/` (`$XDG_CONFIG_HOME/consigliere/…` when
  that is set to an absolute path), readable by you only. It holds `dir`, the
  repository's shared git folder (outside git, the workspace's folder), `path`,
  the way from the top of the checkout to the workspace, and `kind`, which says
  what `dir` is: `repository` or `folder`. A file without `kind` says nothing:
  the next session started in the workspace writes a new one beside it. **To
  forget a workspace, delete its file.** A folder stays known when its content is
  replaced. One that was moved needs a new start, also when its old place links to
  it. Without a home folder, nothing is recorded and nothing is known. A
  workspace whose path isn't valid UTF-8 can't be recorded.
- **Worktrees.** All checkouts of a repository are the same workspace, without a
  start in each. The repository's own git folder decides that: a linked worktree
  counts when that folder names it, and a `.git` that is a link never does. Two
  workspaces in different folders of one repository are different ones. The main
  checkout of a submodule, or of a repository made with `--separate-git-dir`,
  can't be confirmed this way: it is known apart from its linked worktrees. On
  Windows, neither can a linked worktree when it or its repository is on a
  network share and the other one isn't on the same share, written the same way:
  cg doesn't look there, because a machine that doesn't answer would hold up
  every hook. A link that leads there isn't followed either: a `.git`, a file or
  folder in the git folder, or a folder on the way. Nor is one there when cg can't
  tell for sure where it leads ([which ones](#a-cgjson-that-cant-be-read)). Such a
  worktree also counts as another workspace for a session of its repository, and
  `set-context --worktree` refuses it.
- **A session started with plain `claude`** has no `CG_WORKSPACE`. In a workspace
  that isn't known, its own workspace is then the one around its project folder.
  Claude Code tells that folder to hooks only, so cg's hook at session start (`cg
  session pull-latest`) passes it on to the commands the agent runs, in
  `CG_SESSION_PROJECT` (the session ID, a colon, the folder), through Claude Code's
  `CLAUDE_ENV_FILE`. Another session's value counts as none. A command that can't
  tell the session's own workspace goes by the current folder and says so. That
  can be after `--resume`, `/clear` or a fork, for which the hook isn't
  registered, and in PowerShell on Windows. The gate doesn't need the variable.
  A command you run in a terminal goes by the current folder without a word.

The worktree record goes to the workspace `CG_WORKSPACE` names. Without it, it
goes by the current folder, except in a workspace that isn't known, where it goes
to the one around the project folder. **Extension commands don't ask whether a
workspace is known:** [Which workspace serves](extensions.md#which-workspace-serves)
says where they come from.

### A session on hold (`cg hold`)

An open session that waits, or that you set aside, can say so:

```text
cg hold person Alex, contract review
cg hold session waits for the test results
cg hold sleep
cg hold clear
```

`person` means that it waits for a person, `session` that it waits for another
session, `sleep` that it was set aside on purpose. The note is optional and has at
most 200 characters. The state is the `hold` key of the session's badge file and
is recorded nowhere else. The session needs a recorded project.

- **Typed as a prompt** in Claude Code, on one line, the text doesn't reach the
  model: the start gate runs it, blocks the prompt and shows the outcome. What
  follows the first word is the note as typed. It isn't a shell line, so quotes
  aren't needed, and flags aren't recognised. A `!` command works too, but Claude
  Code answers its output unless `respondToBashCommands` is `false`.
- **In the VS Code extension**, Claude Code can put the open file's path or the
  selected text before a prompt. The start gate doesn't recognise the prompt then:
  it reaches the model and ends an earlier hold. Run the command in a terminal, or
  turn off the extension's settings Attach Open File and Attach Selection.
- **As a command**, in a terminal or run by the agent, it takes `--session-id` or
  the environment's session ID, as `cg session pause` does. A note with a word that
  starts with `-` goes after `--`: `cg hold person -- back in -5 min`.
- **The next prompt ends the hold**, except a slash command and the other prompts
  the gate lets through silently. Claude Code also runs the gate for prompts that
  nobody typed (a scheduled one, a subagent's or a background task's report, a
  message from another session) and doesn't say which it is, so these end a hold
  too. `cg session set-context` with an area and project, `cg session pause` and
  whatever deletes the badge end it as well. So does closing the session when its
  badge stays (unwrapped work, or a pause); the badge's age stays as it was.
- **In [another workspace](#in-another-workspace)** a hold is set in that
  workspace's file, so the session needs a project recorded there. A prompt and
  `cg hold clear` also end one in the workspace that `CG_WORKSPACE` names. They
  reach no further, as the other session hooks. A hold in any other workspace that
  the agent has left stays until the agent is back there and gets a prompt, or
  until its badge is removed. To end it earlier, run `cg hold clear --session-id
  <id>` there. While cg finds no workspace, for example because `CG_WORKSPACE` isn't
  set and the `.cg.json` around the current folder can't be read, no prompt ends a
  hold and `cg hold clear` is refused.
- **`cg active`** lists the session as `live`, whatever its age, so its project
  counts as taken. The text line gets a seventh column, `person: Alex, contract
  review (since 2026-12-29 14:00)`, in local time; the `--json` record gets the key
  `hold` with `for`, `note` (`""` for none) and `since` (UTC).
- **The status line** shows `⏳` (session), `👤` (person) or `💤` (sleep) and up to 40
  characters of the note.

A session that crashed on hold stays listed until its badge is removed, by the
start gate `session.pruneDays` after its last write. That also ends the hold of a
session that waited that long. Without the start gate's hook, only the command works,
and no prompt ends a hold. A `hold` that cg can't read counts as none.

### Lifecycle

| Step | Command | Effect |
|------|---------|--------|
| Claim | `cg session set-context` | Creates or updates the badge and clears its pause marker and its hold. If the project is paused (`projects/<slug>/resume.md` exists in any worktree of the workspace), the pausing session's badge is deleted: this session is resuming it, and the `cg worktree create <session-slug>` command for the worktree that holds the paused work is printed with the path of each `resume.md` (the command only when the slug taken from that worktree's branch, under the session branch prefix, is one `cg worktree create` accepts; for a branch under the prefix whose slug it doesn't accept, the notice says no command is given; the worktree's directory is always named). A renamed project is found under both names; the notice says so when its folder there still has the old one. |
| Work | `cg session mark-dirty` (PostToolUse hook) | Sets `dirty` on the first file edit. |
| Hold | `cg hold` ([above](#a-session-on-hold-cg-hold)) | Records that the open session waits or was set aside. The next prompt ends it. |
| End | `cg session release` (end-mode wrap) | Deletes the badge. |
| Session closes | `cg session end` (Claude Code `SessionEnd` hook: exit, `/clear`, `/resume`, logout) | Deletes the badge if it is clean and the session did not pause its project. The pausing session's badge also stays when cg can't tell whether the project is still paused. A dirty badge stays, because the worktree may hold unlanded work. A badge that stays loses its hold. |
| Pause | `cg session pause` (pause-mode wrap) | Sets the pause marker (`"paused": true`, `"pausedAt"`) on the badge, which stays, and ends a hold. `cg active` reports the project as paused while `resume.md` exists. |

`resume.md` is looked up in the caller's checkout and in the same workspace
directory of every other worktree of the repository (`git worktree list`). The
pause-mode wrap leaves it in the session worktree on an unlanded branch, so a
session started in the main checkout finds it there. The session-start gate
lists every paused project with the path of its `resume.md`, whatever gate
template the workspace uses, until the session has recorded its area and project
(the [short form](#the-gates-short-form)).

Whatever cg reads for this gives an answer, isn't there, or means that cg couldn't
look everywhere. That is so when:

- git doesn't answer in time (the limit is 5 s for `cg session set-context` and
  `cg active`, and 400 ms for the two hooks, `cg session start-gate` and `cg
  session end`), or git fails;
- a `projects` folder, or a paused project's folder, can't be read;
- `.cg/renames.json` in one of the checkouts can't be used, for example because it
  has a merge conflict: cg may then not know a renamed project's other name;
- the main checkout isn't where git lists it, and the command runs in another
  worktree. That is so in a submodule and after `git init --separate-git-dir`, so
  the message comes each time there;
- git is older than 2.36 and a worktree's path ends in a space or has a line break.
  When such a worktree is deleted, `git worktree prune` ends the message.

What was found elsewhere is used, but cg doesn't take the project for not paused:

- `cg session set-context` warns on stderr and gives the reason. The claim is
  recorded, but no other session's claim is released. Run it again before
  starting work.
- `cg active` warns on stderr; its output and exit code stay the same. A badge
  with the pause marker counts as `paused`.
- The gate adds a notice that a paused project can be missing. Its [short
  form](#the-gates-short-form) doesn't look, and has no notice.
- `cg session end` keeps a badge with the pause marker, without a message.

A workspace outside git has no other worktrees, so none of this applies there. A
worktree whose folder is missing counts as having no pause. When the `resume.md` of
the project asked for can't be read in the caller's own checkout, `cg session
set-context` still fails, and so does `cg active` for a listed badge's project.

A renamed project is one project under both names, for `cg session set-context`,
`cg session end`, `cg active` and the gate; `cg active` and the gate show the
new one. Two names belong together when `.cg/renames.json` in any checkout says
so (where two records differ, the main checkout's counts). They also do when one
is a paused folder that the main checkout doesn't have, and the other is the
name `cg migrate names` would propose for it, unless another folder in any
checkout has that name or would get it too. Nothing is renamed by this: the
folder keeps its old name until its branch lands. An old name in the record
doesn't count where its folder is a project of its own again (in the main
checkout it has a `README.md`, next to the folder with the new name), or where
several old names have the same new one and more than one of them has a folder
in any checkout. As long as the main checkout's record doesn't have the rename,
it doesn't count either when the new name is in use already: a checkout has a
folder with it and that checkout's own record doesn't have the rename, or a
paused project in another folder has it. In these rare states one project can be
listed under both names until its branch lands. Known limit: when a branch has
the rename in its record and also an unrelated project with the new name, cg
takes the two projects for one, because a rename that hasn't landed can look the
same. Two more effects: a session that claims the new name before any folder has
it takes over the paused project's claim, also when a separate project was
meant. And when the renamed project is paused under its new name while the main
checkout still has the old folder, the old name doesn't find that pause. The
record of a checkout that is reached through a link, whose `projects`
is a link, or that isn't where git lists it, isn't read; its project names still
count as in use.

`cg active` never lists the caller's own session (except with `--all`, below).
It lists the pausing session's badge as `paused` while its project has a
`resume.md`, whatever the badge's age. The pausing session is the one whose
badge carries the pause marker. Any other badge for the project is `live`,
including a parallel session that never paused and a session resuming it
before it has deleted `resume.md`. A pause made with a cg release that
predates the marker has no marked badge: its badge counts as `live` until its
window expires. A paused project with no badge, and no live session resuming
it, is listed from its `resume.md`. Otherwise a badge is `live` while the session
is on hold, or while its modification time is within `session.activeWindowMin`, or within
`session.dirtyWindowMin` when `dirty` is true. The windows only matter for
claims that were never released (crash, closed terminal, no wrap). Files older
than `session.pruneDays` are removed by the session gate.

`cg active --all` lists every badge instead: badges without a project, the
caller's own session (`--session-id` has no effect), and badges outside their
window, with the state `stale`. A badge is `paused` or `live` under the rules
above, else `stale`; a badge without a project follows the same window rule.
Paused projects without a badge are listed as without `--all`: only a `live`
or `paused` badge covers its project, so a `stale` badge doesn't hide the
project's paused entry. `--all` can't be combined with `--slugs`, which stays
"live projects only". A badge that is there but can't be read isn't listed; a
warning on stderr names its session. Entries sort by project (badges without one first), then
state, then session ID; the text output keeps its six columns (a session on hold
has a seventh), an empty project or area as an empty field.

Each `cg active --json` record, with or without `--all`, has the keys
`project`, `area`, `dirty`, `mtime` (`2006-01-02 15:04`), `session_id` and
`state`, then `mtime_rfc3339` (the same time in RFC 3339 with the local offset,
`2026-12-03T17:12:42+01:00`, or `Z` when the local zone is UTC) and `worktree`
(the badge's recorded worktree, in the OS's path form, or `""`). A record whose
state file has `repoWorktrees` entries adds `repo_worktrees`, an array of
`{repo, path, branch}` in the OS's path form; the key is left out otherwise. The
record of a session [on hold](#a-session-on-hold-cg-hold) adds `hold`. A
paused entry without a badge has `session_id` and `worktree` `""`.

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
