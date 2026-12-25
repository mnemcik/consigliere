# Spec: Renovate raises the Go version (#528)

See [analysis.md](analysis.md). Size **S**, one pull request, no plan. Written against `main` at `ad2477a`.

## The change

- **R1** In `renovate.json`, Renovate also reads `go.mod` (manager `gomod`), and only the `toolchain` line is switched on.
  Go modules, the `go` line and action tags stay switched off there. The golangci-lint rule stays as it is.
- **R2** Fix releases and new minor versions of Go come as separate pull requests (`separateMinorPatch`).
- **R3** Both have a title of type `fix`.
- **R4** The descriptions in `renovate.json` say what Renovate now updates and why. CONTRIBUTING.md, where it names the
  `toolchain` line, says that Renovate opens the pull requests that raise it.

Not changed: the Go version itself, Dependabot, the workflows, and cg's code. Renovate merges nothing: its pull requests
need checks, review and a merge like any other.

## Acceptance criteria

- **A1** Renovate's own check of the file (`renovate-config-validator --strict`) finds no error. It already warns about the
  older form of `dependencyDashboard` on `main`; that stays as it is.
- **A2** In a dry run on a copy with an older fix release of 1.26 in the `toolchain` line, Renovate proposes the newest 1.26
  and the newest 1.27 on separate branches, and nothing for the `go` line and the Go modules.
- **A3** After the merge, Renovate's dashboard (#200) lists the `toolchain` line. This is checked and noted on #528.
