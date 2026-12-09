# Spec — `externalDispatch` without the G602 false positive (#383)

Implements the agreed direction on
https://github.com/mnemcik/consigliere/pull/378#issuecomment-7556628819 (see [analysis.md](analysis.md)). Size
**S**: this spec only, plan: none. Written against `main` at `b3ab977`.

## The change

In `cmd/external.go`, `externalDispatch`, and nowhere else:

- **C1** The loop over `args` that finds the verb (the first argument that is empty or doesn't start with `-`) keeps,
  when it matches, the word itself, the arguments from it on (`args[i:]`) and the arguments after it (`args[i+1:]`),
  plus whether it matched. `verbIdx` is removed.
- **C2** The code after the loop uses those values: the flags-only case returns `nil, nil` when nothing matched; the
  help / completion check compares the kept word; `rootCmd.Find` and `typedWords` take the arguments from the verb
  on; `rest` is the arguments after it. No index into `args` with a stored position remains.
- **C3** A short comment names the kept values. No `//nolint` directive is added anywhere.

Not changed: everything else in `externalDispatch` and the rest of the repository, including the golangci-lint
version pinned in `.github/workflows/ci.yml` (that is #378's change).

## Acceptance criteria

- **A1 — no G602.** golangci-lint v2.16.0 run over the repository at the PR's head reports no issues. Shown in the PR
  description (command and output).
- **A2 — no suppression.** The PR's diff adds no `nolint` directive. Shown with `git diff origin/main...<head> | grep
  -c nolint` (0) in the PR description.
- **A3 — CI's own lint passes.** The PR's `Lint` job (v2.15.0, as pinned on `main`) passes.
- **A4 — behaviour unchanged.** The existing tests pass on Linux, macOS and Windows in CI (`Test (…)` checks); no
  test is changed or removed.
- **A5 — scope.** The diff touches only `cmd/external.go` and `specs/gh-383-g602/`. Shown with `git diff --stat
  origin/main...<head>` in the PR description.
- **A6 — #378 unblocked.** After the PR merges and Renovate rebases
  https://github.com/mnemcik/consigliere/pull/378, its Lint job passes. Checked after the merge; not a merge
  condition of this PR.
