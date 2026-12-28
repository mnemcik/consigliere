# Plan — which workspaces the session commands follow

One pull request, in this order. See [spec.md](spec.md).

1. **The record** (R3 to R5): a new package `internal/known` with one function to record a workspace and one to look it up. Entries
   are created whole under another name and then moved into place. The helpers that read a `.git` file without git
   (`commonDirOf`, `gitDirIn`, `samePath` in `cmd/external.go`) are shared with it rather than copied, and
   learn not to follow a `.git` that is a link where X is checked. The helpers for the config folder in `internal/autoupdate`
   and `internal/extension` don't fit: they fall back to a temporary folder. Tests for A4 to A6
   and A10.
2. **The rule** (R1, R9, R10): one function finds W (`CG_WORKSPACE`, else the project folder from the hook or from
   `CG_SESSION_PROJECT`), and one check decides whether X counts, after the checks for W and its worktrees.
   `sessionCommandsRoot` goes by it. `sessionRepoRoot` does so only where X isn't known. No command gets a check of its own.
3. **Where it is recorded** (R2): the gate hook, before it leaves for a message it lets through, and `cg start` right
   before an agent other than Claude Code runs.
4. **The variable** (R9): the hook at session start adds it, before the pull. Tests for A9 run the line in bash.
   One try with a real Claude Code session shows that the variable arrives and names the right session.
5. **The message** (R6, R9): `sessionCommandsRoot` also reports the X it passed over; the gate and the four commands print it.
6. **Tests** (A1 to A3, A7, A8, A10): the tests in `cmd/session_commands_root_test.go` make X known, and each gets a
   counterpart where it isn't. The test setup points cg's config folder at a temporary one.
7. **Docs** (R8), then `make check` and a run on all three platforms in the fork.
