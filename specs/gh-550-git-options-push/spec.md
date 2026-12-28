# Spec — the push check reads `git <options> push` (#550)

See [analysis.md](analysis.md) and [plan.md](plan.md). Size **M**, one pull request. Written against `main` at `d9f5cbd`.

**A readable option** is one of these, written between `git` and its subcommand:

- `-C <folder>`, in the forms R2 names;
- `--no-pager`, `-P`, `--no-optional-locks`, `--no-advice`;
- `-c <name>=<value>` or `-c <name>`, when the setting is on the list in R4.

## The change

- **R1** WHEN every option between `git` and `push` is readable, THEN the push check judges the push as it judges a
  plain `git push` with the same arguments, in the folder R2 gives: deny, allow or no answer, for a repository declared
  `pr` and for one declared `direct`. WHEN another program runs it (`sudo git -C <folder> push`), it can be denied but
  gets no allow, as a plain push.
- **R2** `-C <folder>` is read as `cd <folder>` is: from the folder the command is in at that point, or from the `-C`
  before it. A folder that isn't there, an empty one, or one that cg wouldn't read after `cd` (with a `..` part, for
  example) isn't readable, nor is one with `$?`, or a relative one from a folder that cg doesn't know. Two things differ
  from `cd`, because git and not the shell reads the folder: `CDPATH` doesn't count, and a name that starts with `-` or
  `+` is an ordinary one. `-C` changes the folder for its own git command only.
- **R3** A push with an option or a `-C` folder that isn't readable gets no answer of its own. It counts as another
  command: a command with it gets no allow, and another push in the command that goes to the default branch is still
  denied, as today. The same goes for a `git add` or `git commit` with such an option: no allow for the command.
- **R4** The settings that `-c` may name, in any letter case: everything under `http.`, `credential.`, `user.`,
  `commit.`, `gpg.`, `advice.` and `color.`, and `core.sshCommand`, `core.askPass`, `core.hooksPath` and `core.pager`. A
  command with a `-c` on its push, `git add` or `git commit` never gets an allow. The push gets the deny of R1.
- **R5** `git add` and `git commit` with readable options other than `-c` may stand beside a push, as they may without
  options. An allow needs all the pushes, `git add` and `git commit` of the command to run in one folder. So `git -C <x>
  add a && git -C <x> commit -m m && git -C <x> push` gets the allow that `cd <x> && git add a && …` gets.
- **R6** cg judges the pushes without an option first, so that the others don't use up its limits (16 branch names and 8
  folders) before them. The folders that `-C` leads a push to, and that are there, share those 8 with the folders of the
  other pushes. A push with `-C` in a further one isn't readable (R3). Neither is one after cg has looked for 1,000 `-C`
  folders in the command, counted from each folder the command may be in.
- **R7** cg reads the push of a command in two ways, and denies the command if either one goes to the default branch.
  The first is today's: the first `git push` without anything between the two words, whatever stands before it. Another
  program may run it, with options and a user `git` of its own (`strace -u git -C git push`, `git submodule foreach …`).
  The second is the first word `git` that has readable options, or none, and then `push`. It skips the options that
  follow a word `git`, with the values of `-C` and `-c`, by how they are written and not by whether a folder is there.
  Each search ends at a `git` that has `add` or `commit` there, and a command that is itself such an `add` or `commit`
  has no push. The first doesn't count WHEN cg can read the whole command, as for an allow, and can tell from the second
  where its pushes go.
- **R8** `docs/cg-subcommands.md` says which options cg reads, what it does with the others, and that `-c` gets no
  allow. "Not covered" no longer names `git -C <folder> push` and `git -c … push`, nor a redirection between `git` and
  `push`, which is now read like one elsewhere in the command. It keeps naming `git` or `push` in quotes. It says that a
  deny goes by the repository and branch the command names: a setting such as `core.sshCommand` can still connect to
  another server.
- **R9** A push gets an allow only in a repository that git finds through a `.git` folder or file. In any other one, a
  bare repository for example, or when cg can't tell, the push gets no answer. Refusals don't change.

Every push that is denied today still is. Only words that are no push to that default branch lose a deny they got by
mistake, and only where the command's first word is `git` with readable options: `git -C <x> add git push`, `git -C git
push`, where the folder `git` is there, or a push that goes elsewhere, such as `git -C <another repository> push origin
git push origin main`.

Not changed: how a push's arguments and the repository's settings are read, the land check, the repo-gate, and that a
command cg can't read in full gets no answer.

**Known limits,** also in the docs:

- `--git-dir`, `--work-tree`, `--namespace`, `--bare`, `--config-env`, every other option, and `-c` with any other
  setting (`push.default`, `remote.…`, `url.…`) get no answer.
- `git -C <folder> push` after a command in the same line that creates the folder gets no answer of its own.

## Acceptance criteria

Each is a Go test in `internal/pushpolicy`, except A9. A1, A2 and A4 fail without the change, which a run on the old code shows.

- **A1** From a clone of a `pr` repository on a feature branch, these are denied: `git -C . push origin main`, `git
  --no-pager push origin main`, `git -c credential.helper=x push origin main`, `git -c HTTP.x=y push origin main`, `sudo
  git -C . push origin main`, `sudo -u git git -C . push origin main`, `make test && git -C . push origin main`, and
  `git -C <a second pr repository, on main> push`. The last one also from a clone of a `direct` repository.
- **A2** These get an allow: `git -C . push origin feat`, `git --no-pager push`, `git -C <repository> -C sub push`, `git
  -C ~/<repository> push`, the chain in R5, and, for a `direct` repository, `git -C <it> push origin main`.
- **A3** These get no answer: `git -c http.x=y push origin feat`, alone and before `&& git push origin feat`, and `git
  push origin feat` after each of `git --git-dir=<x> push origin feat &&`, `git -c core.hooksPath=<x> commit -m m &&`
  and `git --work-tree=<x> add a &&`.
- **A4** With `CDPATH` set, `git -C sub push origin main` is denied for the repository of `./sub`.
- **A5** These get no answer: a push to `main` with each option of the first known limit, with `-C` and a folder that
  has a `..` part, is empty, is `$?` or isn't there, and with `-C/x`. Each of them followed by `; git push origin main`
  is denied.
- **A6** There is no allow for two pushes, or a commit and a push, in different folders. In a repository whose default
  branch is `trunk`, `git push origin trunk` is denied after pushes in 9 folders named with `-C`, and a push to `trunk`
  in the ninth gets no answer. An alias of the default branch is denied after `git -C . push` with 16 other branches.
  The test with very long commands gets one with many `-C` folders, and one with many that aren't there, from many
  folders.
- **A7** These stay denied: `sudo -u git git push origin main`, `sudo -u git -H git push origin main`, `strace -c git
  push origin main`, `strace -u git -C git push origin main`, `sudo git -C git push origin main`, `git -C git push
  origin main` without a folder `git`, and `git -C '' push origin git push origin main`. These get no answer: `git -C
  missing add git push origin main`, `git -C . add git push origin main`, and `git "push" origin main`.
- **A8** The test that compares cg with `git push --dry-run` also runs with `-C <repository>`, from another folder: cg
  allows nothing that git would send to the default branch, and denies everything git sends there. The existing tests
  pass on Linux, macOS and Windows. The one expectation that changes is `git -C . push origin main`, from no answer to a
  deny.
- **A9** The docs say what R8 and R9 name.
- **A10** For a repository declared `pr` and one declared `direct`, with `cd <folder> &&`, with `-C` and from the folder
  itself: a push of `feat` gets no answer in a bare repository, whatever `core.bare` and `core.worktree` say. It gets an
  allow in a linked worktree, also of a bare repository, in a submodule and in a clone with `--separate-git-dir`. In the
  one declared `pr`, a push to `main` is denied as before.
