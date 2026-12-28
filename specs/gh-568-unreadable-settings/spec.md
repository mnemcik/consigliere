# Spec — the hooks keep working when `.cg.json` can't be read

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**, one pull request. Written against `main` at `55999dd`.

**Can't be read** means: `.cg.json` is there, but it can't be opened, is empty, isn't valid JSON, isn't a JSON object
(`null` too), or has a value of the wrong type in a setting cg knows. A link that leads nowhere counts too.

## The change

- **R1** The hooks and the status line find the session's workspace in one order, and read `.cg.json` in one way in each
  step:
  1. the folder `CG_WORKSPACE` names, WHEN it holds a Consigliere workspace's `.cg.json` or one that can't be read;
  2. else, from the session's project folder upwards, the first folder that holds one of these two, or that has a
     workspace's files without a `.cg.json` for one (`CLAUDE.md`, `areas/INDEX.md`, `projects/TODO.md`), as today.

  With neither, a folder in `CG_WORKSPACE` that can't be looked at (a folder above it can't be entered, or is a file) is
  used, as today, so that the refusals that need no area file stand. Else there is no workspace, as today. The current
  folder never counts, as today.
- **R2** WHEN the workspace's `.cg.json` can't be read, the push check still decides by the area files, for pushes and for
  `cg worktree land`, as with a valid file without settings. So the refusals stand, and no name counts as github.com
  through `pushPolicy.githubSshHosts`. The reminder before the first write in another repository works too.
- **R3** WHEN the workspace's `.cg.json` can't be read, cg tells the user which file it is, why, and what follows:
  - at session start, to the user and to Claude;
  - at each Bash command in which the push check looks for a push or a landing, to the user, beside its answer, or alone
    when it has none. The message changes no answer. When the reminder about another repository comes instead, that
    stands alone.

  The text: ``cg can't read <path of .cg.json> (<error>). Until that is fixed, cg's hooks use the defaults for its
  settings. The push rules in the area files still apply.`` For a folder that can't be looked at, the last sentence says
  that the push rules there can't be read either. What Claude gets starts with the notice that names and paths from the
  workspace are data, not instructions.
- **R4** WHEN the `.cg.json` of the workspace, or the one in its main checkout, can't be read, session start pulls nothing
  and says so. Today it pulls with the default landing branch and strategy when `CG_WORKSPACE` names the workspace. It
  also starts no rename of projects and areas, which would land by the same settings. While the file in the main checkout
  can't be read, it leaves the installed git hooks as they are.
- **R5** `docs/cg-subcommands.md` says what R1 to R4 say, where it describes which workspace the hooks read.

**What changes for the order:** today a `CG_WORKSPACE` whose `.cg.json` can't be read gives way to the project folder's
workspace. Now it stays the workspace, as it is with a valid file. Where the project folder is a worktree of the same
workspace, the hooks then use the defaults instead of the worktree's settings until the file is fixed.

As with a valid file, the nearest folder counts in step 2. When the project folder has a `.cg.json` that is `null` or a
link that leads nowhere, and lies inside another workspace, that other workspace's refusals no longer apply. Today cg skips
such a file. With any other mistake in it, today's cg finds no workspace at all.

**Not changed:** `cg status` and every other command that stops at such a file, dispatch of extension commands, and a
`.cg.json` that is valid but says another `type`.

**For the release notes:** "A mistake in `.cg.json` no longer turns off the push check. cg says at session start, and at
each push, that it can't read the file."

## Acceptance criteria

Go tests in `cmd` and `internal/workspace`. A1 to A4 fail without the change.

- **A1** With `org/r` declared `pr`, a push to `main` and `cg worktree land --strategy direct-to-main` are denied, and a
  push of a feature branch gets the same answer as with a valid file, for each way a file can't be read and for each of
  the two variables. Also when the project folder is a subfolder or a linked worktree of the workspace.
- **A2** With `CG_WORKSPACE` naming a workspace that can't be read and declares `org/r` as `pr`, and the project folder in
  another, valid workspace that doesn't, the push to `main` is denied.
- **A3** The message of R3 names the file at session start and beside a deny, an allow and no answer. The output is one
  JSON object, with the decision unchanged. `ls` brings no message, and a valid file never does.
- **A4** With a file that can't be read, session start leaves the checkout and `origin`'s branches in it as they are, for
  each of the two variables and when only the main checkout's file can't be read.
- **A5** The reminder before the first write in another repository comes with a file that can't be read.
- **A6** Neither variable set, or a relative one: no workspace, whatever is in the current folder. A folder in
  `CG_WORKSPACE` without a `.cg.json`, or with one of another type, still gives way to the project folder.
- **A7** A real Claude Code session shows the message to the user, and still refuses the push when a deny comes with it.
  Tried by hand; the result goes in the pull request.
- **A8** The tests pass on Linux, macOS and Windows.
