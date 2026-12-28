# Spec — which table row a push gets its allow from (with #567)

See [plan.md](plan.md). Size **M**, one pull request. Written against `main` at `5fcb7e2`.

The push check compares a clone's `origin` with the repositories in the area files. This spec says when that comparison
is good enough for an **allow**. A refusal keeps the wider comparison it has today.

**The origin** is the address `git remote get-url origin` prints, so after `url.<base>.insteadOf`.

## The change

- **R1** A push gets an allow only WHEN a table row names the clone's origin (R2 to R4) and that row's policy is the one
  the check found for the repository. This holds for a repository declared `direct` and for a feature branch in one
  declared `pr`. Otherwise the push gets no answer, and the normal permission flow decides. Everything else an allow
  needs today stays.
- **R2** A row names one repository: its first cell that is, as a whole, `owner/repo` or an address (R4). The cell may
  stand in one pair of backticks. In a cell that is one Markdown link, `[text](address)`, the address counts and not the
  text. A cell with other text beside the name names nothing. A row that holds both `direct` and `pr` gives no allow.
- **R3** `owner/repo` names the repository of that name on `github.com`, and only there: an origin over `https` or `ssh`
  with the host `github.com`, the protocol's own port, and exactly the path `owner/repo`.
- **R4** An address names the repository at that address:
  - On `github.com`, in any letter case, also through a name in the setting (R5), `https://[user@]host[:port]/path`,
    `ssh://[user@]host[:port]/path` and `[user@]host:path` name the same repository WHEN port and path are the same. The
    user, the protocol's own port, slashes around the path and one `.git` at its end don't count. `https` and `ssh`
    count as the same.
  - On any other server, `https` and `ssh` addresses are different ones. An address names the repository WHEN host, port
    and path are the same, and for ssh also the user, the letter case of the host and whether the path starts with a
    slash (`ssh://h/x` is `h:/x`, not `h:x`). For `https` the letter case of the host doesn't count. The protocol's own
    port, slashes at the end of the path and one `.git` there don't count for either. For ssh, an address without a user
    and one with a user are different ones.
  - An address with `http://` or `file://`, or an absolute path, names only an origin written in the same way.
  - Any other form names nothing: a relative path, another protocol, or a host or user with a character cg doesn't
    expect there.
- **R5** cg doesn't look up a host, so a name from the user's SSH settings is a host of its own. The setting
  `pushPolicy.githubSshHosts` in the workspace's `.cg.json` lists the names that stand for `github.com`:

  ```json
  "pushPolicy": { "githubSshHosts": ["github-work"] }
  ```

  - WHEN an address over ssh (`ssh://` or `[user@]host:path`), in the origin or in a row, has a listed name as its host
    and names no port or port 22, THEN its host counts as `github.com`. The name has to be written as in the list,
    letter case included. For `https` the setting never counts.
  - Without the setting, or with an empty list, no name stands for `github.com`. A row can still hold an address with
    such a name (R4), which then names only that host.
- **R6** The setting is read from the session's workspace, where the hook also finds the area files, and never from the
  clone the push comes from or from the folder the hook runs in.
- **R7** A value cg can't use never gives an allow and never stops the check. An entry that isn't a text of letters,
  digits, `.`, `_` and `-`, or that starts with `-`, is skipped, and the others count. A value that isn't a list counts
  as an empty one. The rest of `.cg.json` is read as usual, refusals included. When cg writes `.cg.json`, it keeps the
  value as it is, also one it can't use.
- **R8** Refusals don't change: a push to the default branch, and a landing with `direct-to-main`, are denied for every
  origin they are denied for today. `cg push-policy lookup` doesn't change.
- **R9** `docs/cg-subcommands.md` says what a row has to hold for an allow, with an example for another server. Where it
  says that the normal permission question comes otherwise, it shows the setting. The list of settings has it too, with
  what R7 and "Older versions" say.
- **R10** (#567, 1) The case with many missing folders in `TestPushLongCommand` starts from many folders the shell may be
  in, and the test checks that it does.
- **R11** (#567, 2) The check looks for a refusal a second time only WHEN the command has two readings of its push, or
  WHEN its push has an option before the word `push` and more names than the check asks git about. No answer changes.

**Known limit,** also in the docs: where two rows' names overlap (`owner/app` and `owner/app-web`) and their policies
differ, a push in `owner/app` still gets no answer. An origin whose path is one word right after the colon
(`git@forge:app`) gets no answer, and an origin that ends in `.git/` isn't found by a row with `owner/repo`.

**For the release notes:** "If your clones reach GitHub through a name from your SSH settings, add that name to
`pushPolicy.githubSshHosts` in `.cg.json`; until then, their pushes bring the normal permission question."

## Older versions

The setting can be added before the update. Tried with 2.13.0: the push check ignores it and answers as before,
`cg status` and `cg sync` run, and `cg sync --apply` leaves it in the file. But an older cg drops it when it writes the
whole file again: `cg init --force` does (tried), and so do the `cg extension` commands that save `.cg.json` (read in
the code). Then it has to be added again.

## Acceptance criteria

Go tests in `internal/pushpolicy`, except A8 and where it says otherwise. A1 fails without the change.

- **A1** With `owner/repo` declared, an origin on another host, one with a longer path that ends in `owner/repo`, and
  one whose name is only a part of the declared name get no answer: for `direct` with a push to `main`, for `pr` with a
  push of `feat`. From the folder, with `cd <folder> &&` and with `-C <folder>`; also in a submodule.
- **A2** With `owner/repo` declared, these origins get an allow: `git@github.com:owner/repo.git`,
  `ssh://git@github.com/owner/repo`, `ssh://git@github.com:22/owner/repo.git`, `https://github.com/owner/repo.git`,
  `https://user:token@GitHub.com/owner/repo/`. These get no answer: `http://`, `git://`, another port,
  `git@work:owner/repo.git` without the setting, and `github.com` as the user name, a part of the host or a part of the path.
- **A3** A row with an address gives the allow for that server only: a name from the SSH settings, another host, a port,
  an absolute path. The same row with another host, port or path gives none. On a server other than `github.com`, an ssh
  row gives none for another user, for an address without a user where the row has one (and the other way round), for
  the host in another letter case, for the path with and without a slash at its start, or for `https`; an `https` row
  gives none for ssh.
- **A4** Cells: plain, in backticks, a Markdown link and a link whose text names another repository are read as R2 says.
  A cell with other text gives no allow, nor does a row where `owner/repo` stands only in a later cell than another
  repository.
- **A5** For every origin in A1 to A3 where the wider comparison finds `pr`, a push to `main` is denied, and so is
  `cg worktree land --strategy direct-to-main`. The existing land tests pass unchanged.
- **A6** `url.<base>.insteadOf` counts: the address git really uses decides. A fuzz test: reading an address never
  panics, and an address that names a `github.com` repository has that host for Go's `net/url` too.
- **A7** The setting:
  - With `work` listed and `owner/repo` declared, `git@work:owner/repo.git`, `work:owner/repo` and
    `ssh://git@work/owner/repo` get an allow, and so does `https://github.com/owner/repo` in the same workspace. These get
    no answer: `https://work/owner/repo`, `ssh://git@work:2222/owner/repo`, `git@Work:owner/repo.git`,
    `git@work2:owner/repo.git`, and the three with `work` as the host without the setting.
  - A setting in a `.cg.json` in the clone doesn't count (a test in `cmd`).
  - For each of `null`, `"work"`, `5`, `{}`, `[5, "work"]`, `["*"]`, `["-x"]` and `["git@work"]`: no crash, a push to
    `main` in a `pr` repository is denied, and only `[5, "work"]` gives the allow for `work`. `cg init --force` and saving
    after an extension change keep each value (tests in `cmd` and `internal/workspace`).
- **A8** The docs say what R9 names.
- **A9** (#567) The long-command test checks that its command starts from many folders. A push with an option, only one
  reading and no more names than that starts no second round of git processes.
- **A10** The tests pass on Linux, macOS and Windows.
