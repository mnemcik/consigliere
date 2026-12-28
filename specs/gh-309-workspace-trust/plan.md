# Plan — which workspaces the session commands follow

One pull request, in this order. See [spec.md](spec.md).

1. **The record** (R3 to R5): a new package `internal/known` with two functions, `Record(root)` and `Is(root)`. Entries
   are created whole under another name and then moved into place. The helpers that read a `.git` file without git
   (`commonDirOf`, `gitDirIn`, `samePath` in `cmd/external.go`) are shared with it rather than copied. Tests for A4 to A6.
2. **The rule** (R1): one check in `sessionCommandsRoot`, after the checks for W and its worktrees. No command gets a
   check of its own.
3. **Where it is recorded** (R2): `cg start` right before the agent runs, and the gate hook before it leaves for a
   message it lets through.
4. **The line** (R6): `sessionCommandsRoot` also reports the X it passed over; the gate and the four commands print it.
5. **Tests** (A1 to A3, A7, A8): the tests in `cmd/session_commands_root_test.go` make X known, and each gets a
   counterpart where it isn't. The test setup points cg's config folder at a temporary one.
6. **Docs** (R8), then `make check` and a run on all three platforms in the fork.
