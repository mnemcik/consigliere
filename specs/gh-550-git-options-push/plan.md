# Plan — the push check reads `git <options> push` (#550)

One pull request, `feat:`. The change is in `internal/pushpolicy/push.go`, `internal/gitx/gitx.go`, the tests and `docs/cg-subcommands.md`.

1. **Read the options.** One function takes the words of a command and finds its `git` (R7). It returns the subcommand,
   its arguments, the `-C` words, whether there was a `-c`, and whether every option was readable (R4). A second one
   leads from a folder through the `-C` words (R2). It uses the functions that read `cd` (`shellsDiffer`,
   `existingFolder`), so the two can't drift apart.
2. **Use it in both readers of a command**, `planPush` for the allow and `placePushes` for the deny, instead of their
   own look at the word after `git` (R1, R3, R5, R6). Where a command may run in several folders, a push counts for each
   one that its `-C` leads on from. For R5 the hook's own folder is compared in its clean form, unless it has a `..`
   part.
3. **Widen `pushRe`**, which only decides whether a command is read at all: `git`, a blank or a `>`, then anything, and
   later `push` right after a blank. A `push` in quotes still doesn't match. A command it now also matches (`git commit
   -m "a push"`) is read, has no push and gets no answer, as before.
4. **Ask git how it finds the repository** (R9), at the one place where a push gets an allow. A function in
   `internal/gitx` compares the folder git found with the one that the nearest `.git` leads to, which works with every
   version of git.
5. **Tests** for A1 to A8 and A10, the changed expectation included. **Docs** (R8, R9).
6. **Compare the old and the new check** on a list of generated commands: no push loses its deny, and a command without
   an option before the subcommand gets the same answer, unless it has a redirection between `git` and `push`, or a
   `push` in quotes and another one after it, or loses an allow by R9.
7. CI on Linux, macOS and Windows on the branch, then the own review, then the pull request.
