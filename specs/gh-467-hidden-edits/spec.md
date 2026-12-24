# Spec — `cg worktree remove` refuses for edits git was told not to report (#467)

Implements the recommendation in [analysis.md](analysis.md). Size **S**: this spec only, plan: none. Written against
`main` at `abbe365`.

## Terms

- **Marked file:** a tracked file, not a submodule, with git's `skip-worktree` or `assume-unchanged` mark.
- **Hidden edit:** a marked file whose path exists on disk (a link counts as itself, wherever it leads) and differs
  there from git's index, as git compares them: content after filters and line endings, file mode where git tracks it,
  and kind. A marked file that isn't on disk is never one.

## The change

- **C1** One function in `internal/gitx` returns the hidden edits of the worktree at a folder. It looks at that folder's
  own repository, whatever `GIT_DIR` and the like say. It changes nothing in the worktree or the repository, the index
  and the marks included; its temporary index is deleted again. When git fails, it returns the error.
- **C2** An unforced `cg worktree remove`, with or without `--check-ignored`, treats hidden edits as uncommitted
  changes: exit 2, the error line it has today (`uncommitted changes in worktree …`), and nothing is deleted. Before
  that it names each file, says that git was told not to report changes in it, and says how to undo that
  (`git update-index --no-skip-worktree` and `--no-assume-unchanged`, which take one command each). When there are other
  uncommitted changes too, both lists are shown.
- **C3** When C1 fails, an unforced removal fails and deletes nothing.
- **C4** `cg worktree ignored` prints a `note:` on stderr that names the hidden edits and says that `cg worktree remove`
  refuses the worktree. Its stdout and exit code don't change. When C1 fails, the command fails.
- **C5** `--force` deletes hidden edits, as it does other uncommitted changes.
- **C6** The help of both commands and their sections in `docs/cg-subcommands.md` say this.

File names are printed neutralised, as everywhere in cg.

Not changed: the wrap skill and every other template, `cg worktree land`, `cg session pull-latest`, `cg migrate`, and
what counts as an ignored file.

## Acceptance criteria

Each is a Go test, except A8 and A9.

- **A1** WHEN a file marked `skip-worktree`, or one marked `assume-unchanged`, or one with both marks, was edited, THEN
  an unforced removal exits 2, names it, and the worktree, the edit, the mark and the branch are still there. The same
  with `--check-ignored`.
- **A2** WHEN a marked file has no edit, THEN the removal succeeds. The same when only its timestamp changed, and when
  `core.ignoreStat` marked every file. WHEN one file is edited in such a worktree, THEN it refuses and names only that
  one.
- **A3** WHEN a marked file isn't on disk (deleted by hand, or left out by a sparse checkout), THEN the removal succeeds.
- **A4** WHEN a marked file was replaced by a link, or, where the platform has one, only its executable bit changed,
  THEN the removal refuses. The parts that need links or modes are skipped on Windows, with a reason.
- **A5** WHEN a hidden edit is in a file whose name has spaces or letters outside ASCII (and quotes, where the platform
  allows them), or in a subfolder, THEN it is named.
- **A6** WHEN `--force` is given, THEN the worktree goes, the hidden edit included.
- **A7** `cg worktree ignored` prints the note for a worktree with a hidden edit, with the same stdout as without it, and
  no note when no marked file has an edit. With `GIT_DIR` naming another repository, it and
  `cg worktree remove --check-ignored` still find the hidden edit (a plain removal then acts on that other repository:
  #461). WHEN git fails in C1, THEN `ignored` fails and an unforced removal deletes nothing.
- **A8** `make check` passes locally; CI is green on Linux, macOS and Windows.
- **A9** The diff touches only `internal/gitx/`, `internal/worktree/`, `cmd/worktree.go` and its tests,
  `docs/cg-subcommands.md` (the sections on `remove` and `ignored`) and `specs/gh-467-hidden-edits/`.
