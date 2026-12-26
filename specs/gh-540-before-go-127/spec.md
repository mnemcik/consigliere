# Spec: two changes before Go 1.27 (#540)

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**, two pull requests. Written against `main` at `e2e7e13`.

## Rules

**The new cg must start (first pull request)**

- **R1** Before the updater replaces cg, it runs the new one once with `version`. The background update and `cg update
  upgrade` both do this. The new cg lies in a temporary folder in the install folder, which is removed afterwards. If
  it can't be removed, the update goes on.
- **R2** The new cg passes if it exits with 0 within 30 seconds. What it prints doesn't matter. The limit also holds
  when the new cg has started another program that keeps running. cg doesn't stop that program, and it doesn't change
  the result: a new cg that exits with 0 passes.
- **R3** If it doesn't pass, the installed cg and `installed.json` stay as they are. `cg update upgrade` fails and
  says that the new version doesn't start on this computer, why (the exit status and the first line of its error
  output, cleaned and shortened), that the installed cg stays, and that the new version may need a newer operating
  system. The background update writes the same to `autoupdate.log`, prints nothing, and tries again at its next
  check.
- **R4** The run neither starts another update nor uses up the "cg updated" notice.
- **R5** `install.sh` does the same check, also with `--force`, before it asks whether to overwrite an installed cg.
  If it fails, the script ends with an error that says so, and a cg that was there before stays. The temporary folder
  is removed however the script ends. R4 holds for every cg that the script runs. There is no time limit here. The
  script already runs `cg version` without one today, and a user can stop it.
- **R6** The README and CONTRIBUTING.md name the oldest supported macOS: macOS 12, and macOS 13 from the first release
  that is built with Go 1.27. `docs/auto-update.md` describes the check, and says that `cg version` must keep exiting
  with 0, because installed versions rely on it.

**JSON errors are cleaned in one place (second pull request)**

- **R7** cg reads JSON through one package. An error from it is one line, with control and invisible characters
  replaced as in the rest of cg's output (`session.Neutralise`). Code that asks for the kind of error still gets it,
  and an error that is already clean is passed on unchanged.
- **R8** Lint fails when other code of cg uses a function of `encoding/json` that reads JSON (`Unmarshal`,
  `NewDecoder`, `Compact`, `Indent`), or uses `encoding/json/v2` or `encoding/json/jsontext`. Tests may.

## Not changed

The Go version (#537), Homebrew installs, how often cg checks for updates, writing JSON, and which JSON cg accepts.

## Acceptance criteria

- **A1** With a release whose cg exits with an error, one that isn't a program, and one that hangs: the installed cg
  is unchanged byte for byte, nothing is left in the install folder, and `cg update upgrade` fails with the message of
  R3. The tests use a shorter time limit. One more hangs after it has started another program; for that one, the
  temporary folder may stay on Windows.
- **A2** With a release whose cg starts, both kinds of update work as before, on Linux, macOS and Windows. That
  includes a cg that exits with 0 while a program it started still runs.
- **A3** The check run as the background update does it: the new cg runs `version` and not a background update, and an
  existing "cg updated" notice is still there.
- **A4** `install.sh` with a cg that doesn't start: it exits with an error, the old cg is unchanged, and nothing is
  left in the install folder. With one that starts, it installs as before.
- **A5** A JSON error whose text has a line break, an escape character and an invisible character comes out as one
  clean line, and `errors.As` still finds the original error. An error that is already clean comes back as the same
  error. The `.cg.json` from the analysis gives one error line in cg built with Go 1.26.12. With Go 1.27.5 this is
  tried by hand and noted on the pull request.
- **A6** Lint fails on each use that R8 names and passes without one. This is tried by hand, for the two packages with
  `GOEXPERIMENT=jsonv2`, without which Go 1.26 doesn't have them.

A1 to A3 and A5 are Go tests that run in CI on Linux, macOS and Windows. A4 is a Go test that runs `install.sh` with a
stand-in for `curl`, on Linux and macOS, because the script doesn't support Windows.
