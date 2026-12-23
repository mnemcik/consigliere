# Spec — what the wrap cleans up by itself, and what it asks about (#434, #261, #339, #113)

Implements the approach and the nine decisions the owner agreed on #434
([answer](https://github.com/mnemcik/consigliere/issues/434#issuecomment-7968078715) to
[the question](https://github.com/mnemcik/consigliere/issues/434#issuecomment-7967282024)). The reasons, evidence and
rejected alternatives are in [analysis.md](analysis.md). Size L, in four pull requests ([plan.md](plan.md)).

**The rule.** The wrap removes what belongs to this session once nothing in it would be lost. It asks one question about
what might matter. Everything else stays, and the summary says why.

Each scenario of parts A, B and D is a test. Those of part C are skill text, checked by hand, except where a test is
named.

## Terms

- **Landing branch:** as `cg worktree remove` resolves it today; `origin/<branch>`, or the local branch when the
  repository lands locally.
- **Main checkout:** the repository's main worktree.
- **Ignored paths:** the `!!` entries of `git status --porcelain=v1 -z --ignored=matching --untracked-files=all`, as
  `gitx.IgnoredPaths` returns them, grouped: a directory (never the worktree's root) that holds no tracked file and no
  untracked file that isn't ignored is one path, the topmost such directory. git does that itself only when a rule matches
  the directory. Tools such as pytest instead put a `.gitignore` with `*` inside, and then git lists the contents. An
  entry named `.git` below the worktree's root counts as an ignored path too, because git never lists one. An untracked
  folder that is a git repository of its own is one path as a whole, because git doesn't look inside.
- **Decided / undecided:** see B2.

## Part A — cg recognises a squash merge (pull request 1, #339)

**The landing check.** A branch has landed when its tip is an ancestor of the landing branch (as today), or when the
landing branch, as it is now, has everything the branch has:

1. *F* is the newest commit on the landing branch's first-parent line that the branch contains.
2. The branch's paths are every path in which its tip differs from *F*, and every path that one of its own commits
   changed (the commits it contains and *F* doesn't). A merge of the landing branch changed what differs from the commit it
   merged; a merge of other branches, what differs from any parent. A path's version is its content and file mode, or that
   it is absent. A rename counts as a deletion and an addition.
3. The tip differs from *F* in at least one path.
4. The landing branch's last commit has the tip's version of every one of the branch's paths.

**Why now, and not at some point since.** Earlier versions of this check looked for a commit since *F* that had the
branch's versions, so that later changes to the same files didn't matter. Each needed further rules for the cases in which
the landing branch had those versions and lost them again, and each still accepted a branch whose change is gone. The last
gap can't be closed by comparing versions: the landing branch makes the same change on its own, someone edits another line
of the file, and then the change is undone. The file is then in a version it never had before, which looks like any newer
one. With 4 the question doesn't arise: whatever happened in between, nothing the branch has is missing.

The second half of 2 is for a branch that put a file back as it was after its work landed, and for one whose change landed,
came back with an update from the landing branch and was then undone there. Its tip doesn't differ from *F* in either
case, but the landing branch does.

**What it costs.** Once the landing branch has changed one of the files again, cg no longer recognises the branch by
itself, and it takes `--merged-head`. Of the 311 merged pull requests of this repository and cg-extensions whose merge commit
could be identified, cg recognises all 311 right after the merge, 212 after one more merge, 141 after two, 58 after ten,
and 23 on the `main` of 2026-12-23.

- **A1** WHEN a branch was squash- or rebase-merged and the tree is clean, THEN `cg worktree remove` removes worktree and
  branch without `--force` and names the landing branch's commit it compared with.
- **A2** The same WHEN the landing branch has since changed only other files. WHEN one of the branch's files there is no
  longer as the branch has it, THEN it exits 2, and the refusal says so and names `--merged-head`.
- **A3** WHEN the branch has a commit made after the merge that changes a file, THEN it exits 2 as today.
- **A4** WHEN such a commit only puts a file back as it was before the branch, THEN it exits 2: for a branch of one file
  and of several, after a squash merge, after a rebase merge of several commits, and after two pull requests from the same
  branch, also when someone else changed the same file in between and the merge combined both.
- **A5** WHEN the landed version differs from the branch in any path, in whitespace or file mode only included, THEN it
  exits 2.
- **A6** WHEN the branch added a file and deleted it again before the merge, THEN it still counts as landed. (Not when the
  landing branch gets a file of that name later: then `--merged-head` is needed.)
- **A7** WHEN the branch has only commits that change no path, or its commits cancel each other out, THEN it exits 2.
- **A8** WHEN the branch was updated from the landing branch by a merge, THEN A1 to A7 hold the same way, also when the
  merge resolved a conflict, changed a file itself or dropped a change of the landing branch.
- **A9** WHEN the worktree of a branch recognised this way has uncommitted or untracked files, THEN it exits 2 and names
  them.
- **A10** `--merged-head <sha>` says: the caller verified that a pull request with this last commit is merged. WHEN it
  equals the branch's tip, THEN the branch counts as landed; WHEN it differs, THEN the checks above decide, and a refusal
  says that the tip isn't that commit. It must be a full object ID, else exit 1. It never skips the check for uncommitted
  work.
- **A11** WHEN git can't run the check (a shallow clone without *F*, any error), THEN the branch counts as not landed.
- **A12** WHEN the landing branch made the same change as the branch and later undid it, THEN it exits 2, whether the branch
  was merged or not, and also when the files were edited in between. After a merge, `--merged-head` proves it.
- **A13** WHEN the branch to remove is the landing branch, compared without case, THEN it exits 2 before anything is
  deleted, also with `--force`: cg never removes the landing branch. WHEN the local landing branch is an alias of another
  branch (a symbolic ref), THEN that branch counts as the landing branch. WHEN cg can't read the local landing branch, or
  it is an alias of something else than a branch, THEN it removes nothing and exits 2, also with `--force`.
- **Unchanged:** a branch whose tip is an ancestor; `--force`, except for A13; the wording `unlanded commits on branch …`; the order and
  exit codes of the refusals; `cg worktree create`, `list` and `land`.

`/wrap` in this pull request: only the squash-merge case of "Session worktrees of external repos" changes. Instead of
`--force`, it passes `--merged-head` with the pull request's last commit, which it has verified as today, and only when the
pull request was merged into the landing branch (`baseRefName`).

## Part B — cg lists ignored files and guards them (pull request 2, part of #434)

**B1 — `cg worktree ignored [--repo <path>] -- <slug>`** prints one line per ignored path, tab-separated: class, path,
detail. It changes nothing, fetches nothing, and works from any directory, inside that worktree included, whatever the
state of the branch and the tree. With no ignored path it prints nothing. WHEN there is no worktree for the slug, THEN it
exits 1. Notes on stderr say when the worktree is locked or has a submodule that B6 refuses.

**B2 — the classes:**

| Class | Rule |
|---|---|
| `identical` | The same path in the main checkout has the same type and content: regular files byte for byte, links by their target text. Links are never followed, also not in a parent directory of the path. Permissions don't count. |
| `recreatable` | A directory `node_modules` beside a regular file `package.json`; a directory `__pycache__`; a directory holding a regular file `CACHEDIR.TAG` that starts with `Signature: 8a477f597d28d172789f06886806bc55`; a regular file `.DS_Store`. Names match exactly. Such a directory isn't searched further. The name or tag of a directory that is a git repository of its own, or is inside a `.git`, doesn't count. |
| `undecided` | Everything else: other file types, and anything cg can't read or compare |

A directory that is none of these itself is sorted by its contents: `undecided` as soon as one entry is, `identical` when
all are, else `recreatable` (an empty directory included). A name that isn't in the table (`build`, `dist`, `bin`, `tmp`)
never decides.

- **B3** WHEN a directory is undecided, THEN its detail names up to five of the undecided entries in it, in name order,
  and says how many more there are.
- **B4** WHEN a path has characters cg doesn't print, THEN it shows as cg prints such values, and its detail says that
  `--discard` can't name it.
- **B5** WHEN the repository is bare, THEN nothing is `identical`.

**B6 — `cg worktree remove --check-ignored [--discard <path>]…`.** After the checks for unlanded and uncommitted work, and
right before deleting, cg refuses (exit 2), in this order:

1. a locked worktree;
2. a worktree with a submodule whose directory isn't empty, or with submodule repositories of its own: git lists no
   ignored files there;
3. a `--discard` that isn't exactly one of the listed paths (a directory's trailing `/` may be left out);
4. an undecided path that no `--discard` names, listing all of them as B1 does.

A refusal deletes and changes nothing. `--force` overrides none of the four. The error line of kind 4, and of no other,
starts `Error: undecided ignored files in worktree`; the wrap matches it. So a refusal of kind 4 means that, of what cg
checks, only these paths stand in the way; the wrap relies on that.

- **B7** WHEN every ignored path is identical, recreatable or named with `--discard`, or there is none, THEN the worktree
  is removed, and cg prints each ignored path it deleted and why.
- **B8** WHEN one `--discard` names a listed directory, THEN everything in it is decided.
- **B9** `cg worktree remove --check-ignored` lists and sorts the ignored paths itself, right before deleting, and relies
  on no earlier listing. WHEN an undecided path has appeared since the caller ran `cg worktree ignored`, outside a
  directory named with `--discard`, THEN the removal refuses. A new identical or recreatable path doesn't stop it.
- **B10** WHEN a path is a link and the main checkout doesn't have the same link there, or its place in the main checkout is reached through a link (for
  example back into the worktree), THEN it is undecided.
- **B11** WHEN `CACHEDIR.TAG` is a link or lacks the signature, THEN it counts for nothing.
- **B12** WHEN a cache directory ignores its own contents (a `.gitignore` with `*` inside), THEN it is one path, and its
  `CACHEDIR.TAG` counts. WHEN a directory holds a tracked file, THEN a tag in it counts for nothing.
- **B13** WHEN `--discard` is given without `--check-ignored`, or `--check-ignored` with `--keep-ignored`, THEN exit 1.
- **B14** WHEN a plain `cg worktree remove` deletes ignored files, THEN it prints their paths, also when git fails
  partway. WHEN they can't be listed, THEN it warns and goes on.
- **B15** WHEN cg can't read a directory of the worktree that git doesn't list as ignored, THEN the ignored paths can't be
  listed: B1 fails, and B6 refuses.
- **Unchanged:** what a plain `cg worktree remove` accepts and deletes; `--keep-ignored`; `/wrap`.

What cg prints here goes to stderr, except the list of B1.

## Part C — the rule in the wrap; the holding folder goes (pull request 3, #434, #261, closes #428)

### What `/wrap` does (Phase 8)

| What | Goes without asking | Part of the one question | Stays, named in the summary |
|---|---|---|---|
| The session's own worktree and branch | Landed, nothing uncommitted, every ignored file decided | It has unclear ignored files | Anything that makes cg refuse for another reason; another live session uses it |
| A worktree this session made in another repo | The same; "landed" includes a merged pull request | The same | The same |
| A worktree another session made, or whose maker is unknown | Never | Never | Always; mentioned only when this session worked in it |
| A local branch this session made in another repo, without a worktree | Its pull request is verified merged, as in step 2 below | Never | Anything else |
| Scratch files this session made | No further use, and the wrap can say what they were for | They might be useful, or may hold the only copy of a secret | – |
| Files the session didn't make, outside its worktrees | Never | Never | Untouched, not listed |
| Remote branches in other repos, background processes | Never | Never | As today |

- **C1 Whose worktree.** It is this session's when the session worked in it as its own, when
  `cg worktree list --session` shows it, or when this conversation shows the command that created it.
- **C2 Another live session.** Before any removal, the wrap reads `cg active --all --json`. A worktree that a record with
  another session ID and state `live` names (`worktree` or `repo_worktrees`) stays. When this can't be read, worktrees
  stay. It reads it again after the question, before the removals of step 6.
- **C3 The branch.** The worktree must be on the branch that the removal deletes; on another branch or a detached commit
  it stays.

**The order:**

1. The session's work has landed (Phase 7). When it hasn't, its own worktree stays.
2. For each worktree of another repo that C1 to C3 let go, the wrap runs `cg worktree remove --repo <repo> --check-ignored -- <slug>` from
   outside it. WHEN cg refuses for unlanded commits and the pull request is verified merged (`MERGED`, into the
   landing branch, with the branch's tip as its last commit), THEN it runs it again with `--merged-head`. WHEN cg refuses for undecided files, it goes on with step 4. Any
   other refusal: the worktree stays, with cg's reason.
3. For its own worktree, it checks that nothing is uncommitted and runs `cg worktree ignored`. When that notes a lock or
   a submodule, or fails, or prints anything but B1's lines (an older cg prints its help), the worktree stays.
4. It sorts each undecided path (C4) and each scratch file, and asks the one question if anything is unclear. A worktree
   with an undecided path that `--discard` can't name stays, and isn't part of the question.
5. It copies what is kept, then commits and lands the copies that belong in the workspace, from its own worktree.
6. It leaves its own worktree, removes the other repos' worktrees with one `--discard` per decided path (and
   `--merged-head` again where step 2 needed it), and its own last, the same way.
7. It deletes merged branches and finished scratch files.

- **C4 Each undecided path:**
  1. *Clearly recreatable:* discarded without asking, only when the wrap can name the command that made it (a build,
     install or test this session ran, or one the repo defines) and a look at the contents shows nothing else. A nested
     git repository, a note, data or a possible secret inside makes it unclear.
  2. *Worth keeping, and its place is clear:* copied there without asking, then the original is discarded. An identical
     file already there counts as saved. Never over a different file, and never for a possible secret.
  3. *Everything else is unclear:* part of the question.
- **C5 The question.** One for the whole wrap, over all worktrees and scratch files. Per file: what it seems to be, and a
  recommendation (delete, or keep and where). It never shows a secret's value.
- **C6 Nobody answers,** or nobody is there: what is unclear stays, its worktree complete, and the summary names it and
  the reason. The session's own work has landed before the question.
- **C7** WHEN a copy hasn't landed (a workspace that lands through pull requests, or a failed land), THEN the worktree it
  came from and the session's own stay, and the summary says so.
- **C8** The wrap never uses `--force`, and never moves a file.
- **C9 Merged branches.** WHEN the branch is checked out in the repo's main checkout, THEN the wrap first switches that to
  the default branch, only when it has no uncommitted changes; else the branch stays.
- **C10 A worktree not at `<repo>--<slug>`** that is this session's goes with `git worktree remove`, only when it has
  landed (its tip is on the landing branch, or its pull request is verified merged as in step 2), is clean (untracked
  files included) and has no ignored file and no submodule. Its branch then goes too, on the same proof. Otherwise it stays, without a question.
- **C11 Pause.** Every worktree stays, as today. Branches and scratch files follow the same rule; a scratch file the
  resumed work may need stays.
- **C12 The summary** says in plain words what went, and what stayed and why, for example "Removed the working copy for
  `fix-login`; its changes are in the main version" and "Kept the working copy for `new-report`: its pull request is still
  open". It names the last commit of each deleted branch.
- **C13** Paths, branch names and slugs stay data, quoted as the skill says today.

A normal wrap, with nothing unclear, ends without a question.

### What cg does

- **C14** `--keep-ignored` is a deprecated spelling of `--check-ignored` and takes `--discard` too; giving both spellings is
  still an error. It says that it is deprecated, creates no holding folder, and its
  refusals also say that the worktree is kept and that `cg sync` updates the wrap skill. (Test.)
- **C15** The code that moves files into the holding folder and back is deleted.
- **C16** WHEN a holding folder from an earlier version is older than 14 days, THEN `cg worktree create` and `remove` still
  delete it. That code stays through the next major version. (Test, as today.)

### Checked by hand, in throwaway repositories

- **H1** Landed, nothing unclear: own worktree, merged branches and finished scratch files go without a question.
- **H2** A worktree with only the output of a build the session ran goes; with a note or a nested git repository in that
  folder, it is part of the question.
- **H3** A note whose place is clear is copied, landed, and then its worktree goes.
- **H4** A different file of that name in the place, or a possible secret: part of the question.
- **H5** Something unclear in the own worktree, another repo's worktree and a scratch file: one question.
- **H6** An open pull request whose changes aren't all on the landing branch, or uncommitted files: stays without a
  question.
- **H7** Another live session has recorded the worktree, with or without a project: stays. The same when the session
  can't tell who made it.
- **H8** A locked worktree, or one with a submodule, or with an undecided path cg can't name: stays without a question.
- **H9** A merged branch with a newer commit, or merged into another branch than the landing one, or checked out in a main checkout with uncommitted changes: stays.
- **H10** A workspace that lands through pull requests, and a copied note: both worktrees stay.
- **H11** A scratch file the session didn't make: untouched, not asked about.
- **H12** Nobody answers: C6.
- **H13** A pause: C11.
- **H14** A worktree not at `<repo>--<slug>`: C10.

## Part D — the backup branch goes when the work has landed (pull request 4, #113)

After `cg worktree remove` has removed a workspace's session worktree and its branch, it deletes `session/<slug>` on
`origin` when all of this holds:

- `--force` wasn't given, the repository is the session's own workspace (from `CG_WORKSPACE`, else the current directory),
  and it doesn't land locally;
- the workspace's branch prefix is `session/`, and `session/<slug>` isn't the landing branch;
- the local branch existed, and one of these holds for the last commit of `origin`'s branch (asked from `origin` now):
  - it is the local tip or an ancestor of it;
  - the workspace lands directly (not through pull requests), the commit is an entry in the branch's reflog, and a pause
    made it: it carries a pause cursor, as `pause.OnRev` decides.

Tip and reflog are read before the branch is deleted. Where a workspace lands through pull requests, `session/<slug>` is
also the pull request's branch, and a later pause pushes to it too. So a reflog entry proves nothing there.

The deletion is conditional on that commit (`--force-with-lease`).

- **D1** WHEN a paused project is resumed, landed (rebased or not) and its worktree removed, THEN `origin/session/<slug>`
  is gone, cg prints its last commit, and the next pause of that project can push its backup.
- **D2** WHEN the backup has a commit the local branch never had, or gets one just before the deletion, THEN it stays and
  cg says so. The same WHEN the reflog no longer has the entry.
- **D3** WHEN `origin` has no such branch, THEN cg says nothing.
- **D4** WHEN `origin` can't be reached or refuses the deletion, THEN the removal still exits 0, with a warning.
- **D5** WHEN the workspace has another branch prefix, lands locally, `--force` is given, or the repository isn't the
  workspace, THEN no remote branch is touched or asked for.
- **D6** WHEN the workspace lands through pull requests and the local branch was reset past the commit on `origin`, a pause
  commit included, THEN the branch on `origin` stays.

## Calls within the agreement

- **The landing check** (part A) compares with the landing branch as it is now. The analysis has it look at every commit
  since; that goes beyond a call, so the owner is asked about it.
- **A `--merged-head` that isn't the tip** (A10): the analysis has cg exit 2. Here the flag then only proves nothing, and
  cg's own check still counts; otherwise a wrong flag would refuse a branch that has landed.
- **"Merged" means into the landing branch.** A pull request merged into another branch doesn't count.
- **Grouping ignored paths** (Terms), so that a self-ignoring cache or environment is one line and one `--discard`.
- **cg refuses a locked worktree itself** with `--check-ignored`. The agreement has the wrap find that before the question;
  git would refuse only after it.
- **Submodules:** the agreement names initialised ones. A probe (git 2.54) showed that git also deletes files put into the
  directory of an uninitialised one, unforced and without listing them. So any submodule directory that isn't empty
  refuses.
- **The wrap lets cg judge first** (step 2) and asks GitHub only when cg doesn't recognise the landing. A worktree of
  another repo with nothing undecided is therefore removed before the question, not after it; nothing from it is asked
  about or copied.
- **The branch check** (C3): cg judges the branch it deletes, not a commit on a detached HEAD.
- **The reflog** also holds pauses that a resumed session dropped on purpose; their backup goes too, and cg prints the
  commit (analysis, part 3). Reflog entries that aren't a pause, or in a workspace that lands through pull requests, don't
  count, which is stricter than the analysis. There, D1 holds because the pull request's branch ends at the local tip.
  Remaining risk: in a workspace that lands directly, a pull request opened from a paused branch closes when its work has
  landed or was dropped, and the branch goes.

## Out of scope

- A plain `cg worktree remove` that refuses for undecided files (decision 9: not now).
- Squash merges in `cg worktree create` and `list`; #393; mnemcik/claude-marketplace#67; the others the analysis lists.
- Backup branches left from before part D: their local branch is gone, so they stay. One clean-up by hand.
- **Issues opened since the analysis:** none belongs here. The nearest are #443 (on-demand fetches in a partial clone: the
  landing check can cause them there, like other git commands) and #437 (names in the start gate).
