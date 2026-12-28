# Spec — which workspaces the session commands follow

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**, one pull request. Written against `main` at `e7bd323`.

- **W**, the session's own workspace: the one `CG_WORKSPACE` names, else the one in the session's note (R9).
- **X**: another Consigliere workspace around the current folder. A checkout of W's repository is never X (R10).
- **Known:** a session was started in the workspace on this machine (R2).

This changes S38c of `specs/gh-259-extension-commands/spec.md`; its other rules stay.

## The change

- **R1** WHEN the session has a W and the current folder is in X THEN the session commands use X only if X is known.
  Otherwise they use W, as they do in a folder outside any workspace. That holds for everything that goes by the session
  commands root: the gate, `set-context`, `pause`, `release`, `cg active`, `end`, `mark-dirty` and the status line. From
  an X that isn't known they read no badge and no paused project, and they write nothing there.
- **R2** cg records a workspace as known in two places, and nowhere else:
  1. The gate hook, at every message, also one the gate lets through: the workspace around the session's project folder.
     That is `workspace.Locate` on an absolute `CLAUDE_PROJECT_DIR`, whatever `CG_WORKSPACE` says. One whose `.cg.json`
     can't be read isn't recorded. It happens before the gate looks for W and X, so the first message goes by it.
  2. `cg start`, and bare `cg` when it starts a session, for an agent other than Claude Code: right before the agent
     starts. For Claude Code (the program in `session.agent` is `claude`) they record nothing, because the user can still
     decline to trust the folder. The gate does it after that.

  A worktree that `cg start` or the project folder names records its whole repository's workspace (R3).
  A folder the agent only changed into is never recorded. After Claude Code's `/cd`, which only the user can run, the
  project folder the hook gets decides, whichever it is.
- **R3** What is recorded is the workspace's place: its repository's shared git folder and the path from the top of the
  checkout to the workspace. So all worktrees of a repository are one entry. A linked worktree is taken for one only when
  the repository's git folder names it back. A `.git` that is a link isn't followed. Outside git, or when that can't be
  confirmed, the folder itself is recorded. The top of the checkout is the nearest folder, from the workspace upwards, that
  has a `.git` of any kind.
  Paths are compared with links resolved. No git command runs for this.
- **R4** The entries are files in `known-workspaces/` in cg's config folder (`$XDG_CONFIG_HOME/consigliere`, else
  `~/.config/consigliere`), one per workspace, readable by the user only. Each holds the path in plain text, and cg compares
  that path as it compares worktrees today (`samePath`), not the file's name. cg writes one only when it is missing. To
  forget a workspace, the user deletes its file. With no home folder, or a relative `XDG_CONFIG_HOME`, there is no config
  folder: nothing is recorded and nothing is known. A temporary folder or one below the current folder is never used.
- **R5** WHEN the entries can't be read, or one is damaged THEN what it would have said isn't known. WHEN an entry can't
  be written, `cg start` and bare `cg` print a warning and start the session, and the gate goes on without a word.
- **R6** WHEN R1 keeps W because X isn't known, cg says so in a short message. It names X and W, and says: if X is the
  user's own workspace, a session started in it once makes cg use it; if it came from somebody else, leave it, because
  starting one runs what its files name. The message comes from:
  - the gate, in its text, in the short form too, and it asks the agent to leave that step to the user
  - `set-context`, `pause`, `release` and `cg active`, on stderr

  `end`, `mark-dirty` and the status line say nothing. The paths are neutralised, as everywhere.
- **R7** Nothing changes in W and its worktrees, in a known X, for extension commands, and for a session without a W,
  apart from the message of R9. In an X that isn't known, a session whose W comes from its note also keeps its worktree
  record in W's file.
- **R8** The docs say it: "Session badge file" and "`cg start` and bare `cg`" in `docs/cg-subcommands.md`. The sentence
  on the accepted trade-off goes. S38c and Q11 in the spec of #259 get a pointer to this spec.

- **R9** A session started with plain `claude` has no `CG_WORKSPACE`. So the gate hook, which gets the session ID and the
  project folder, writes a note: this session ID belongs to this workspace. The notes are in `session-workspaces/` next
  to the entries of R4, one file per session, under the same rules. The session commands and hooks find it by their
  session ID. A note is removed once its session hasn't sent a message for 30 days. When the note is missing:
  - The gate and the status line get the project folder themselves, and use its workspace as W.
  - WHEN the note can't be written THEN the gate says so, and that commands run in another workspace follow that one.
  - WHEN a command has a session ID but finds no W, or can't read the note, and the workspace around the current folder
    isn't known THEN it uses that workspace, as today, and says so on stderr, with the reason. `end` and `mark-dirty` do
    the same without a message.
  - A command without a session ID (a person in a terminal) behaves as today and says nothing.
- **R10** All checkouts of one repository are the same workspace, from the first message and without a start in each: a
  session started in the main checkout that works in a linked worktree, and the other way round. The repository's git
  folder decides that, by its own list of worktrees, never what the checkout says about itself.

## Acceptance criteria

- **A1** With `CG_WORKSPACE` naming W, in a clone with a `.cg.json`, a badge of the session and a paused project: the
  gate shows neither the project nor its path, `cg active` lists W's sessions, `set-context` and `pause` write W's badge,
  and no file in the clone changes. (R1)
- **A2** The same after one message of a session whose project folder is X, also when `CG_WORKSPACE` names W there, and
  after `cg start` in X with another agent: all of them use X, as today. `cg start` in X with `claude` alone doesn't make
  X known. The existing tests of S38c pass with X known. (R1, R2)
- **A3** Messages and session commands of a session whose project folder is W, run in X, leave X unknown. (R2)
- **A4** A linked worktree of a known X counts, also for a workspace below the top of its repository. A clone whose `.git`
  file points into the git folder of a known X doesn't, nor does one whose `.git` is a link to that folder (on
  Windows also a junction), nor a workspace folder without its own `.git` that lies inside a known X. (R3)
- **A5** With no home folder, a relative `XDG_CONFIG_HOME` with planted entries below the current folder, an unreadable or damaged entry, or a file where the folder should be: X isn't known, no
  command fails, and `cg start` starts its session. (R4, R5)
- **A6** Two sessions recorded at the same time are both known afterwards. (R4)
- **A7** The line of R6 comes in the gate's long and short form and on stderr, never for W, W's worktrees or a known X,
  and `cg active --json` stays valid JSON on stdout. (R6)
- **A8** Without `CG_WORKSPACE`: a session whose gate ran in W keeps W in an unknown X, for every command of A1. One
  without a note behaves as before and, with a session ID, says so. (R7, R9)
- **A9** With a config folder that can't be written, or a damaged note, no command fails, and the messages of R9 come. (R9)
- **A10** A session started in the main checkout and working in a new linked worktree, and the reverse, uses W without a
  message, with `CG_WORKSPACE` and with a note. An unpacked folder whose `.git` is a link to W's git folder, or a file
  that names one of W's worktrees, never counts as known, and its state is never read. (R3, R10)
- **A11** The tests pass on Linux, macOS and Windows, and no test writes to the developer's own config folder.
