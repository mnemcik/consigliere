# Spec — cg renames old project and area names by itself (#433)

Implements the owner's answers on the analysis ([issue
comment](https://github.com/mnemcik/consigliere/issues/433#issuecomment-7988479815)): decisions 1–5 of
[analysis.md](analysis.md#open-decisions) as proposed. Each scenario below is one behaviour and maps to at least one
test, except where it says "by hand". [plan.md](plan.md) says how it is delivered: three pull requests, A, B and C.
Written against `main` at `381fd3f`, with #367 at its current head.

Where this spec settles a detail the analysis left open or changes how something is done, it is listed in [Changes
since the analysis](#changes-since-the-analysis).

## Terms

- **Name, item, reference, configured, checkout, proposed name:** as in [#368's
  spec](../gh-368-name-migration/spec.md#terms). **Main checkout:** the repository's main worktree.
- **Landing tip:** the last commit of the landing branch: `origin/<branch>` after a fetch, or the local branch when the
  workspace lands locally.
- **The record:** `.cg/renames.json` in the workspace, versioned with it. It lists each rename: kind (project or area),
  old name, new name.
- **The rename step:** one function from a commit's files and a list of renames to new files. It works on git's objects,
  not on a checkout. Parts A and B both use it, so a branch gets exactly what the landing branch got.

## Part A — `cg migrate names --apply` (pull request A)

### What a run does

- **A1** WHEN it runs in a workspace that lands locally, with `projects/My Project/` and `areas/Ops.md`, THEN the
  landing branch gets one commit in which both have their proposed names, every reference the listing showed on the
  landing branch is rewritten and both renames are in the record. `cg migrate names` no longer lists them there. It
  exits 0. The main checkout moves to that commit, as for any landing.
- **A2** WHEN the workspace lands by pushing, THEN the commit is pushed to the landing branch, and the main checkout is
  updated as `cg worktree land` does it. WHEN it lands through pull requests, THEN the commit is pushed as
  `<branch prefix>cg-rename-names` and a pull request is opened. WHEN that branch already exists, locally or on
  `origin`, THEN the run changes nothing, exits 1 and says to merge or delete it first.
- **A3** WHEN the landing branch moves during the run, THEN the rename is computed again on its new tip, at most three
  times. The commit is never rebased or merged.
- **A4** WHEN any step before landing fails, or the run is interrupted there, THEN the landing branch and every checkout
  are as before, and a second run works. It has the exit codes of `cg worktree land` for a failed landing, and 1 for
  its own failures.
- **A5** WHEN there is nothing to rename and no reference to an already renamed item, THEN it makes no commit, says so
  and exits 0.
- **A6** It works from any checkout and always renames what is on the landing branch. An item that is only on another
  branch stays, and the output says that it is renamed once that branch has landed.
- **A7** WHEN the workspace isn't in git, or has no commit, THEN it changes nothing, exits 1 and points to the manual
  steps.
- **A7a** `--apply` goes on only when it has confirmed where the main checkout is: the folder git lists has the
  repository's git folder in it as `.git`, `core.worktree` isn't set, and the workspace's `.cg.json` is there if git has
  it checked out there. OTHERWISE (a submodule, a separate git folder, `core.worktree`) it changes nothing, exits 1 and
  points to the manual steps. A bare repository has no main checkout and isn't refused.
- **A8** Two runs at the same time: the second waits up to 60 seconds for the first, then finds nothing to do, or exits
  as `cg worktree land` does when another landing takes too long.
- **A9** The commit is the user's (git's configured identity, signed when git is set to sign commits). git's commit
  hooks don't run for it, because no checkout is involved; its push hooks do.
- **A10** The output says what was renamed, how many references were rewritten in how many files, what is left (A15,
  A19, A21) and how to take it back: `git revert <commit>`, with the note that the next run or session start renames
  again.

### What is rewritten

- **A11** The forms R1–R5 of #368, and also:
  1. the `Areas` column of the ideas backlog (the configured one);
  2. a wiki link that leads to the item: `[[projects/My Project/…]]`, `[[areas/Ops]]`, and `[[Ops]]` when no other
     Markdown file in the workspace is called `Ops.md`. A heading (`#…`) and a label (`|…`) stay;
  3. a path written out in a Markdown file: `projects/My Project` or `areas/Ops.md`, also with a leading `./`, `../` or
     `/`, also with `%20`, in text, code spans and code blocks.
- **A12** A written-out path counts only as a whole: it doesn't continue a longer path or a URL on its left, and on its
  right it ends or goes on with `/`. WHEN another entry of the same folder has a longer name that also fits there
  (`projects/My Project Notes`), THEN the longer one is meant.
- **A13** Only the old name changes, in the spelling its place needs. Line endings, all other text, other links, file
  modes and files without a reference stay byte for byte. In `.cg.json` only the key's text changes.
- **A14** References to an old name in the record that an older branch brought in are rewritten as well, unless that old
  name is an item on the landing tip again.
- **A15** WHEN the old name is left on a line of a text file (plain text, a file that isn't Markdown, a form that isn't
  covered, a file over 4 MiB), THEN the output lists file and line, up to 1000 per item, and the line is unchanged. For
  a file over 4 MiB it names only the file.
- **A16** WHEN a link worked before the rename (its target is in the workspace, letter for letter) and wouldn't after
  it, THEN nothing lands, it exits 1, and the output names file, line and link.

### Which names

- **A17** An item gets its proposed name when the listing proposes one (N1–N4 of #368, over all checkouts)
  and the name is free on the landing tip too. The listing also shows an item that is on the landing tip and in no
  checkout, and says so. It reads the landing tip as git has it locally and doesn't fetch.
- **A18** Every item in the listing shows a short ID: `p-` or `a-` and the first four or more hex digits of the name's
  SHA-256, as many as needed to be unique in the listing. An ID with more digits than needed is accepted too.
- **A19** WHEN an item has no proposed name, THEN the run renames the others, leaves it, and says why, with its ID and
  the command to use.
- **A20** `--name <ID>=<new name>` (repeatable, only with `--apply`) gives an item a name, also in place of a proposed
  one. WHEN the ID is unknown or fits two items, or the name isn't valid, is taken on the landing branch (upper and
  lower case taken as the same) or is given twice, THEN nothing changes and it exits 1. WHEN it is taken only in another
  checkout, THEN it is accepted.
- **A21** WHEN an item on the landing branch is a link or a submodule, THEN it is left and reported. A link inside a
  renamed folder moves with it and isn't read.
- **A22** A run never merges two folders: a new name that exists is taken.

### The record

- **A23** An entry counts only when its kind is known, its old name is one path part that isn't a name, and its new name
  is a name. Any other entry is reported and has no effect. A record that is a link, isn't valid JSON, is over 1 MiB or
  has over 1000 entries counts as missing and is reported; then a run changes nothing and exits 1, because it would lose
  entries.
- **A24** Entries are sorted and written the same way every time, so the same renames give the same file.
- **A25** WHEN an old name that is in the record comes back as a new item and gets another new name, THEN the first
  entry stays, and the output says that older branches still map the old name to the first. While it has no new name,
  the output and Claude's text (C8) say that it can also be a leftover of an older branch, whose files then belong in
  the renamed folder. cg doesn't move those by itself (A22).

### The main checkout afterwards

- **A26** WHEN the main checkout has a rename this run made and the old folder still holds files git doesn't track,
  THEN they are moved to the same place in the new folder, and emptied folders are removed. A file whose place is taken stays, and so
  does a folder that is a git checkout of its own; both are reported. Links are moved as links, never followed. Nothing
  is moved when `projects/`, the old or the new folder is itself a link.
- **A27** WHEN only upper and lower case differ and the folder on disk has the old spelling, THEN it gets the new one,
  also where the file system ignores case.
- **A28** WHEN A26 or A27 can't be finished (a file in use on Windows), THEN the rename still counts, and the output
  says what is left to do.
- **A29** A run changes nothing in any other worktree, paused or not, and no branch but the landing branch and the one
  of A2.

### Unchanged in part A

`cg migrate names` without `--apply` writes nothing and exits as today; `cg migrate --apply` stays the metadata
conversion. `--apply` after `names` is no longer an unknown flag (L3 of #368).

## Part B — other branches and paused projects (pull request B)

### Landing a branch that lacks a rename

This is a new step in `cg worktree land`, in a workspace, before the branch is first pushed or moved.

**When.** Only when the branch doesn't contain the landing tip yet, so that today's landing would rebase it. For pull
requests, where today's landing never rebases, see B9.

**Which renames.** Every entry of the record on the landing tip, except one that

- was taken back there: the old name is an item on the landing tip, and the new one isn't; or
- means something else on this branch: where the branch left the landing branch, the entry was already in the record and
  the old name was an item. Then the old name is a newer project or area.

**How.** Take the commit where the branch left the landing branch, and the branch's own commits. In git's object store,
make a copy of each with the rename step applied. The copies then differ from one another only by what the branch itself
changed. Then start a rebase of the branch onto the landing tip that applies these copies instead of the branch's
commits.

- The branch itself stays as it was until the rebase has finished. `git rebase --abort` brings everything back, as in
  any rebase, and cg has nothing to remember between two attempts.
- The rename step changes nothing in a commit that already has the new names, so no commit is treated specially, and it
  doesn't matter which renames the branch already has. When it changes none of these commits, landing works as today.
- A commit that did nothing but make these renames, or only undid one while its entry stayed in the record, is left out.
  The output says so.
- A commit whose change is already on the landing branch is left out, as today's rebase does, whether it got there
  before the rename or after it. One that got there between two renames, and shows both names in its change, isn't
  recognised.
- The commit that made the rename isn't needed. So it doesn't matter how it was merged or what else is in it.

Scenarios:

- **B1** WHEN the branch had changed an index row or an `areas:` field with the old name, added a file to the old
  folder, or added a new use of the old name, THEN it lands without a conflict that the rename caused. Everything is
  under the new name, its commits keep message, author and author date, and nothing else on the landing branch
  changes. This holds for all three landing strategies, with the limits of B9.
- **B2** The same WHEN the landing branch was merged into the branch before the rename or after it, WHEN the rename's
  commit holds other changes (a squash merge), and WHEN several renames were made, some before and some after such a
  merge.
- **B3** WHEN the branch itself had already renamed the folder to the same name by hand, THEN it lands as in B1.
- **B4** WHEN the branch and the landing branch really disagree, THEN landing stops with the rebase open, as today,
  exits with today's code, and shows the conflict with the new names on both sides. The message also gives
  `git rebase --abort` as the way back. WHEN the rebase can't start at all, THEN landing exits 1 with git's reason,
  not as a conflict, and nothing has changed. A landing without a redo keeps today's codes.
- **B5** After B4: WHEN the user resolves it, continues the rebase and lands again, THEN it lands. WHEN the user aborts
  the rebase, THEN the branch has its old commits. It can be paused, changed or landed as if the attempt hadn't
  happened, also when a rename was made or taken back meanwhile.
- **B6** Taking a rename back:
  - WHEN one of the branch's own commits removes an entry from the record (a `git revert` of the rename does), THEN
    nothing is redone, a line says so, and landing goes on as today. The revert lands.
  - WHEN the rename was reverted on the landing branch, with or without its entry in the record, THEN an older branch
    lands with the old name and without a conflict that the rename caused.
  - WHEN an older branch left files in the old folder on the landing branch, next to the new one, THEN other older
    branches are still redone.
  - WHEN the old name was given to a new project, and a branch started after that, THEN its work stays in the new
    project.
- **B7** WHEN tracked files have uncommitted changes, or a file that git doesn't track, ignored or not, is where the
  landed branch would have a file with a new name, THEN landing exits 2, names them, and has changed nothing. A tracked
  file that differs only in upper and lower case isn't in the way.
- **B8** WHEN a commit has both folders, and one file with different content in each, THEN nothing is redone; a line
  says so, and landing goes on as today.
- **B9** WHEN the workspace lands through pull requests, THEN nothing is redone, and a line says so, in these cases: the
  branch has an open pull request; `gh` can't tell; the branch has a merge among its own commits, whose resolved
  conflicts a rebase would lose; or its copy on `origin` can't be replaced. The branch is then pushed as today.
  Otherwise it is redone. The copy on `origin` can be replaced when all of this holds: cg would redo the copy as well;
  its last commit is in this branch's reflog, or an ancestor of a commit there; and it is still the last at the moment
  of the push. The same replacement applies when the user lands again after B4.
- **B10** WHEN a branch carries a pause cursor, THEN landing refuses as today, before any of this.
- **B11** WHEN the workspace has no record, or the branch already contains the landing tip (also when it was merged by
  hand and old names are left in it), or none of the commits has an old name, THEN landing works as today, apart from
  B18. A later run rewrites such references (A14).
- **B18** WHEN `cg worktree land` runs in a worktree whose branch has a rename in its record, the new name is an item on
  the branch and the old one isn't, THEN files git doesn't track in the old folder are moved as in A26, and the spelling
  is corrected as in A27. An old folder with a `README.md` that git doesn't track is a new project: it stays and is
  named. This is done after the redo, and also when the user finished the rebase by hand. Each moved file is named.

### A paused project under its new name

**One project:** two project names are the same project when a record in any checkout maps one to the other. They are
also the same when one is a folder with a `resume.md` that exists only in worktrees other than the main checkout, and
the other is its proposed name.

A pair in a record doesn't count:

- when the old name is a project of its own again: in the main checkout, its folder has a `README.md` and the folder with
  the new name is there too;
- when several old names in the records have the same new name, and more than one of them has a folder in any checkout;
- when the main checkout's record doesn't have the pair, and the new name is already in use: a checkout has a folder with
  it and that checkout's own record doesn't have the pair, or a paused project in another folder has it.

A proposed name counts only when no other folder in any checkout has it or would get it.

- **B12** WHEN a project is paused and its old name was renamed on the landing branch, THEN `cg session set-context`
  with the new name finds its worktree and `resume.md`, prints the same notice as today, and releases the pausing
  session's claim on the old name. The same WHEN the project exists only in that worktree.
- **B13** WHEN the folder in that worktree still has the old name, THEN the notice says so: work in that folder, don't
  create one with the new name; it is renamed when the branch lands.
- **B14** The wrap skill's pause writes `resume.md` into the project's existing folder in the worktree. WHEN a project
  is resumed, paused, resumed and landed under the new name, THEN there is never more than one claim or one `resume.md`,
  and one folder at the end. (Commands by test; the skill by hand.)
- **B15** `cg active`, `cg session end` and the start gate's paused list count both names as one project. The gate shows
  the new name.
- **B16** WHEN `set-context` in 2.x is given an old name that is in the record, THEN it writes the badge as today and
  the warning gives the new name.
- **B17** Nothing in this part changes another worktree, or a branch before that branch lands.

## Part C — at session start (pull request C)

This is part of `cg session pull-latest`, after its pull, for every landing strategy.

- **C1** WHEN a run would rename at least one item on the landing tip (A17, A21), and the workspace lands locally or by
  pushing, THEN cg runs `--apply` by itself, without a question, and says in one line, now or at the next session start:
  "Renamed 2 projects and 1 area to the new name rule", with the path of the record. Claude gets the same line.
- **C2** The check looks at the landing tip, not at the main checkout. So WHEN the main checkout is only behind a
  rename, THEN nothing runs and nothing is said.
- **C3** The run is a process of its own that outlives the hook. The hook waits for it at most 5 seconds, and never
  beyond 27 seconds after its own start. A later result is reported at the next session start. The run asks for nothing
  on a terminal and is ended after 10 minutes, which counts as a failure (C5).
- **C4** WHEN two sessions start together, THEN there is one rename and one line.
- **C5** WHEN the run fails, THEN nothing has changed, and the next session start tries again. The same failure is
  reported once, until a run succeeds or fails for another reason.
- **C6** WHEN the workspace lands by pushing and the local landing branch has commits that `origin` doesn't have, THEN
  nothing is renamed, and one line says why, once as in C5.
- **C7** WHEN the workspace lands through pull requests, THEN cg changes nothing and asks Claude to offer the user
  `cg migrate names --apply`. It doesn't ask while the branch of an earlier run exists,
  locally or on `origin`, which is asked then (at most 3 seconds). When `origin` doesn't answer, it doesn't ask either.
- **C8** WHEN an item on the landing tip has no proposed name (A17), THEN Claude is told how many need a decision and
  their IDs, and to run the listing, suggest a name, ask the user and run the command with `--name`. That is repeated at
  each session start while it is open, as for extension files. WHEN an item is a link or a submodule (A21), THEN one
  line says that it has to be renamed by hand, once as in C5.
- **C9** WHEN the pull at session start brings a rename, made by another machine or by an earlier run here, THEN A26 and
  A27 are done here too, right after the pull. This is only for an item that was there under its old name before the
  pull. An old folder with a `README.md` that git doesn't track is a new project and is left alone. No later start moves
  files. WHEN files stay, or may have stayed because the time ran out, THEN cg says so once, and that they have to be
  moved by hand. WHEN a run ends without knowing whether its commit has landed (the time limit, or `origin` lost during
  the push), THEN the next session start says once that the rename may have landed and that files can still be in the
  old folders, unless that start's own pull brought the rename. A run that is killed before it has noted its result
  says nothing afterwards.
- **C10** WHEN there is nothing to do, THEN session start adds no text.
- **C11** No text for Claude or in the user's line holds a folder name or anything else from the workspace's files.
- **C12** What cg remembers between starts (a result not yet reported, the last failure) is in
  one file in the repository's git folder, never committed. WHEN it is missing or can't be read, THEN it counts as
  empty.
- **C13** There is no setting to turn this off. In a workspace without the session-start hook nothing starts by itself;
  the command works by hand.
- **C14** By hand, on macOS and Windows: a real session start in a copy of a workspace with a paused project. The run
  goes on after the hook has returned.

## Security

The workspace's files, its record and its branches can come from someone else.

- **S1** Old names reach git only as data on standard input or as single arguments after `--`, never through a shell. No
  printed command holds an old name; IDs are used instead.
- **S2** The rename step reads regular files only, and writes only git objects. The moves of A26 stay inside `projects/`
  and `areas/` of the checkout, with the checks for links made right before each move.
- **S3** Every name and path printed is neutralised.
- **S4** A crafted record can at most rename within `projects/` and `areas/` (A23).

## Documentation

- `docs/renaming-projects-and-areas.md` starts with the automatic way: what cg does, when, what it leaves, how to take
  it back, and what happens to branches and paused projects. The manual steps stay below, as the fallback. It also says
  that a shared project appears under its new name in the share repository at the next publish.
- `docs/cg-subcommands.md`: `--apply`, `--name`, IDs, the record, the new step in landing, and session
  start. README's command table and the help texts. The claim-time warning and the start gate's marker name `--apply`.
- Each pull request documents its own part. Part A's page says that branches made before the rename can still conflict;
  part B removes that.

## Order of release

- **O1** Three `feat:` pull requests in 2.x: A, then B, then C. C isn't merged before B is. A and B can ship before C.
- **O2** #367 waits until C has been released, besides #343's 14 days after the release with #368.
- **O3** #343 is amended with the text below. The owner's agreement to this spec covers it. #367's author carries it
  out.

> **Amendment to #343's spec (N3, D1, D2 and X1–X4), from #433.** The refusal of a project or area that isn't a name, and
> the `BREAKING CHANGE:` footer, name `cg migrate names --apply` instead of `cg migrate names`. For an old name that is
> in the workspace's record of renames, the refusal gives the new name. A project that is paused under its old name
> counts as existing under its new one, so the warning about a missing project folder isn't printed for it. The
> automatic rename at session start works in the major version as in 2.x. #367 merges only after #433's third pull
> request has been released.

## Files shared with #434

[#434](https://github.com/mnemcik/consigliere/issues/434) changes worktree code in four pull requests, the first being
https://github.com/mnemcik/consigliere/pull/448. Both items change:

| File | #434's pull requests | Here |
|---|---|---|
| `internal/gitx/gitx.go` | 1, 2 | A, B: new functions only |
| `cmd/worktree.go` | 1–4 | B: only the `land` command |
| `templates/skills/wrap/SKILL.md`, `cmd/claude_file_history_gen.go` | 1, 3, 4 | B: one sentence in Phase 6.5 |
| `docs/cg-subcommands.md` | 1–4 | A, B, C |

`internal/worktree/land.go` is changed only here; `remove.go`, `landed.go` and `backup.go` only there. The two fit
together: #434's landing check compares files, so it holds for a branch that was redone. Its deletion of a pause's
backup branch looks in the branch's reflog, which a rebase keeps.

## Out of scope

- Uses that the listing doesn't find (#437), a check for references to names that no longer exist (#270), data that
  extensions keep, and links from outside the workspace.
- Branches that land without `cg worktree land`, or with an older cg: git's own conflicts, as today.
- Resolving real conflicts, and merging two folders.

## Changes since the analysis

1. **No temporary worktree.** The rename is made from git's objects and landed directly. So nothing is left to clean up
   after an interruption, links and the file system's case rules can't get in the way, and one function serves both the
   landing branch and other branches. One consequence: commit hooks don't run (A9).
2. **One rebase instead of two.** The analysis first moves the branch to just before the rename, then onto the landing
   branch, for each rename it lacks. Applying all renames where the branch started makes the first move unnecessary, and
   real conflicts show up under the new names only. It also settles how the rename commit is found after a squash merge:
   it isn't needed. The branch isn't moved before the rebase has finished, so aborting is enough to go back. Tested in
   throwaway repositories (git 2.54, macOS) with prototypes that have fixed names: rows, fields, new files and a new
   project in one branch; the landing branch merged into the branch before a rename, after one, and between two; the
   landing tip merged by hand; two renames in a row; a rename commit with other changes; the same rename made by hand on
   the branch; a revert on the landing branch that kept the record, and one on a branch; a leftover old folder; a reused
   old name; a real conflict that was aborted, then added to, landed again after another rename, and resolved; one that
   was aborted before the rename was taken back; a commit that was already picked to the landing branch and reverted
   there; a file in the way; and git settings that change interactive rebases. An ignored file in the old folder and a
   case-only rename were tested with an earlier version. Not tested: pushing, pull requests and Windows. Two branches
   that change neighbouring rows of an index still conflict. They do so without any rename, too.
3. **After an aborted rebase** (left open by the last review): B5.
4. **Uncommitted files at landing** (left open as well): B7.
5. **The session-start check reads the landing tip,** not the folders of the main checkout, so a main checkout that is
   behind doesn't start a run (C2).
6. **Moves on other machines:** C9. The analysis covers only the machine that made the rename.
7. **An existing branch of an earlier run** stops `--apply` in workspaces that land through pull requests (A2), so cg
   never replaces a pull request that someone may be reviewing.
8. **Not covered there:** collisions on a branch (B8), a name that comes back (A25, B6), `gh` that can't tell whether a
   pull request is open and branches with merges in workspaces that land through pull requests (B9), and git checkouts
   inside a project folder (A26).
