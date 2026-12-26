# Analysis — pauses that are still missed without a word (#506)

Size **M**, not S as triaged: the cases have one cause, and the fix for it also corrects how cg reads git's list of
worktrees. Written against `main` at `d97943b`. Every case was reproduced there with git 2.54 on macOS, in throwaway
workspaces.

## Problem

A pause is a `resume.md` in the paused session's worktree. Since #502 the lookup says when it couldn't look everywhere.
The issue and its three comments name five cases where it still finds nothing and says nothing:

| | Case | Today |
|---|---|---|
| 1 | The record of renames (`.cg/renames.json`) can't be used: a merge conflict in it, or no permission. The paused worktree still has the project's old name | `cg active` shows the pausing session as `live`, `cg session set-context` prints no notice, `cg session end` deletes the pausing session's badge |
| 2 | The main checkout isn't where git lists it (`git init --separate-git-dir`, a submodule), and the pause is there | No command run from another worktree says anything |
| 3 | A worktree whose path ends in a space or has a line break, in a folder that cg can't look into | The same |
| 4 | The caller's own `projects` folder can be entered but not listed, and the pause there is under a renamed project's old name | `cg active` warns, but shows the session as `live`. `set-context` prints nothing, and `cg session end` deletes the badge |
| 5 | A worktree whose path has a line that reads like git's `prunable` | No command says anything |

Case 1 is the one that can happen in ordinary use: a merge conflict in one file is enough. The others need an unusual
setup. The paused work itself stays on disk in all of them.

## Cause

The lookup depends on four things: git's list of worktrees, where the main checkout is, each checkout's `projects`
folder, and each checkout's record of renames. #502 made a failure of git, and an unreadable folder in *another*
worktree, count. The rest is still dropped:

- An unusable record is read as an empty one (case 1).
- cg knows that the main checkout isn't where git lists it (`NoWorkspace`), but only `cg migrate names` uses that (case 2).
- The error of the caller's own folder is kept apart, and only the list of all paused projects gives it (case 4).
- Cases 3 and 5 start one step earlier. cg reads git's list line by line, but a path can have line breaks in it, so
  cg can take a part of a path for something git says about the worktree. In case 5 the list even looks valid, with
  two worktrees that don't exist. No check in the lookup can notice that.

The review of this analysis found one more input of the same kind: a project folder in another worktree that can't be
entered. When its name was never renamed on record, cg doesn't connect it with the name it would propose, and asked for
that name it says "not paused".

## Recommendation

**One rule: whatever the lookup reads gives an answer, isn't there, or makes the result incomplete.** All five cases
follow from it, and the commands already know what to do with an incomplete result (#502), so none of them changes.

**And read git's list exactly.** `git worktree list --porcelain -z` ends each field with a NUL, so a path can't be
confused with anything. git has it since 2.36 (April 2022). With it cg looks into these worktrees like into any other:
in cases 3 and 5 it finds the pause, or names the folder it can't read. An older git falls back to the list by line, and
there an unclear path always makes the result incomplete.

A trial of this, not committed, gives the right result in the five cases above. With the sixth input added it reported
that one too, only for the project it concerns. It didn't have the check that tells the kinds of main checkout apart. In `internal/session` and `cmd`, the tests that failed are those that expect today's result for such
paths, and one whose test workspace has no `.cg.json`. The tests of `internal/gitx`, `internal/namecheck`,
`internal/rename` and `internal/githooks` pass. `internal/worktree` wasn't run, nor was the part of `cmd` that has
nothing to do with sessions or renames.

## Alternatives

- **A correction per case**, as the triage assumed. Cases 3 and 5 would then count every unclear path as "couldn't
  look". That is smaller, but a deleted worktree with such a path would warn on every prompt until git drops its
  entry (three months by default), and the variant of case 5 that looks valid stays silent.
- **Exact paths only for this lookup**, with a second function next to today's. Nothing else changes, but cg would then
  read the same list in two ways, and the other commands keep acting on cut paths.
- **Find the main checkout in case 2** instead of saying that it can't be found. For a submodule git's settings name it.
  With `--separate-git-dir` nothing does. It would help landing too, so it belongs to #459, which is about this setup.
- **Say it whenever the main checkout has no workspace where git lists it.** One check less, but then a main checkout on a
  branch without the workspace, and with git before 2.49 some bare repositories, would show the notice on every prompt
  although nothing was missed. A notice that is usually wrong gets ignored.

## Consequences

- **A record that can't be used shows in every session** until it is repaired: `cg active` and `set-context` warn, and
  the gate adds its notice. That is intended.
- **In the setups of case 2, the notice comes each time** from another worktree than the main checkout. cg can't look
  there, and a pause there is possible.
- **`cg migrate names` now looks into worktrees with such paths** instead of reporting that it can't. `--apply` still
  refuses when a worktree's path has a line break.
- **The other commands that read the list get the whole path** where they got a cut one: `cg worktree` with its `land`,
  the rename and the git hooks. This repairs something: in a workspace whose folder name ends in a space,
  `cg worktree land` fails today with "its directory is missing". With the trial it lands, and `cg worktree remove`
  cleans up. With a line break in the name, `cg worktree create` refuses, and that stays. For ordinary paths the output
  of create, list, land and remove was the same before and after.

## Related issues

Searched: the titles of all open issues, and of those closed since 26 September 2026, in `mnemcik/consigliere`,
`mnemcik/cg-extensions`, `mnemcik/cg-extensions-registry` and `mnemcik/claude-marketplace`; the text of all issues in the
first two ("renames.json", "prunable", "separate-git-dir", "paused project", "worktree list", "git folder",
"resume.md"); and the files of the open pull requests in `mnemcik/consigliere`. Not searched: the text of the issues in
the other two repositories.

| Issue | In common | What happens to it |
|---|---|---|
| #502 (closed) | Made the lookup say when it is incomplete | Its results stay. Two of them change: an unclear path counts also when git calls the worktree prunable, and the caller's own folder counts for every question |
| #433 (closed) | Made a renamed project one project under both names, by the record of renames | Its rules stay, also that a record behind a link gives no names |
| #459 | The same setup as case 2: landing fails there | Stays its own item. Finding the main checkout belongs there. Once cg can, case 2 needs no message |
| #437 | Its points on `cg migrate names` read the same list | Stays its own item |
| #382 | Which worktree the resume notice points to | Stays its own item. The notice doesn't change here |
| #513 | The time limits of the same lookup | Stays its own item |
| #475 (pull request 477) | A test of the same lookup | Stays its own item. This change adds a file to the workspace that test sets up, so whichever comes second is updated |
| #366, #343 (pull request 367, on hold) | Use the same lookup in `set-context` | Stay their own items. No conflict in behaviour |
| #461 | Which repository the `cg worktree` commands ask for the list | Stays its own item |
| mnemcik/cg-extensions#126 | The overview drops the warnings of `cg active` | Stays its own item. The new reasons reach it the same way |

Pull request 534 changes `internal/gitx/gitx.go` too, in other functions.
