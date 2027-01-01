# Binary Auto-Update

How the `cg` **binary** keeps itself current — manual `cg update` commands, a
detached background freshness check, and a warn-only gate for major (breaking)
releases.

> **Status:** shipped. Manual `cg update check` / `upgrade`, the background
> worker, and the major-version gate are all in place.

## Two kinds of "update" — don't confuse them

| Concern | Command | What it changes | Owner |
|---|---|---|---|
| Replace the `cg` **binary** with a newer release | `cg update` | the executable on `$PATH` | this subsystem |
| Reconcile a workspace's **content** with the framework | `cg sync` | `CLAUDE.md` sections, framework notes and framework `.claude/` files in the workspace | [workspace sync](workspace-sync.md) |

They are independent. `cg update` swaps the binary; `cg sync` reconciles the
files in a workspace. The verbs are kept disjoint on purpose. After the binary was
updated, each workspace's content follows at its next session start
([the automatic update](workspace-sync.md#the-automatic-update)). `CONSIGLIERE_AUTO_UPDATE=0`
doesn't stop that; `CONSIGLIERE_NO_AUTO_SYNC=1` does.

## Commands

| Command | What it does |
|---|---|
| `cg update check` | Report the current vs latest released version and whether an upgrade is available. Read-only. |
| `cg update upgrade` | Download, verify, and install the latest release in place (explicit consent — installs majors too). |
| `cg update snooze --major` | Silence the pending major-release notice for 7 days. |
| `cg update ignore --major` | Permanently dismiss the pending major (re-arms only when a *newer* major appears). |

Discovery uses the **anonymous** GitHub Releases API — no `gh` and no token,
because the repo is public (mirroring `install.sh`). Development builds (`dev`,
a dirty `git describe`) skip update behavior entirely.

## How the upgrade works

1. Resolve the latest release tag from `api.github.com`.
2. Download the platform archive (`consigliere_<version>_<os>_<arch>.tar.gz`, or
   `.zip` on Windows) and `checksums.txt` from the release.
3. Verify the archive's SHA-256 against `checksums.txt` — the same artifact
   `install.sh` trusts.
4. Extract the `cg` binary and check that it starts on this computer (below).
5. Atomically replace the running executable via
   [`minio/selfupdate`](https://github.com/minio/selfupdate), which rolls back
   on any failure. A botched download never leaves a broken binary.

### The new cg must start

Before it replaces anything, cg runs the new binary once as `cg version`, from a
temporary folder beside the installed one. If that doesn't exit with 0 within 30
seconds, the installed cg stays. The new release may need a newer operating
system, for example.

- `cg update upgrade` fails and says why.
- The background worker writes the same to `autoupdate.log`, prints nothing, and
  tries again at its next check, so it downloads the release again then.
- `install.sh` does the same check, without the time limit, before it asks
  whether to overwrite an installed cg.

**`cg version` must keep exiting with 0 in every release,** without needing a
workspace, a terminal or a network: installed versions rely on it to accept an
update. What it prints isn't checked, and neither is a program it started that
still runs. For that run, the check removes `CONSIGLIERE_AUTO_UPDATE_WORKER`, so
the new cg doesn't take itself for the background worker, and sets
`CONSIGLIERE_AUTO_UPDATE=0` and `CONSIGLIERE_NO_UPDATE_NOTICE=1`, so it starts no
update and doesn't use up the "updated" notice.

A folder `.cg-update-…` can stay beside cg when cg is killed during the check, or
on Windows while a program that the new cg started still runs. It is safe to
delete.

A cg from before this check existed updates without it.

### Externally-managed installs are never self-replaced

If `cg` was **not** installed by `install.sh`, it will not overwrite itself —
doing so would corrupt a package manager's bookkeeping. Provenance is decided by:

1. the running executable's path is under a Homebrew prefix
   (`/opt/homebrew`, `/usr/local`, `/home/linuxbrew/.linuxbrew` — covering both
   `Cellar/` and `Caskroom/`) → **Homebrew**, or
2. `installed.json`'s `method` field is `"install.sh"` → **self-managed**, else
3. anything else → **unknown** (e.g. `go install`, a manual copy).

Only `install.sh`-managed binaries self-replace. Homebrew installs are pointed
at `brew upgrade --cask cg`; unknown installs at the `install.sh` one-liner.

## Background check

On each meaningful `cg` run, a **detached** background worker is spawned (its own
session, stdio closed) and the foreground command returns immediately. The worker:

- runs at most once per **24h** (a debounce stamp), guarded by a pidfile lock
  with PID-liveness + stale-takeover so two workers never race;
- for `install.sh`-managed installs, **auto-installs minor/patch** releases and
  writes a marker, so cg says `✅ cg updated to vX` (below);
- for a **major** release, writes a warn-only marker instead of installing (see
  below);
- never installs for Homebrew/unknown installs;
- swallows every error to `autoupdate.log` — it must never block or break the
  user's actual command.

The background check is skipped for the `version`, `help`, and `update` commands,
for development builds, and when opted out.

### Where the "updated" notice shows

In two places, once in each, whichever comes first:

- **From a command:** on stderr of the next `cg` command, also one that Claude or a
  script runs.
- **In a Claude Code session:** at the start of the next session in a workspace,
  from the SessionStart hook (`cg session pull-latest`). Claude is told too, with
  the address of the release notes, and doesn't raise it by itself.

cg's hooks, the status line and shell completion (pressing Tab) don't use the
command's notice up: nobody sees what they write to stderr. The notice shows only in the version it names, so it is
gone after a later update by hand.

A headless run (`claude -p`) in a workspace uses up the session's notice, and cg
can't tell that nobody is watching. Set `CONSIGLIERE_NO_UPDATE_NOTICE=1` for such a
run to keep the notice for the next session.

## Major-version gate

Breaking (major) releases are never auto-installed. When the worker sees one it
records `major-available.json`, and every subsequent `cg` run prints a persistent,
warn-only two-line notice (after the command's own output) pointing at the
changelog. Resolve it with:

- `cg update upgrade` — install it now (explicit consent), or
- `cg update snooze --major` — silence for 7 days, or
- `cg update ignore --major` — dismiss permanently (re-arms on a newer major).

The marker auto-clears once the installed version reaches or passes the flagged
major (whether via upgrade or a later release).

## Opt-outs

| Mechanism | Effect |
|---|---|
| `--no-auto-update` (flag) | Skip the background check for this run. |
| `CONSIGLIERE_AUTO_UPDATE=0` | Disable the background worker entirely. |
| `CONSIGLIERE_NO_UPDATE_NOTICE=1` | Silence the updated + major notices. An update stays unshown until a run without it. |

### Advanced overrides (forks / testing)

| Variable | Default | Purpose |
|---|---|---|
| `CONSIGLIERE_AUTO_UPDATE_REPO` | `mnemcik/consigliere` | Target `owner/repo` for releases. |
| `CONSIGLIERE_GITHUB_API_BASE` | `https://api.github.com` | REST API base (GitHub Enterprise / tests). |
| `CONSIGLIERE_GITHUB_DOWNLOAD_BASE` | `https://github.com` | Release-asset host (tests). |

## State files

All under `${XDG_CONFIG_HOME:-$HOME/.config}/consigliere/`:

| File | Written by | Purpose |
|---|---|---|
| `installed.json` | `install.sh`; refreshed after a self-update | Install method, version, tag, path. The provenance signal for self-replace. |
| `last-update-check` | worker | Unix-millis debounce stamp (24h window). |
| `autoupdate.lock` | worker | Pidfile guarding against concurrent workers. |
| `updated.json` | worker | The last background update. It stays until the next one replaces it. |
| `updated-shown-command`, `updated-shown-session` | the next command; session start | Copies of the `updated.json` that each place showed last, so it shows an update once. |
| `major-available.json` | worker | Pending major-release marker (+ optional `snoozeUntil`). |
| `major-ignored.json` | `cg update ignore --major` | Major versions permanently dismissed. |
| `autoupdate.log` | worker | Append-only best-effort error log for background failures. |
