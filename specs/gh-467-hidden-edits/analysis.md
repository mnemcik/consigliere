# Analysis — `cg worktree remove` deletes edits git was told not to report (#467)

Size **S**, as triaged. Written against `main` at `abbe365`. Probes: git 2.54 on macOS, in throwaway repositories.

## Problem

`git update-index --skip-worktree` or `--assume-unchanged` marks a tracked file, and `git status` then says nothing
about edits in it. cg asks `git status`, so for it such a worktree is clean. Confirmed: a worktree with an edited file
of each kind has an empty `git status --porcelain --ignored`, and git's own `worktree remove`, which cg runs after its
checks, deletes both edits without a word.

**It also happens without marking anything by hand.** With git's setting `core.ignoreStat=true`, meant for slow disks,
git marks every file it checks out as `assume-unchanged`. In a new worktree under that setting, an edit to any tracked
file goes unreported, and the removal deletes it.

The documentation of `cg worktree remove` says that an unforced success shows that the worktree was landed and clean.
For these files that isn't true.

What isn't affected:

- **Files a sparse checkout leaves out.** They carry the same mark but aren't on disk. When such a file is on disk after
  all, git drops the mark in a sparse checkout and reports its edits.
- **cg's other checks for a clean checkout** (`cg worktree land`, the pull at session start). They run before a
  fast-forward or a rebase, and git itself refuses either when it would overwrite an edit in a marked file. Probed with
  both marks: git refused and the edit stayed.

## Recommendation

**One function answers "which marked files have edits", and every place that needs it asks that function.** It lists
the marked files that are on disk, puts only their entries, without the marks, into a temporary index of its own, and
lets git compare them with the disk. So line endings, filters, file modes and links are judged as git judges any other
file. The worktree's index and marks aren't touched. Probed: it finds a changed content, a changed mode, a file
replaced by a link or a folder, and names with quotes; it finds nothing in marked files without edits, also when
`core.ignoreStat` marked all of them.

It is used by:

1. **`cg worktree remove`, unforced, with and without `--check-ignored`:** such an edit is an uncommitted change. The
   removal refuses (exit 2), names the files and says how to make git report them again.
2. **`cg worktree ignored`:** a `note:` on stderr names the files and says that the removal refuses. It already does
   this for a locked worktree and for submodules, and `/wrap` keeps a worktree for which any note is printed.

`--force` overrides it, as it does for every other uncommitted change.

## Alternatives

- **Refuse for every marked file on disk, edited or not.** This is what `/wrap` does since #465, by hand, and is the
  smallest change. But under `core.ignoreStat` it refuses every worktree, and elsewhere it refuses worktrees that would
  lose nothing. The way out would often be `--force`, which skips the other checks too.
- **Clear the marks and ask `git status`.** It changes the user's worktree, also when the removal then refuses.
- **Copy the whole index and clear the marks in the copy.** It works too, but copies more, and brings along git's
  split-index and monitor settings and the timing rules by which git trusts an index.
- **List the files in `cg worktree ignored` as `undecided`.** Then `--discard` could let them go. But they are tracked
  files with uncommitted changes, not ignored ones, and `/wrap` would ask about them as if they were.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-25, and the text of all issues (the names of
both marks, "sparse checkout", "worktree remove"), in `mnemcik/consigliere`, `mnemcik/cg-extensions`,
`mnemcik/cg-extensions-registry` and `mnemcik/claude-marketplace`. Only the first has any in common with this item.

| Issue | In common | What happens to it |
|---|---|---|
| #434 (closed) | Built `--check-ignored`, `ignored` and the wrap's own check for marked files (#465) | Its outcome stays. The wrap's check stays too: it also covers worktrees cg doesn't manage |
| #447 | The other way an unforced removal loses work: commits on a detached HEAD | Own item: it is about commits, with a different check |
| #461 | Same commands: `GIT_DIR` decides which repository they act on | Own item. The new check always looks at the folder that is about to be deleted, whatever `GIT_DIR` says |
| #358 | Mechanical steps that agents do and code should | Own item. After this one, the wrap's check for marked files is needed only for worktrees cg doesn't manage |

## Limits found in review

- **An edit saved in the last moment is still lost.** cg looks for uncommitted changes again right before git removes
  the worktree. git's own look after that leaves out marked files and, under `status.showUntrackedFiles=no`, new ones.
  The gap lasts as long as that look, which is short unless a clean filter is slow.
- **A file that checkout itself writes in another form than git would store** (mixed line endings under `eol=crlf`, an
  old `$Id$` under `ident`) counts as edited. git refuses the same file when it isn't marked.
- **An empty file added with `git add -N` and then marked** isn't found. Only its existence is lost.

## Impact

- **Workspaces:** nothing changes on `cg sync`. A removal that succeeded before now refuses when it would delete such
  an edit.
- **`/wrap`:** its text doesn't change. It is stricter than cg: it keeps a worktree with a marked file also when the
  file has no edit.
- **Platforms:** git does the comparison, so there is no code for one platform only; the tests run on all three.
