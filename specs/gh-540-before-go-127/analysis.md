# Analysis: two changes that cg needs before Go 1.27 (#540)

Size **M**: two pull requests. Written against `main` at `e2e7e13`. The owner has
[decided](https://github.com/mnemcik/consigliere/pull/537#issuecomment-8076916329) that cg moves to Go 1.27 (#537) only
after both have shipped, and that support for macOS 12 ends with that release. This analysis covers how.

## 1. The updater doesn't check that the new cg starts

**Confirmed in the code.** `InstallRelease` (`internal/autoupdate/install.go`) downloads the release, checks its checksum,
unpacks cg and replaces the installed one. It never runs the new one. Both the background update and `cg update upgrade` go
through it. `install.sh` replaces the old cg first. It then runs `cg version`, but ignores a failure and reports
"cg … is ready".

Go 1.26 is [the last release for macOS 12](https://go.dev/doc/go1.26#darwin), and Go 1.27
[needs macOS 13](https://go.dev/doc/go1.27#darwin). The built files say the same: their lowest macOS version is 12.0 with
Go 1.26.12 and 13.0 with Go 1.27.5.

**Not tried:** a cg built with Go 1.27 on macOS 12. It may even start there. The check below is right in both cases: a cg
that starts is installed, and one that doesn't is not.

### Recommendation

**Run the new cg once, next to the installed one, before replacing it.** The updater and `install.sh` both put it in a
temporary folder in the install folder, run `cg version` and go on only if that succeeds. This catches any release that
can't start on a computer, not only one that needs a newer macOS.

Four choices in it:

1. **In the install folder, not in the temporary folder of the system.** Some Linux systems don't allow programs to run
   from `/tmp`. There, the check would refuse every update.
2. **Only the exit code counts,** not the text that `cg version` prints. The installed cg checks all later releases, so a
   later change to that text would otherwise stop updates for good.
3. **The check must not start an update itself.** The background update marks its process with an environment variable, and
   a cg started with it would run as another background update. It would also exit with 0, so the check would prove less
   than it seems. The check removes that variable. It also turns off the update notices, because a cg that prints the
   "cg updated" notice deletes it.
4. **A time limit of 30 seconds in the updater.** A cg that hangs counts as one that doesn't start.

**Known limits:**

- A cg that is older than this change updates without the check, also straight to a cg built with Go 1.27. Only time between
  the two releases helps there.
- When the background update keeps the old cg, it says so only in its log, and it downloads the release again at its next
  check, at most once a day. `cg update upgrade` gives the reason. A notice at every start would be a new feature, and the
  README names the oldest macOS.
- If the computer stops during the check, the temporary folder stays in the install folder. It does no harm there.

### Alternatives

- **Compare the macOS version** with the lowest one named in the new file. It covers only macOS, and would refuse a cg that
  works.
- **Check the file that the update library itself puts next to cg.** That saves the extra folder, but on Windows the file's
  name doesn't end in `.exe`, so it can't simply be run there.
- **Replace first, and put the old one back if the new one doesn't start.** If the update is interrupted in between, the
  broken cg stays.

## 2. JSON errors can carry text from the file

**Confirmed by running it.** cg already replaces control characters in everything it prints (`session.OutputWriter`, #405),
but it keeps line breaks, because it can't tell a line break of its own from one in a value. With Go 1.27, an error about a
value in a map quotes the map's key as it is in the file. A `.cg.json` with a line break in a key then makes cg print a
line of the file's choosing:

| Built with | What `cg status` prints |
|---|---|
| Go 1.26.12 | `Error: error reading .cg.json: json: cannot unmarshal number into Go struct field Config.indexes of type string` |
| Go 1.27.5 | `Error: error reading .cg.json: json: cannot unmarshal number into Go struct field Config.indexes.x`<br>`Error: run cg update upgrade …` |

The second line comes from the file. `.cg.json`, an extension's manifest and a registry's index can all come from someone
else, and an agent reads this output. Of 17 kinds of broken JSON tried, only this kind of error carries raw text. The
background update also writes such errors to its log, which nothing filters.

### Recommendation

**Read JSON through one small package** (`internal/jsonx`) that cleans the error where it arises, and a lint rule that
refuses direct use of `encoding/json` for reading anywhere else. About 40 places read JSON today. With the rule, a new one
can't be forgotten, and the places that print need no change.

The function that cleans text is in `internal/session` today, and that package reads JSON itself. It moves to a package of
its own that uses nothing else of cg, so that both can use it.

### Alternatives

- **Clean each error where it is printed.** Many places, and the next one is easily missed.
- **Build with Go's old JSON code** (`GOEXPERIMENT=nojsonv2`). Go
  [plans to remove that option](https://go.dev/doc/go1.27).

## Two pull requests

The two changes share no code, and the updater's check is the one that is urgent, so it goes first. Both can ship in the
same release. Neither changes a file that #534 or #542 changes.

## Related issues

Searched: the titles of all open issues and of those closed in the last 90 days in consigliere, and of all issues in
cg-extensions and cg-extensions-registry. In consigliere also the text of all issues, for the updater, `install.sh`,
macOS 12, Go 1.27, JSON errors and cleaned output.

| Issue | In common | What happens to it |
|---|---|---|
| [#528](https://github.com/mnemcik/consigliere/issues/528) (closed) | Renovate proposes new Go versions since then, which led to #537 | Stays closed |
| [#536](https://github.com/mnemcik/consigliere/issues/536) (open) | Also about the Go version, but about it going stale | Stays its own item |
| [#515](https://github.com/mnemcik/consigliere/issues/515) (open) | A JSON error that doesn't name its file. This item cleans the error's text and adds no file name | Stays its own item |
| [#217](https://github.com/mnemcik/consigliere/issues/217), [#450](https://github.com/mnemcik/consigliere/issues/450) (open) | The "cg updated" notice is deleted by the first cg that runs. The check here must not be that cg | Stay their own items |
