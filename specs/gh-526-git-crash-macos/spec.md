# Spec — test and build cg with a Go version that has the macOS fix (#526)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `82fcd96`.

## The change

- **R1** `go.mod` gets the line `toolchain go1.26.12`. The line `go 1.26.0` stays. No workflow changes: every `setup-go`
  step already reads `go.mod`.
- **R2** CONTRIBUTING.md names the right Go version. It says "Go 1.25+ … matches `go.mod`", which is already wrong. It
  will say that Go 1.26 or later is needed, that `go.mod` pins the version CI and releases use, and why that must not go
  below 1.26.5.

Not changed: the code of cg, the tests, the race detector, and how a failed git command is treated.

The pull request closes #526 and #485. One follow-up issue: nothing raises the pinned Go version by itself.

## Acceptance criteria

- **A1** In a CI run on the branch, the lint, test and build jobs on Linux, macOS and Windows use Go 1.26.12, as their logs
  show, and pass. For macOS, the owner's rule for macOS runs applies.
- **A2** `go mod tidy` changes nothing after the edit.
- **A3** The pull request gives the numbers of the comparison in the analysis. A single green macOS run proves nothing here,
  because most runs passed before as well.
