# Analysis — G602 false positive in `externalDispatch` (#383)

Size **S**. Written against `main` at `b3ab977`.

## Problem

golangci-lint v2.16.0 (gosec 2.30.0) reports on `main`, which v2.15.0 does not:

```text
cmd/external.go:132:17: G602: slice index out of range (gosec)
	if verb := args[verbIdx]; verb == cmdHelp || verb == "completion" ||
```

Reproduced locally with v2.16.0 at `b3ab977`; it is the only finding. The read is in range: `verbIdx` is set only
inside `for i, a := range args`, and the `verbIdx < 0` case returns before the read. gosec 2.30.0 doesn't follow the
index from the loop to the read, so the finding is a false positive. It fails the Lint job of the Renovate update in
https://github.com/mnemcik/consigliere/pull/378, which can carry only Renovate's own commits, so the fix has to land
on `main` first.

## Agreed direction

Decided on https://github.com/mnemcik/consigliere/pull/378#issuecomment-7556628819: restructure the lookup so the
index is visibly in range, keeping the matched word from the loop rather than only its position. No
`//nolint:gosec`. Behaviour unchanged.

## Recommendation

In the loop that finds the first non-flag word, keep the word itself and the slices derived from its position
(`args[i:]` and `args[i+1:]`, taken while `i` is the loop's own index), and a `found` flag for the flags-only case.
The later code uses those values instead of indexing `args` with a stored position, so no index is read outside the
loop. `verbIdx` goes away.

Checked locally on an uncommitted trial: v2.16.0 reports `0 issues`, and the `cmd` dispatch tests pass.

## Alternatives

- **`//nolint:gosec` with a reason:** ruled out by the agreed direction.
- **Keep `verbIdx` and add a `verbIdx >= len(args)` guard:** adds an unreachable branch only to satisfy the linter,
  and still indexes by a stored position; the agreed direction asks for the matched word kept from the loop.

## Impact

One function in `cmd/external.go`; no change to behaviour, output, flags or files written. Existing tests cover the
paths it touches (`cmd/external_dispatch_test.go`, `cmd/extension_requires_test.go`). No platform-specific code.
