# Plan: two changes before Go 1.27 (#540)

1. **First pull request: the new cg must start (R1 to R6).** The check in `InstallRelease`, `install.sh`, the documents, Go
   tests, and two new cases in `scripts/e2e-autoupdate.sh`. On Linux, starting a file just written can fail for a moment
   ("text file busy"); the check tries again then. The end-to-end script runs by hand, not in CI.
2. **Second pull request: JSON errors (R7 and R8).** First the cleaning function moves out of `internal/session`, which
   keeps a function that calls it. Then the package `internal/jsonx`, the switch of every place that reads JSON, and the lint
   rule (`forbidigo`, and `depguard` for the two packages). It closes #540.

Each goes through CI on all three platforms before it is opened. #537 can follow once both have shipped in a release.
When the first release built with Go 1.27 has a number, a small documentation change names it. The author of the first
pull request notes that in a comment on #537 when it is opened.
