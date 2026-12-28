# Spec — which workspaces the session commands follow

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**, one pull request. Written against `main` at `e7bd323`.

W is the workspace `CG_WORKSPACE` names. X is another Consigliere workspace around the current folder: not W, and not a
checkout of W's repository. A workspace is **known** when a session was started in it on this machine (R2).

This changes S38c of `specs/gh-259-extension-commands/spec.md`; its other rules stay.

## The change

- **R1** WHEN `CG_WORKSPACE` names W and the current folder is in X THEN the session commands use X only if X is known.
  Otherwise they use W, as they do in a folder outside any workspace. That holds for everything that goes by the session
  commands root: the gate, `set-context`, `pause`, `release`, `cg active`, `end`, `mark-dirty` and the status line. From
  an X that isn't known they read no badge and no paused project, and they write nothing there.
- **R2** cg records a workspace as known in two places, and nowhere else:
  1. `cg start`, and bare `cg` when it starts a session: the workspace it starts the session in, right before the agent
     starts.
  2. The gate hook, at every message, also one the gate lets through: the workspace around the session's project folder
     (`CLAUDE_PROJECT_DIR`), found as the hooks find it since #568. It is recorded before the gate looks for its
     workspace, so the first message already goes by it.

  A folder the agent only changed into is never recorded. One that the user moved the session to with Claude Code's `/cd`
  can be, because its own hooks then name it as the project folder.
- **R3** What is recorded is the workspace's place: its repository's shared git folder and the path from the top of the
  checkout to the workspace. So all worktrees of a repository are one entry. A linked worktree is taken for one only when
  the repository's git folder names it back. Outside git, or when that can't be confirmed, the folder itself is recorded.
  Paths are compared with links resolved. No git command runs for this.
- **R4** The entries are files in `known-workspaces/` in cg's config folder (`$XDG_CONFIG_HOME/consigliere`, else
  `~/.config/consigliere`), one per workspace, readable by the user only. cg writes one only when it is missing. With no
  home folder nothing is recorded and nothing is known: a shared temporary folder is never used.
- **R5** WHEN the entries can't be read, or one is damaged THEN what it would have said isn't known. WHEN an entry can't
  be written, `cg start` prints a warning and starts the session, and the gate goes on without a word.
- **R6** WHEN R1 keeps W because X isn't known, cg says so in one line that names X and W, and says that a session started
  in X once (`cg start`) makes cg use X:
  - the gate, in its text, in the short form too, and it asks the agent to leave that step to the user
  - `set-context`, `pause`, `release` and `cg active`, on stderr

  `end`, `mark-dirty` and the status line say nothing. The paths are neutralised, as everywhere.
- **R7** Without `CG_WORKSPACE`, or with one that is ignored, nothing changes. Nor does it for W, for W's worktrees, for
  the worktree record and for extension commands.
- **R8** The docs say it: "Session badge file" and "`cg start` and bare `cg`" in `docs/cg-subcommands.md`. The sentence
  on the accepted trade-off goes. S38c and Q11 in the spec of #259 get a pointer to this spec.

## Acceptance criteria

- **A1** With `CG_WORKSPACE` naming W, in a clone with a `.cg.json`, a badge of the session and a paused project: the
  gate shows neither the project nor its path, `cg active` lists W's sessions, `set-context` and `pause` write W's badge,
  and no file in the clone changes. (R1)
- **A2** The same after `cg start` in the clone, and after one message of a session whose project folder it is: all of
  them use X, as today. The existing tests of S38c pass with X known. (R1, R2)
- **A3** Messages and session commands of a session whose project folder is W, run in X, leave X unknown. (R2)
- **A4** A linked worktree of a known X counts, also for a workspace below the top of its repository. A clone whose `.git`
  file points into the git folder of a known X doesn't, nor does a workspace folder without its own `.git` that lies
  inside a known X. (R3)
- **A5** With no home folder, an unreadable or damaged entry, or a file where the folder should be: X isn't known, no
  command fails, and `cg start` starts its session. (R4, R5)
- **A6** Two sessions recorded at the same time are both known afterwards. (R4)
- **A7** The line of R6 comes in the gate's long and short form and on stderr, never for W, W's worktrees or a known X,
  and `cg active --json` stays valid JSON on stdout. (R6)
- **A8** Without `CG_WORKSPACE`, all session commands behave as before. (R7)
- **A9** The tests pass on Linux, macOS and Windows, and no test writes to the developer's own config folder.
