# Plan — #499

One pull request, in this order. [spec.md](spec.md) has the behaviour.

1. **The lock** (`internal/worktree/landlock.go`): one function for the workspace's lock. It tells "busy", "no
   repository" and "can't be taken" apart, tries once or waits, finds the git folder without the caller's git variables,
   and sets the mark, for the landing's lock too, and puts back its earlier state at the release, because a rename holds
   both locks for a while (C2–C4, C7). The rename takes its lock through it and keeps its own git settings.
2. **The commands** (`cmd/`): one helper around it. The extension commands that write call it and then read the config;
   `cg init`, `cg sync --apply` and `cg migrate --apply` call it before their read (C1, C5).
3. **The pull** (`cmd/session.go`): one try around `session.PullLatest` (C6).
4. **Tests** A1–A8. A1–A3 stop the command at a fixed point (the fetch, the failing write), not by timing.
5. **Docs** (C9).

**Risks:** a command that waits for itself, covered by C7 and A8. Windows, where the lock works differently: the tests
run in CI on the pushed branch before the pull request opens.
