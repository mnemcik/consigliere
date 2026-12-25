# Analysis — cg names the landing branch in full (#454)

Size **S**: one pull request, a shared way to name and read the landing branch, and its callers. Written against `main`
at `8fb4613`.

## Problem

`cg worktree create`, `list` and `land` call the landing branch `origin/<branch>`. git looks a short name up in a fixed
order, and a tag comes before a remote-tracking branch. In a repository with a tag called `origin/main`, these commands
therefore read the tag's commit and take it for the landing branch.

I checked git's behaviour in a scratch repository (git 2.54), and which names cg passes by reading the code:

| Where | Name today | With a tag of that name |
|---|---|---|
| `create`: start of a new branch | `origin/<branch>` | git refuses, because the name fits two refs |
| `create`: check for unlanded commits | `origin/<branch>` | the tag's commit is used |
| `list`: number of commits ahead | `origin/<branch>` | counted from the tag |
| `land`: rebase, check after the push, update of the main checkout | `origin/<branch>` | the tag's commit is used |
| the update of the main checkout at session start | `origin/<branch>` | the tag's commit is used |
| `cg share`: start of the branch it publishes to | `origin/<branch>` | the tag's commit is used |
| every fetch of the landing branch | `<branch>` | a tag `<branch>` on origin is fetched instead, and the branch stays as old as it was |
| `land`: the push | `<branch>` | git refuses the push, because the name fits two refs |

`cg worktree remove` already asks origin for exactly that branch (#448), and so do the parts of cg that land renames
(`internal/worktree/landcommit.go`, `redo.go`), except for their fetch.

## Recommendation

**One place that names the landing branch, always by its full ref name**, and every command uses it: `refs/heads/<branch>`
at origin and under the local strategy, `refs/remotes/origin/<branch>` for this clone's copy. Messages keep the short
`origin/<branch>`, since people read those.

The same change makes the neighbouring reads as strict, so that all commands answer "which branch is this" and "has it
landed" in one way:

- a branch's name is read from git by its full ref name, exactly as git prints it;
- what has landed is judged by the history the commits themselves record;
- every alias of the landing branch counts as the landing branch.

A full name alone isn't quite enough: when no such ref exists, git still tries a tag of that whole name. So cg first
checks that the ref itself is there.

## Alternative

**Change `origin/` to `refs/remotes/origin/` at each place.** That is a smaller change, but it leaves about ten places
that each have to get it right, and the next new one can bring the short name back. The fetch and the push would stay as
they are.

## Related issues

Searched: the titles of all open issues, and of those closed in the last 90 days, in consigliere, cg-extensions and
cg-extensions-registry, and the text of all issues there for the landing branch, ref names, tags and the check for landed
work.

| Issue | In common | What happens to it |
|---|---|---|
| [#434](https://github.com/mnemcik/consigliere/issues/434) (closed) | Its first pull request, #448, brought the exact check to `cg worktree remove` | Its behaviour stays. The other commands now do the same |
| [#447](https://github.com/mnemcik/consigliere/issues/447) (open) | Also about what `remove` takes for landed, for commits on a detached HEAD | Stays open. It is about which commits are checked, not about which branch they are compared with |
| [#512](https://github.com/mnemcik/consigliere/issues/512) (open) | Also about which landing branch a landing uses, after a wait | Stays open. The full name is made from the setting, whenever that is read |
| [#459](https://github.com/mnemcik/consigliere/issues/459), [#461](https://github.com/mnemcik/consigliere/issues/461) (open) | The same commands, in the wrong folder or repository | Stay open. Nothing here changes which repository is used |
| [#463](https://github.com/mnemcik/consigliere/issues/463) (open) | How a refused push is reported | Stays open. One reason for a refusal goes away |
| [#395](https://github.com/mnemcik/consigliere/issues/395) (open) | Values from `.cg.json` that end up in branch names | Stays open. It is about checking the prefixes when the file is loaded |
