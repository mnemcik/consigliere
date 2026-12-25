# Plan — #502

Size **M**, one pull request: `fix: say when paused projects couldn't be looked up`, `Fixes #502`.

1. **The lookup** (`internal/session/lifecycle.go`, `aliases.go`): one constructor takes the workspace and the limit and
   returns the lookup with its outcome. `Checkouts` goes away; its callers take the lookup. `CheckoutsWithin` keeps its
   signature for `cg migrate names` and the rename at session start. The check for `.git` (R3), the reasons (R9) and the
   three answers (R1) are here.
2. **The callers** (`end.go`, `active.go`, `gate.go`, `names.go`): each handles *unknown* as R5–R8 say.
3. **The commands:** `cmd/session.go` only in `runSessionSetContext` and its help, away from the lines #499's open work
   changes; `cmd/active.go`.
4. **Tests.** A failing git is a damaged `.git` in a temporary repository, which works on every platform; a slow one is a
   lowered limit. `resumeLookupTimeout` keeps its name, because #477's test sets it.
5. **Docs,** then A9 by hand with the slowed git.

If #477 merges first, the branch is updated from `main`.
