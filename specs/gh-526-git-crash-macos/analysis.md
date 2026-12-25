# Analysis — "git crashes" on GitHub's macOS machines (#526)

Size **S**: one line in `go.mod` and one in CONTRIBUTING.md. Written against `main` at `82fcd96`.

## Cause

**git doesn't crash. The test program does, in the moment before it becomes git.**

To start a program, Go first makes a copy of its own process, and the copy then turns into git. In Go 1.26.0 to 1.26.4
on macOS, a program built with the race detector (`-race`, which our tests always use) can crash or hang in that copy.
Go then reports the crash under the name of the program it wanted to start: `git …: signal: segmentation fault`.

This is a known fault in Go, issue 79804 in the golang/go repository. Go 1.26.5 and Go 1.27 fix it. Our CI uses exactly
Go 1.26.0, because `go.mod` says `go 1.26.0` and `setup-go` installs what it finds there.

### Evidence

**On a Mac, without cg.** A small program built with `-race` only started another program, over and
over, up to four at a time. Nearly all starts were of `/usr/bin/true`, a program that does nothing; the rest were of
`git version`.

| Built with | Starts | Crashes | Hangs |
|---|---|---|---|
| Go 1.26.0 | 71,779, and one run that hung before it could print its count | 2 | 1 |
| Go 1.26.12 | 113,736 | 0 | 0 |

Both crashes were starts of `/usr/bin/true`, reported as `signal: segmentation fault`. macOS's crash reports say
`crashed on child side of fork pre-exec`, with `__tsan::TraceSwitchPartImpl` called from `syscall.rawSyscall` and
`syscall.forkAndExecInChild`. These are the functions that Go's fix names. The process that hung was in
`TraceSwitchPartImpl` too, called from `forkAndExecInChild`.

**In our CI.** From 2026-11-25 to 2026-12-25, 37 macOS jobs failed. I searched the logs of all of them, and of 91 that
passed: those in runs that failed, were cancelled or were repeated. I didn't look at jobs in runs that passed at the
first attempt. Eight of the 37 show this fault, in three forms. Go's issue describes the first and the last; the second
is a check inside `TraceSwitchPart`, the same part of the race detector:

| What the log shows | Jobs |
|---|---|
| `signal: segmentation fault` for a git command | [1](https://github.com/mnemcik/consigliere/actions/runs/51801834708/job/160146584285), [2](https://github.com/mnemcik/consigliere/actions/runs/51798017444/job/160134631133), [3](https://github.com/mnemcik/consigliere/actions/runs/51684147126/job/159768286410), named in #509 |
| The race detector stops itself (`CHECK failed: tsan_rtl.cpp:94`), and git "ends" with status 66 or its test fails | [the one in #485](https://github.com/mnemcik/consigliere/actions/runs/51572537675), [2](https://github.com/mnemcik/consigliere/actions/runs/51456736557/job/159011558086) |
| Go waits in `syscall.forkExec` for 9 minutes, until the time limit | [1](https://github.com/mnemcik/consigliere/actions/runs/48846213913/job/150199197447), [2](https://github.com/mnemcik/consigliere/actions/runs/51458339364/job/159017003456), [3](https://github.com/mnemcik/consigliere/actions/runs/47214454315/job/144640144375) |

**What it isn't.** All 128 jobs I looked at had the same git, 2.56.1, and 56 of them ran on the same machine image as the
three segmentation faults without one. So neither a new git nor a new image explains it.

**What is not proven:** the CI logs hold no crash reports, so for those jobs the match rests on the symptoms and the Go
version. I didn't reproduce it on GitHub's machines.

## Recommendation

**Pin the Go version that builds and tests cg:** add `toolchain go1.26.12` to `go.mod`, the newest Go 1.26.
`setup-go` uses that line when it is there. Tried in a copy: `go mod tidy` keeps it and changes nothing else, and cg
builds.

- **No check gets weaker.** Nothing is retried or ignored, and the race detector stays on. A real crash of git still
  fails the test.
- **It also covers local runs.** With Go's default settings, an older Go downloads 1.26.12 by itself for this repository.
- **Releases are built with 1.26.12 too,** since the release job reads the same file. They then include Go's fixes since
  1.26.0. For users of cg this is the only effect.
- The lowest Go version that cg's code needs stays 1.26.0.

## Alternatives

- **Raise the `go` line to 1.26.12.** The same effect in CI, but it says that cg's code needs that version, which isn't
  true.
- **Set the version only in `ci.yml`.** Local runs of the tests would still crash, and the version would be in two places.
- **Go 1.27.** It has the fix as well, but a new minor version can change behaviour. That is its own decision.
- **Run git again after a crash.** Hides the cause, doesn't help with the hangs, and could hide a real crash.
- **No race detector on macOS.** Real data races there would go unnoticed.

## What stays open

- Nothing raises the pinned version by itself. `go.mod` has said 1.26.0 while Go released twelve fixes for it. Proposed
  as one follow-up issue.
- The macOS job can still fail for other reasons, such as a missing runner or the tests in #475 and #518.

## Related issues

Searched: the titles of all open issues and of those closed in the last 90 days in consigliere; the text of all its
issues for crashes, flaky tests, macOS runners, the race detector and the Go version. In cg-extensions,
cg-extensions-registry and claude-marketplace: the titles of issues updated in the last 90 days for the same words. None
of those three has Go code of its own to pin.

| Issue | In common | What happens to it |
|---|---|---|
| [#485](https://github.com/mnemcik/consigliere/issues/485) (open) | The race detector's crash, and the hang moved there from #185 | The same fault. Solved here and closed with this change |
| [#509](https://github.com/mnemcik/consigliere/issues/509) (closed) | Names the first of the three crashes. Its own cause, slow tests, was a different one | Stays closed |
| [#185](https://github.com/mnemcik/consigliere/issues/185) (closed) | Its hang on macOS was moved to #485 | Stays closed. The race it fixed was a real one, seen on Windows too |
| [#475](https://github.com/mnemcik/consigliere/issues/475), [#518](https://github.com/mnemcik/consigliere/issues/518) (open) | Tests that fail now and then on a busy machine | Stay open. Their cause is time limits |
