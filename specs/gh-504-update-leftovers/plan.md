# Plan: leftovers with links when extensions are updated (#504)

One pull request.

1. A new file `internal/extension/dropped.go` with the one decision about a file that is no longer needed (R1, R3, R5).
   `planSkills`, `KeepOthersFiles` and the notes, templates and hooks of `OrphanLedger` use it in place of their own checks.
2. `SettleRenames` keeps the old name's record when both names have an entry (R2).
3. `planSkills` plans one file for the paths that linked target folders give it (R4).
4. `cg extension update` and `remove` print the new notices.
5. Tests for AC1 to AC4, and the documentation.
