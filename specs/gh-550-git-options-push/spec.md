# Spec — the push check reads `git <options> push` (#550)

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**, one pull request. Written against `main` at `d9f5cbd`.

**A readable option** is one of these, written between `git` and its subcommand:

- `-C <folder>`, in the forms R2 names;
- `--no-pager`, `-P`, `--no-optional-locks`, `--no-advice`;
- `-c <name>=<value>` or `-c <name>`, when the setting is on the list in R4.

## The change

- **R1** WHEN every option between `git` and `push` is readable, THEN the push check judges the push as it judges a plain
  `git push` with the same arguments, in the folder R2 gives: deny, allow or no answer, for a repository declared `pr` and
  for one declared `direct`. WHEN another program runs it (`sudo git -C <folder> push`), it can be denied but gets no
  allow, as a plain push.
- **R2** `-C <folder>` is read as `cd <folder>` is: from the folder the command is in at that point, or from the `-C` before
  it. A folder that isn't there, an empty one, or one that cg wouldn't read after `cd` (with a `..` part, for example)
  isn't readable. Two things differ from `cd`, because git and not the shell reads the folder: `CDPATH` doesn't count, and
  a name that starts with `-` or `+` is an ordinary one. `-C` changes the folder for its own git command only.
- **R3** A push with an option that isn't readable gets no answer of its own. It counts as another command: a command with
  it gets no allow, and another push in the command that goes to the default branch is still denied, as today.
- **R4** The settings that `-c` may name, in any letter case: everything under `http.`, `credential.`, `user.`, `commit.`,
  `gpg.`, `advice.` and `color.`, and `core.sshCommand`, `core.askPass`, `core.hooksPath` and `core.pager`. A command with
  such a push never gets an allow. The push gets the deny of R1.
- **R5** `git add` and `git commit` with readable options other than `-c` may stand beside a push, as they may without
  options. An allow needs all the pushes, `git add` and `git commit` of the command to run in one folder. So
  `git -C <x> add a && git -C <x> commit -m m && git -C <x> push` gets the allow that `cd <x> && git add a && …` gets.
- **R6** cg looks at no more than 8 different folders named with `-C` in one command. A push in a further one isn't
  readable (R3).
- **R7** `docs/cg-subcommands.md` says which options cg reads, what it does with the others, and that `-c` gets no allow.
  "Not covered" no longer names `git -C <folder> push` and `git -c … push`, nor a redirection between `git` and `push`,
  which is now read like one elsewhere in the command.

Every push that is denied today still is. Only words that are no push of the current folder lose a deny they got by
mistake: `git -C <x> add git push`, or `git -C git push`, where `git` is the folder.

Not changed: how a push's arguments and the repository's settings are read, the land check, the repo-gate, and that a
command cg can't read in full gets no answer.

**Known limits,** also in the docs:

- `--git-dir`, `--work-tree`, `--namespace`, `--bare`, `--config-env` and `-c` with any other setting (`push.default`,
  `remote.…`, `url.…`) get no answer.
- `git -C <folder> push` after a command in the same line that creates the folder gets no answer.

## Acceptance criteria

Each is a Go test in `internal/pushpolicy`, except A8. A1 to A4 fail without the change, which a run on the old code shows.

- **A1** From a clone of a `pr` repository on a feature branch, these are denied: `git -C . push origin main`,
  `git --no-pager push origin main`, `git -c credential.helper=x push origin main`, `git -c HTTP.x=y push origin main`,
  `sudo git -C . push origin main`, `make test && git -C . push origin main`, and
  `git -C <a second pr repository, on main> push`. The last one also from a clone of a `direct` repository.
- **A2** These get an allow: `git -C . push origin feat`, `git --no-pager push`, `git -C <repository> -C sub push`,
  `git -C ~/<repository> push`, the chain in R5, and, for a `direct` repository, `git -C <it> push origin main`.
- **A3** `git -c http.x=y push origin feat` gets no answer, alone and beside a push that would get an allow.
- **A4** With `CDPATH` set, `git -C sub push origin main` is denied for the repository of `./sub`.
- **A5** These get no answer: a push to `main` with each option of the first known limit, with `-C` and a folder that has a
  `..` part, is empty or isn't there, and with `-C/x`. Each of them followed by `; git push origin main` is denied.
- **A6** There is no allow for two pushes, or a commit and a push, in different folders. With more than 8 folders named
  with `-C`, a push to `main` in a later one gets no answer, and a plain `git push origin main` after them is denied.
- **A7** The test that compares cg with `git push --dry-run` also runs with `-C <repository>`, from another folder: cg
  allows nothing that git would send to the default branch, and denies everything git sends there. The existing tests pass
  on Linux, macOS and Windows. The one expectation that changes is `git -C . push origin main`, from no answer to a deny.
- **A8** The docs say what R7 names.
