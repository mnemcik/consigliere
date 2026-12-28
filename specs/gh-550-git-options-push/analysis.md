# Analysis — the push check reads `git <options> push` (#550)

Size **M**, one pull request. Written against `main` at `d9f5cbd`.

## Problem

cg's push check looks for the words `git push` next to each other. With an option between them it says nothing. I ran
the check of `main` on these commands, in a clone of a repository declared `pr`:

| Command | Answer today |
|---|---|
| `git -C . push origin main` | none |
| `git -C <another pr repository, on main> push` | none |
| `git --no-pager push origin main` | none |
| `git -c http.x=y push origin main` | none |
| `git -C . push origin feat` | none (`git push origin feat` gets an allow) |
| `git -C . push; git push origin main` | deny, for the second push |

**Impact.** Agents often write `git -C <folder> push`, because it needs no `cd`. A push to the default branch in that form
is stopped only by Claude Code's permission flow and by branch protection on the server. A push of a feature branch in
that form doesn't get the allow that `cd <folder> && git push` gets.

## What git does with the options

Tried with git 2.54 on macOS, mostly with `git push --dry-run`, in a throwaway repository:

- **`-C <folder>`** changes the folder, and each further one starts from the one before. `-C ""` changes nothing. A folder
  that isn't there stops git before it pushes. `..` goes to the real parent folder, where a shell's `cd ..` may go to
  another one if the path has a link.
- **`-c <name>=<value>`** can send the push elsewhere: `remote.origin.url` adds a second target, `remote.origin.pushurl` and
  `url.….insteadOf` replace it, and `push.default` changes what a plain push does. An alias named `push` has no effect.
- **`--git-dir`** names the repository itself, whatever the folder is.
- **`--no-pager`, `-P`, `--no-optional-locks`, `--no-advice`** don't change where the push goes.
- **Glued or shortened options** (`-C/x`, `-cx=y`, `--no-page`) are errors. git pushes nothing.

## Recommendation

**Read a short list of options, and leave every other one unanswered.** The three questions of the issue:

1. **Which options cg reads:** `-C <folder>`, the four that change nothing for a push, and `-c` with a setting from a short
   list that can't change which repository and branch the command names (sign-in, http, identity, signing, messages). A
   push with any other option gets no answer of its own.
2. **Which folder and settings count:** the folder that `-C` leads to, read by the rules `cd <folder>` already has. A `-c`
   setting outside the list gets no answer, so cg never has to work out its effect. The same goes for `--git-dir` and
   `--work-tree`.
3. **Allow, or only the refusal:** both, by the rule a plain `git push` has. `git -C <folder> push` is then judged as
   `cd <folder> && git push`. The exception is `-c`: it never gets an allow, because such a setting can name a program
   that git runs (`credential.helper`, `core.sshCommand`, `core.hooksPath`) and an allow would let it run unasked.

What decides where a push goes (`judge`) stays as it is. Only the step that finds the push and its folder changes.

## Alternatives

- **Only add the refusal.** A little less code. But the same push would then get an allow after `cd <folder> &&` and none
  with `-C <folder>`, and agents would be asked for the form that is easier to write.
- **Read every `-c` setting, by handing it to the git commands cg asks.** It would answer more commands exactly. But cg
  would run git with settings taken from a command nobody has approved yet, and some settings make git run a program.
- **Refuse every push with an option that cg can't judge.** It would also refuse pushes of feature branches, and it goes
  against the rule of #534: a command cg can't judge gets no answer.
- **Leave it as documented.** Branch protection stays the barrier, but a repository without it has none for this form.

## Related issues

Searched on 2026-12-27: the titles of all open issues and of those closed since 2026-09-28 in `consigliere`,
`cg-extensions`, `cg-extensions-registry` and `claude-marketplace`, and the text of all their issues for "git push", "push
check", "push gate", "push-policy", "pushpolicy", "git -C", "repo-gate" and "GIT_DIR". Other trackers weren't searched.

- **#354** (open), limits of the land check and of the repo-gate. In common: they too read a command to find its folder.
  The repo-gate already follows `git -C`. **Stays its own item**: its open points are about landings and writes, and
  nothing decided here changes them. Its one line about `git push` (a relative `cd`) was settled by #534.
- **#553** (closed), a test of the push check with very long commands that was too slow on Windows. In common: the time the
  hook takes. **Its outcome limits the design**: cg looks at only a few folders named with `-C`, so a long command can't
  make it ask git about hundreds.
- **#534** is the pull request this follows. Its rule stays: cg answers only for a command it can read in full.

No open pull request touches the push check. #367 also changes `docs/cg-subcommands.md`.
