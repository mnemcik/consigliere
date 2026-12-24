# Plan — #185

One pull request, started once #499 has merged.

1. `internal/worktree`: `AcquireHooksLock`, in a file of its own, on top of the lock code of #499. It takes
   the path from the git folder `Ensure` works in, and the wait as a value of its own, not as a deadline
   on the context, which would also end the `git` calls. It sets no `CG_LOCK_HELD`:
   nothing it covers starts a git hook.
2. `internal/gitx`: export the comparison of a file with a blob id, with an error for a failed read. A way to tell "not set" from "failed" for
   `git config --get`.
3. `internal/githooks`: `Ensure` takes a function that returns the approved scripts and calls it under the lock; R2 to
   R5. `internal/extension` and `cmd`: hand that function over, pass a failed `git` call on.
4. Tests for A1 to A6, each first run against the old code where it has to fail; docs.
5. Tests and lint in a Linux container, `ci.yml` on the branch (its Windows jobs decide), independent review with the security part (hook code),
   then the pull request. The macOS pass is the maintainer side's.
