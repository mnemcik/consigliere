# Plan — the push check reads `git <options> push` (#550)

One pull request, `feat:`. The change is in `internal/pushpolicy/push.go`, its tests and `docs/cg-subcommands.md`.

1. **Read the options.** One function takes the words after `git` and the folder the command is in. It returns the
   subcommand, its arguments, the folder, whether there was a `-c`, and whether every option was readable (R2, R4). The
   folder goes through the functions that read `cd` (`shellsDiffer`, `existingFolder`), so the two can't drift apart.
2. **Use it in both readers of a command**, `planPush` for the allow and `placePushes` for the deny, instead of their own
   look at the word after `git` (R1, R3, R5, R6).
3. **Widen `pushRe`**, which only decides whether a command is read at all: `git`, then anything, then the word `push`.
   A command it now also matches (`git commit -m "a push"`) is read, has no push and gets no answer, as before.
4. **Tests** for A1 to A7, the changed expectation included. **Docs** (R7).
5. **Compare the old and the new check** on a list of generated commands: no push loses its deny, and a command without
   an option before the subcommand gets the same answer, unless it has a redirection between `git` and `push`.
6. CI on Linux, macOS and Windows on the branch, then the own review, then the pull request.
