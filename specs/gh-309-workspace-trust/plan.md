# Plan — which workspaces the session commands follow

One pull request, in this order. See [spec.md](spec.md).

1. **The record** (R3 to R5): a new package `internal/known` with the entries of the workspaces and the notes of the sessions. Entries
   are created whole under another name and then moved into place. The helpers that read a `.git` file without git
   (`commonDirOf`, `gitDirIn`, `samePath` in `cmd/external.go`) are shared with it rather than copied, and
   learn not to follow a `.git` that is a link where X is checked. The helpers for the config folder in `internal/autoupdate`
   and `internal/extension` don't fit: they fall back to a temporary folder. Tests for A4 to A6,
   A9 and A10.
2. **The rule** (R1, R9, R10): one function finds W (`CG_WORKSPACE`, else the project folder where a hook has it, else the
   note), and one check decides whether X counts, after the checks for W and its worktrees. `sessionCommandsRoot` and
   `sessionRepoRoot` both go by it. No command gets a check of its own.
3. **Where it is recorded** (R2, R9): the gate hook, before it leaves for a message it lets through, and `cg start` right
   before an agent other than Claude Code runs.
4. **The line** (R6): `sessionCommandsRoot` also reports the X it passed over; the gate and the four commands print it.
5. **Tests** (A1 to A3, A7, A8, A10): the tests in `cmd/session_commands_root_test.go` make X known, and each gets a
   counterpart where it isn't. The test setup points cg's config folder at a temporary one.
6. **Docs** (R8), then `make check` and a run on all three platforms in the fork.
