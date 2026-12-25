# Analysis: nothing raises the Go version that cg is built with (#528)

Size **S**: one rule in `renovate.json` and one sentence in CONTRIBUTING.md. Written against `main` at `ad2477a`.

## Cause

Since #526, the line `toolchain go1.26.12` in `go.mod` sets the Go version for CI, releases and local runs. No bot that
runs here looks at it:

- **Dependabot** updates the Go modules and the actions. It doesn't follow Go's releases. It changed the `go` line once, in
  [#97](https://github.com/mnemcik/consigliere/pull/97), because a module needed a newer Go.
- **Renovate** could, but `renovate.json` switches on only its `github-actions` manager, and in it only golangci-lint.

## Recommendation

**Let Renovate raise the `toolchain` line.** It already runs here for the golangci-lint version, and its `gomod` manager
[knows this line](https://docs.renovatebot.com/modules/manager/gomod/). Everything else that manager finds stays switched
off, so Go modules stay with Dependabot. Renovate also leaves the line `go 1.26.0` alone: it is the lowest version that cg
and its modules need.

Three choices in it:

1. **Fix releases and new minor versions come as separate pull requests** (`separateMinorPatch`). Without this, Renovate
   proposes only the newest version. That is 1.27.5 today, and a 1.26.13 would never be proposed. The trial below shows it.
2. **A new minor version (now 1.27) gets a pull request too.** Go
   [supports a version until two newer ones are out](https://go.dev/doc/devel/release#policy). Once 1.28 is out, 1.26 gets
   no more fix releases, so a rule for fix releases alone would go silent just when the version is out of date. The pull
   request shows whether CI passes, and whether to merge it stays a decision of its own.
   [Decided on the issue](https://github.com/mnemcik/consigliere/issues/528#issuecomment-8071605481).
3. **The commits are `fix:`,** as in #530, because releases are built with this version. Merging one makes a new patch
   release of cg due. With `ci:` or `chore:`, Go's fix would wait for the next release that happens for another reason.

### Trial

Renovate 45.53.0, `--platform=local --dry-run=lookup`, on a copy of the repository with the version set back to 1.26.11:

| Setting | What Renovate proposes for the `toolchain` line |
|---|---|
| With `separateMinorPatch` | 1.26.12 and 1.27.5, on two branches |
| Without it | only 1.27.5 |
| With it, and the version as it is now (1.26.12) | 1.27.5 |

In all three, the `go` line and every Go module were reported as `disabled`. The trial had no GitHub token, so it didn't
look up golangci-lint; its rule doesn't change.

**Not tried:** a real pull request by Renovate. That can only happen after the merge.

## Alternatives

- **List a new minor version only on Renovate's dashboard (#200)** and open pull requests for fix releases alone. Fewer
  pull requests, but nobody is told, and after the end of support this issue would be back.
- **A scheduled workflow of our own** that compares `go.mod` with Go's list of releases. More to maintain for what
  Renovate already does.
- **Let CI take the newest 1.26 by itself.** The version would change without a pull request, so a new failure could hit
  every pull request at once, as golangci-lint did before it was pinned.

## Related issues

Searched: the titles of all open issues and of those closed in the last 90 days, and the text of all issues for the Go
version, `go.mod`, toolchain, setup-go, Renovate, Dependabot and golangci-lint, in consigliere, cg-extensions and
cg-extensions-registry. Neither of the last two has a `go.mod`, so there is nothing to raise there.

| Issue | In common | What happens to it |
|---|---|---|
| [#526](https://github.com/mnemcik/consigliere/issues/526) (closed) | Set the version to 1.26.12 once; this item is its follow-up | Stays closed |
| [#383](https://github.com/mnemcik/consigliere/issues/383) (closed) | A Renovate update failed CI and needed a change of ours. A new Go version can do the same | Stays closed. The way out is the same: our change goes in a pull request of its own first |
| [#200](https://github.com/mnemcik/consigliere/issues/200) (open) | Renovate's dashboard | Stays open. Renovate will list the Go version there |
