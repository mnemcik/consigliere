# Plan — #501

One pull request, in this order. [spec.md](spec.md) has the behaviour.

1. **The lock** (`internal/worktree/landlock.go`): one function that takes the workspace's lock for a landing. It uses the
   parts that `LockWorkspace` uses (wait or try once, the mark, the warning), with the landing's own texts and limits,
   and finds the git folder the way the landing does (L2, L4–L6, L8).
2. **`local`** (`landLocal` in `internal/worktree/land.go`): take it before `acquireLandLock` (L1). The rename's
   `CommitLander.landLocal` doesn't change.
3. **`direct-to-main`** (`confirmPushed`): its caller says whether the lock has to be taken around
   `syncLandingCheckout`. A landing says yes, a rename no (L3, L4, L7).
4. **Tests** A1–A9. They stop a command at a fixed point (the first write, a `post-merge` hook), as those of #499 do, not
   by timing.
5. **Docs** (L9). The wrap skill is a template, so `go generate ./cmd` runs after that edit.

**Risks:** two locks taken in different orders, covered by L1 and A6. A rename that waits for its own lock, covered by L7
and A6. Windows, where the lock works differently: the tests run in CI on the pushed branch before the pull request opens.
