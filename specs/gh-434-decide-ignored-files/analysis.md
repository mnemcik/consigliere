---
title: "Analysis — what the wrap cleans up by itself, and what it asks about"
created: 2026-12-22
item: "https://github.com/mnemcik/consigliere/issues/434"
covers: "#434, #261, #339, #113"
depth: full
change_size: L
verdict: proceed
---

# Analysis — what the wrap cleans up by itself, and what it asks about (#434, #261, #339, #113)

Written against `main` at `1e1c6d7` (after v2.6.2); code references are to that commit. It replaces the analysis of #434
alone (commit `3f4f744`), which the owner asked to widen
([answer](https://github.com/mnemcik/consigliere/issues/434#issuecomment-7966754441)).

## Question

At the end of a session, `/wrap` cleans up what the session leaves behind: worktrees, merged branches, scratch files.
Which of that may it remove without asking, what must it ask about, and what must it leave alone?

The owner has decided on #434 that the decision about ignored files is taken during the wrap, that unclear files go into
one question, that a worktree stays when nobody answers, and that the holding folder goes. So this is a "how" item: one
rule for all clean-up, the proofs it needs from cg, and how to split the work.

## Current state (evidence)

| What | Today | Problem |
|---|---|---|
| The session's own worktree | Always asked about (`templates/skills/wrap/SKILL.md`, Phase 8, "Worktrees"), although cg refuses to remove one with unlanded or uncommitted work. Ignored files are deleted, and nothing mentions them. | The question protects nothing, and the one real risk is silent (#261) |
| A recorded worktree of another repo, clean, pull request merged | Removed without asking. Ignored files move to a holding folder for 14 days (`--keep-ignored`, `internal/keptfiles`). | The decision is put off (#434) |
| Any other worktree of another repo | Asked about. The removal offered is the unforced one, which cg refuses for unlanded or uncommitted work. | For those, "yes" can't lead to a removal |
| A branch that landed through a squash merge | `cg worktree remove` refuses: it accepts only a branch tip that is an ancestor of the landing branch (`internal/worktree/remove.go`). The way past is `--force`, which also skips the uncommitted-work check. | #339 |
| A merged local branch in another repo | Asked about, twice when it was squash-merged | #261 |
| Scratch files | Listed, then asked about | #261 |
| The backup branch that `/wrap pause` pushes, `origin/session/<slug>` | Never deleted | #113 |

**Reproduced in throwaway repositories (cg built from this commit, git 2.54):**

- **#339:** after a squash merge, `cg worktree remove` exits 2 with "unlanded commits".
- **Silent deletion:** a session worktree with an ignored note is removed with exit 0; the note isn't mentioned.
- **#113, and it is worse than reported:** after pause, resume, land and remove, the backup branch is still there. The
  next pause of the same project then **can't push its backup** (rejected as non-fast-forward), so the work it should
  protect is only on this disk. In a workspace that lands through pull requests, the next `cg worktree land` with
  the same slug fails the same way (exit 4), unless the remote deletes merged branches itself.

**Can git alone recognise a squash merge?** I ran three rules over all 314 merged pull requests of this repository (264)
and cg-extensions (50), comparing each pull request's last commit with today's `main`:

| Rule | Recognised | Note |
|---|---|---|
| The branch adds nothing to `main` as it is now (`git merge-tree`) | 45 | Fails once `main` changes the same files again; needs git 2.38 |
| The branch's whole change equals one commit on `main` (`git cherry`) | 310 | Ignores whitespace: in a test it accepted a file that differed in indentation |
| **Some commit on `main` since the branch split off has, for every path any commit of the branch touched, exactly the version at the branch's tip** | **313** | Exact, works offline, with any host and older git. The slowest took 4 s, with six checks running at once |

Of 11 pull requests not merged, the third rule accepted one, whose commits had landed through another pull request. That
is the right answer: nothing in it would be lost. "Any commit touched" matters: comparing only the branch's net change
would accept a branch on which a commit made after the merge puts one file back as it was (tested; the rule above
refuses it). A merge commit on the branch counts through the net change only. `main` is followed along its first
parents. **Limit of this sample:** `main` requires up-to-date branches
in both repositories. Where it doesn't, a squash merge combined with someone else's change to the same file isn't
recognised, so the rule needs a fallback.

**What ignored files real worktrees hold** (one development machine, read-only):

- **Workspace session worktrees:** 35 of 36 held none. The other held many working files (data sheets, scripts,
  results). It isn't landed yet; once it is, today's removal would delete them silently.
- **Worktrees of other repos:** 35 of 44 held none. Of the nine others, cg's fixed rules below would settle none
  completely. By content, four held only tool-made build folders, which a wrap that ran the tool could delete without a
  question; five also held scratch, state or editor files. That split is an assumption (medium): nobody can now check
  what those sessions ran.

**Another live session in the same worktree** isn't checked: `cg worktree remove` only clears the other sessions'
records (`runWorktreeRemove` in `cmd/worktree.go`). Today the question is the only guard. `cg active --json` already
lists other live sessions with their worktrees, but only with `--all` also those without a project
(`internal/session/active.go`).

**Submodules (probed):** `git status --ignored` doesn't show an ignored file inside a submodule. git refuses an unforced
removal of a worktree with submodules; a forced one deletes the file with no trace.

## Related issues

**Searched 2026-12-22:** all issues of this repository and cg-extensions by title, open and closed; text searches there
and in claude-marketplace (which holds the pull-request rules) for worktree, cleanup, branch, wrap and leftover, and
here also for squash, scratch, confirmation and `origin/session`; pull requests here for worktree, wrap, ignored and
squash.

| Issue | Relation | Here? |
|---|---|---|
| #261 the wrap asks about routine clean-up | Same phase, same question | **In** |
| #339 squash-merged worktree refused | Supplies the proof the rule needs | **In** |
| #113 backup branch never deleted | A leftover of the same wrap; now also shown to block the next backup | **In**, as its own pull request |
| #428 gaps in the holding folder | All in code this removes | Closed by this |
| #277, #360 (closed) | Agreed the current text for other repos' worktrees; #434 replaces it | History |
| #354 follow-ups of the external worktree work | One item says a guard for ignored files belongs in `cg worktree remove` itself, another that `--force` leaves a gap after the clean check | **Those two in** (parts 1 and 2); the rest out |
| #395 worktree prefixes in `.cg.json` aren't validated | A cloned workspace could steer which branch name cg builds, so part 3 doesn't build one from it | Out |
| #393 periodic review of a workspace | Finds what earlier sessions left. This item covers only the session that is ending | Out; builds on this |
| [claude-marketplace#67](https://github.com/mnemcik/claude-marketplace/issues/67) nobody removes a finished work item's branches and checkouts | Same aim for the pull-request roles, across sessions | Out; can use #339's check |
| #275 starting a fresh session takes five steps | One of them is confirming this removal | Out; that step disappears |
| #288 background mechanics bother the user | The general principle; this is one case | Out |
| #361 no exit criteria for wrap phases | "Worktree and branch are gone" is one such criterion | Out; must allow "kept, with a reason" |
| #358 code instead of agent steps | Direction followed here: cg proves, the wrap decides | Out |
| #216, #219 workspace text doesn't update with cg | Why an old wrap can meet a new cg (decision 5) | Out |
| #232 an idle open session counts as gone | Limits the check for another live session | Out |
| #422 a resumed session may not be tied to its worktree | Then the wrap may not find it; nothing is deleted by mistake | Out |
| [cg-extensions#93](https://github.com/mnemcik/cg-extensions/issues/93) finished tmux sessions keep running | Processes, not files | Out |

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Do the problems exist? | Yes, all four | Reproduced or read in the skill text, above |
| Is the expected behaviour right? | Yes | The owner's decisions on #434; for #261, cg already checks what the question asks |
| Are they still current? | Yes | Nothing on `main` changes them |
| Is it the right problem? | Yes | They are one question: what is proven safe to remove |

**Verdict:** valid

## Options

### Recommended — one rule, with the proof in cg

**The rule.** The wrap removes something without asking when it belongs to this session **and** nothing in it would be
lost. It asks, once, when something of this session's might matter. Everything else stays, and the summary says so.

| What | Goes without asking | Part of the one question | Stays, named in the summary |
|---|---|---|---|
| The session's own worktree and branch | Landed, nothing uncommitted, every ignored file decided | It has unclear ignored files | Not landed, uncommitted files, another live session uses it, or git would refuse (locked, or with submodules) |
| A worktree this session made in another repo | The same; "landed" includes a merged pull request | The same | The same; an open pull request, for example |
| A worktree another session made, or whose maker is unknown | Never | Never | Always; mentioned only when this session worked in it |
| A local branch this session made in another repo | Its pull request is merged and the branch has nothing newer | Never | Anything else |
| The backup branch of a pause | The work has landed and the backup is an earlier state of the same branch | Never | Anything else |
| Scratch files this session made | No further use, and the wrap can say what they were for | They might be useful, or may hold the only copy of a secret | – |
| Files the session didn't make, outside its worktrees | Never | Never | Untouched, not listed |
| Remote branches in other repos, background processes | Never | Never | As today: the first are the repo's own setting, the second are listed |

What changes for the user: a normal wrap ends **without a question**. The wrap asks only about what it can then remove,
which isn't so today; if a kept file first has to land through a pull request, the removal waits for that. The summary
says in plain words what went and what stayed and why, for example "Removed the working copy for `fix-login`; its
changes are in the main version" and "Kept the working copy for `new-report`: its pull request is still open".

**A worktree is this session's** when it is the one the session worked in, when `cg worktree list --session` shows it,
or when this conversation shows the command that created it. In every case the wrap first checks
`cg active --all --json`: a worktree that another session with state `live` has recorded stays.

**What can't be removed is found before the question,** so the user is never asked about files in a worktree that stays
anyway: not landed, uncommitted files, another live session, a lock, an initialised submodule, or an undecided path that
can't be named (below).

**A worktree cg can't address** (not at its `<repo>--<slug>` path) has no guard in cg. If it is this session's, the wrap
removes it with git, only when it has landed (its tip is on the landing branch, or its pull request is verified merged),
is clean, and holds no ignored file at all. Otherwise it stays, without a question: the one exception to the table.

**A merged local branch without a worktree** is deleted by the wrap with git, under the check it uses for worktrees
today: the pull request is `MERGED` and its last commit equals the branch's tip. If the branch is checked out in the
repo's main checkout, the wrap first switches to the default branch, only when that checkout has no uncommitted changes.

**In a pause,** worktrees stay, as today. Branches and scratch files follow the same rule; a scratch file the resumed
work may need has a further use, so it stays.

**Part 1: cg recognises a squash merge (#339).** `cg worktree remove` treats a branch as landed when its tip is an
ancestor of the landing branch (as today), **or** by the third rule measured above. A branch that touched no path isn't
recognised that way. For the rest there is `--merged-head <sha>`: the caller has verified that a pull request with this
last commit is merged, and cg accepts the branch only if its tip is exactly that commit. Neither skips the check for
uncommitted work, so the wrap no longer uses `--force` at all. cg names the commit that proved the landing. The refusal
keeps its wording (`unlanded commits on branch …`), because the wrap skill matches it.

**Part 2: ignored files are decided (#434), and the routine questions go (#261).** In cg:

- `cg worktree ignored [--repo <repo>] -- <slug>` lists the worktree's ignored paths with their class. It only reads,
  and doesn't depend on the branch being landed or the tree being clean.
- `cg worktree remove --check-ignored [--discard <path>]…` sorts again right before deleting, after every other check.
  With any undecided path it refuses (exit 2), lists those paths and deletes nothing. It also refuses a worktree with an
  initialised submodule, whose ignored files git doesn't list. `--force` overrides neither.
- A plain `cg worktree remove` still deletes ignored files, but now prints which ones.

| Class | Rule |
|---|---|
| Identical | Same path, type and content in the main checkout. Links are compared as links, never followed. |
| Recreatable | A directory with a valid [`CACHEDIR.TAG`](https://bford.info/cachedir/) (a regular file starting with the specified signature), `__pycache__`, `node_modules` beside a `package.json`, or a `.DS_Store` file. That is the whole list. |
| Undecided | Everything else, and anything cg can't read |

The list has one line per ignored path as git reports it, so a wholly ignored directory is one line. A directory that
isn't recreatable itself is sorted by its contents: it is undecided as soon as one entry is, and its line names a few of
those entries and how many more there are. `--discard` takes a line's path, so one argument decides a whole build
folder. A path with characters cg doesn't print can't be named that way, so its worktree stays. Names like `build`,
`dist`, `bin` or `tmp` are not in the table: they can hold anything. A recreatable directory isn't searched further:
what someone put inside `node_modules` goes with it.

The wrap does this after the session's own work has landed, so an unanswered question never holds that up. For each
undecided path in a worktree that can otherwise be removed:

1. **Clearly recreatable:** discard it without asking, but only if the wrap can name the command that made it (a build,
   install or test this session ran, or one the repo defines) and a look at the contents shows nothing else. A nested
   git repository, a note, data or a possible secret inside makes it unclear.
2. **Worth keeping, and it is clear where:** copy it there without asking, for example a finding into the workspace's
   notes, then discard the original. An identical file already there counts as saved. Never replace a different one,
   and never do this with a possible secret: that always joins the question.
3. **Everything else:** one question for the whole wrap, covering all worktrees and scratch files. Per file: what it
   seems to be, and a recommendation (delete, or keep and where). It names files and never shows a secret's value.
4. **No answer:** in a run with nobody there, or when the question isn't answered, the worktree or scratch file stays.
   The summary names it, the files and the reason.

The wrap only ever copies. An original goes only when cg deletes the whole worktree, so a worktree that stays is still
complete.

*The order:* land the session's work; find what can be removed; ask; copy what is kept; commit and land those copies
from the session's own worktree; leave it; remove the other repos' worktrees; remove the session's own last. In a
workspace that lands through pull requests, a copy hasn't landed until that pull request merges, so both worktrees stay
and the summary says so.

*Retiring the holding folder:* nothing is moved there any more, and the moving code is deleted. `--keep-ignored` stays
as a deprecated spelling of `--check-ignored`. cg updates itself, but the wrap skill changes only when a workspace runs
`cg sync`, so old skill text will call the new cg. With undecided files cg then refuses, says that the worktree is kept,
and points to `cg sync`. The old text keeps a worktree on a refusal it doesn't know, so the worktree stays until the
workspace is synced. If an old wrap asks anyway, its question lists the files, as today. Existing folders still expire
after 14 days, as promised; that code (about 60 lines) stays through the next major version, so that someone who
upgrades late doesn't keep an old folder, secrets included, for good.

**Part 3: the backup branch goes when the work has landed (#113).** When `cg worktree remove` removes a workspace's
session branch that has landed, it also deletes `origin/session/<slug>`, if that branch's last commit is one the local
branch once had (its tip, an ancestor of it, or an entry in its reflog, read before the local branch is deleted). Then
nobody else added to it. Work that a resumed session threw away on purpose, by resetting past it, goes too; cg prints
the deleted commit, so it can be restored while git still has it. The deletion is conditional on that exact commit
(`--force-with-lease`), so a push in between makes it fail. Anything else keeps the branch, and cg says so; a failure is
a warning, because the local removal already succeeded. cg deletes only the literal name `session/<slug>`, the one the
pause pushes, and never the landing branch; workspaces with another branch prefix aren't covered. It never happens with
`--force`, in other repos, or when the workspace lands locally.

- **Trade-off:** the wrap's own judgment decides some deletions of ignored and scratch files. For worktrees, cg
  guarantees only that nothing undecided or unnamed is deleted; for scratch files there is no such check. Leftovers the
  wrap may not remove stay until someone looks (#393), worktrees with submodules included.
- **Wrong choice when:** wraps mostly run with nobody there and leave unclear files; those worktrees then pile up.
- **Rabbit holes:** growing the fixed name table per ecosystem; judging a file by its age or size; patterns for
  `--discard`; asking GitHub from inside cg; cleaning up after other sessions.

### Alternative — the guard is the default

- **What:** as recommended, but a plain `cg worktree remove` also refuses for undecided files, without a flag.
- **Trade-off:** protects every caller, old wraps included. But a command that succeeds today starts to refuse, which
  can break scripts, so it probably has to wait for a major version.
- **Wrong choice when:** this should ship as a normal update, which reaches workspaces by itself.
- **Rabbit holes:** a flag to switch the guard off again.
- **Wins instead if:** the owner values that protection over the timing. It can also follow later in a major version.

### Alternative — skill text only (runner-up, smallest)

- **What:** no change to cg except deleting the holding folder. The wrap stops asking, lists ignored files itself, and
  verifies the merged pull request before `--force`, as it does today.
- **Trade-off:** least code, but nothing checks the decision: a file missed in the listing, or created after it, is
  deleted silently. `--force` stays in routine use, #339 stays open for everyone who doesn't use the wrap, and #113
  becomes a remote deletion done by an agent. All of it goes against the direction of #358.
- **Wrong choice when:** a missed file matters.
- **Rabbit holes:** shell commands that work on all three platforms.
- **Wins instead if:** the owner wants no new cg surface and accepts that risk.

### Alternative — one `cg` command does the whole clean-up

- **What:** a new command lists everything the session left with a verdict, and removes what is proven safe.
- **Trade-off:** most predictable, and also usable outside the wrap (#393). But cg doesn't know which branches or
  scratch files a session made, or which command made a build folder, so the wrap still has to judge those. By the
  sample above, all nine worktrees with ignored files would lead to a question instead of about five.
- **Wrong choice when:** the judgement is most of the work, as here.
- **Rabbit holes:** tracking every file and branch a session creates.
- **Wins instead if:** the owner doesn't want an agent to judge anything that gets deleted. It can also come later, on
  top of the recommended parts.

Doing nothing isn't credible: the owner has decided against the current behaviour, and #113 breaks a backup.

## Proposed split

| Pull request | Issues | Content | Size | Needs |
|---|---|---|---|---|
| 1 | Fixes #339 | Squash merges recognised, `--merged-head`; the wrap stops using `--force` | M | – |
| 2 | Part of #434 | cg lists and guards ignored files (`ignored`, `--check-ignored`, `--discard`); a plain removal prints what it deletes | M | – |
| 3 | Fixes #434 and #261; #428 is closed with it | The rule above in the wrap; the holding folder retired | M | 1, 2 |
| 4 | Fixes #113 | Backup branch deleted | S | 1 |

Pull request 1 is part 1 above, 2 and 3 are part 2, and 4 is part 3.

1 and 2 only add to cg, so the current wrap keeps working, questions and holding folder included, until 3. The wrap
changes in one step: without the guard, removing the session's own worktree without a question would delete ignored
files with nobody told, and the holding folder can't go while the wrap's text relies on it. 4 can go any time after 1.

## Acceptance criteria

**Part 1** (each a test):

- WHEN a branch was squash-merged and the tree is clean, THEN `cg worktree remove` removes worktree and branch without
  `--force` and names the commit that proved it, also when the landing branch has since changed the same files.
- WHEN such a branch has a commit made after the merge that changes a file, THEN it exits 2 as today.
- WHEN the landed version differs from the branch in any path, whitespace or file mode included, THEN it exits 2.
- WHEN such a worktree has uncommitted or untracked files, THEN it exits 2 and names them.
- WHEN a commit made after the merge only puts a file back as it was before the branch, THEN it exits 2.
- WHEN the branch added a file and deleted it again before the merge, THEN it still counts as landed.
- WHEN the branch has commits that touch no path, THEN it exits 2.
- WHEN `--merged-head` equals the branch's tip, THEN the branch counts as landed; WHEN it differs, THEN cg exits 2.
- **Unchanged:** a branch whose tip is an ancestor; `--force`; the order and exit codes of the other refusals.

**Part 2, cg** (each a test):

- WHEN `cg worktree ignored` runs, on a branch with unlanded commits or a dirty tree too, THEN it prints every ignored
  path with its class and changes nothing; with none it prints nothing. A path that can't be named with `--discard` is
  marked.
- WHEN every ignored path is identical, recreatable or named with `--discard`, or there is none, THEN `--check-ignored`
  removes the worktree and prints what it deleted and why.
- WHEN at least one path is undecided, THEN it exits 2, lists every undecided path, and worktree, branch and files are
  untouched, with `--force` too.
- WHEN a file in a directory differs from the main checkout or is missing there, THEN that directory is undecided and
  its line names such files, up to a limit, and the number of those not shown.
- WHEN a build folder with many files is named with one `--discard`, THEN the whole folder is decided.
- WHEN a link points into the main checkout but isn't the same link there, THEN it is undecided.
- WHEN a directory has one of the ambiguous names (`build`, `dist`, `bin`, `tmp`) and no cache tag, THEN it is sorted by
  its contents.
- WHEN a `CACHEDIR.TAG` is a link or lacks the signature, THEN it counts for nothing.
- WHEN an ignored file appears after the listing, outside a directory already discarded, THEN the removal refuses.
- WHEN the worktree has an initialised submodule, THEN `--check-ignored` refuses, with `--force` too.
- WHEN a path can't be read or compared, THEN it is undecided.
- WHEN the repository is bare, THEN nothing counts as identical.
- WHEN `--discard` names a path that isn't a listed ignored path, THEN cg refuses and deletes nothing.
- (Pull request 3) WHEN `--keep-ignored` is used, THEN it behaves as `--check-ignored`, says it is deprecated, and
  creates no holding folder; its refusal says that the worktree is kept and names `cg sync`.
- WHEN a plain `cg worktree remove` deletes ignored files, THEN it prints their paths.
- WHEN a holding folder from an earlier version is older than 14 days, THEN `create` and `remove` still delete it.
- **Unchanged:** what a plain `cg worktree remove` accepts and deletes, apart from part 1.

**Part 2, `/wrap`** (manual check in throwaway repositories, one run each):

- WHEN the session's work has landed and nothing unclear is left, THEN its own worktree, its merged branches and its
  finished scratch files go without a question, and the summary says so in plain words.
- WHEN a worktree holds only output of a build the session ran, THEN it is removed without a question; WHEN that folder
  also holds a note or a nested git repository, THEN it is part of the question.
- WHEN a worktree holds a note whose place is clear, THEN the note is copied there, committed and landed before the
  removal, and the summary says so.
- WHEN the place already has a different file of that name, or the file may be a secret, THEN it is part of the
  question.
- WHEN the session's own worktree, another repo's worktree and a scratch file all hold something unclear, THEN there is
  one question, with a recommendation per file.
- WHEN a pull request is still open, or a worktree has uncommitted files, THEN the worktree stays without a question,
  and the summary says why.
- WHEN another live session has recorded the worktree, with or without a project, or the session can't tell who made it,
  THEN it stays.
- WHEN a worktree is locked or has a submodule, and holds unclear files, THEN it stays and isn't part of the question;
  the same WHEN one of its undecided paths has characters cg doesn't print.
- WHEN a worktree isn't at a path cg can address, THEN it goes only if it has landed, is clean and holds no ignored
  file.
- WHEN a merged branch has a commit newer than its pull request, THEN it stays, and the summary says why.
- WHEN the workspace lands through pull requests and a note was copied into it, THEN both worktrees stay until that pull
  request merges.
- WHEN a merged branch is checked out in a main checkout with uncommitted changes, THEN the branch stays and nothing is
  switched.
- WHEN a scratch file wasn't made by the session, THEN it is neither deleted nor asked about.
- WHEN nobody answers, THEN the session's own work is already landed, everything unclear stays complete, and the summary
  names it and the reason.
- WHEN the session is paused, THEN a scratch file the resumed work may need stays.
- **Unchanged:** a pause keeps every worktree; background processes are listed, not stopped.

**Part 3** (each a test):

- WHEN a paused project is resumed, landed and its worktree removed, THEN `origin/session/<slug>` is gone, and the next
  pause of that project can push its backup. Exception: with no reflog entry left (expired after a long pause, or
  switched off), it stays and cg says so.
- WHEN the backup is deleted, THEN cg prints its last commit.
- WHEN the workspace configures another branch prefix, THEN no branch but `session/<slug>` is ever deleted remotely.
- WHEN the backup has a commit the local branch never had, or gets one just before the deletion, THEN it stays and cg
  says so.
- WHEN the remote can't be reached or refuses the deletion, THEN the local removal still succeeds, with a warning.
- WHEN `--force` discards unlanded commits, THEN the backup stays.
- WHEN the repository isn't the workspace, or it lands locally, THEN no remote branch is touched.

**Change size:** L in total, as #434 was triaged: confirmed. The four pull requests are M, M, M and
S; #339 was triaged M: confirmed.

## Hidden constraints

- **Reversibility:** a decided deletion is final; there is no 14-day net any more. A deleted branch can be restored from
  its commit while git still has it, so the summary names the commit.
- **Failure midway:** neither cg nor the wrap moves anything, so when git refuses, or cg is killed before the deletion,
  the files are still in place. When git fails partway through deleting, some are gone, but only files already decided
  on.
- **Another live session:** the check sees only sessions of the same workspace, and an open session that was idle for
  hours can count as gone (#232). It would then lose a worktree that has landed and is clean, not any work.
- **What a squash merge drops:** the single commits and their messages, as today.
- **A cache tag can be wrong:** the specification calls it a hint. Accepted, because writing the tag is a deliberate
  statement that the contents are disposable, and the summary names what was deleted.
- **Remaining race:** a file added inside a directory after that directory was decided on is deleted with it.
- **Security:** secrets get no second copy unless the user chooses one. File, branch and path names are data, as the
  skill already says. Deleting a remote branch is new for cg; the exact-commit condition and the limit to its own
  `session/<slug>` name keep it to branches the workspace's sessions pushed.
- **Backups made before this ships:** existing leftover backup branches can't be tied to a local branch any more, so
  they stay and still block the next backup of that project. They need one clean-up by hand (or #393).
- **Long path lists:** Windows limits a command line, so cg compares path lists itself instead of passing them to git.
- **Performance:** the landing check looks only at commits that touched the branch's files, and only when the quick
  check fails. Comparing ignored files reads at most those that also exist in the main checkout.
- **Platforms:** comparing ignored files must not depend on mode bits. The platform-specific move files disappear.
- **Other users:** the wrap skill shows as drifted on `cg sync` where it was edited. A new skill with an old cg gets an
  unknown-flag error, and the worktree stays.

**#428 until then:** none of its open gaps is worth fixing separately, because all sit in the moving code that pull
request 3 deletes. The only one that can lose files is an interrupted move, which needs cg to be killed at that moment;
a folder left by one still expires, because its name doesn't show it. #428 can be closed when pull request 3 merges.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | The rule: what goes without asking, what is asked about, what stays? | As in the table under "Recommended". New compared with today: no question for the session's own worktree, for merged branches, or for a worktree that can't be removed anyway. | open |
| 2 | Who may call an ignored file clearly recreatable? | cg by its fixed rules, and the wrap when it can name the command that made it. Alternative: cg alone, with a question in most wraps that have ignored files. | open |
| 3 | May the wrap save a file worth keeping to its place without asking? | Yes, when the place is clear, nothing is replaced and it can't be a secret. Alternative: always part of the question. | open |
| 4 | May the wrap delete scratch files without asking? | Yes, those this session made and that have no further use. Alternative: always part of the question; then many wraps still end with one. | open |
| 5 | What does the new cg do when an unsynced wrap skill still uses `--keep-ignored`? | Refuse when a file is undecided; the worktree stays until the workspace is synced, and nothing is lost. Alternative: keep moving files until the next major version; smoother for those workspaces, but the holding folder and its gaps live on until then. | open |
| 6 | What happens to existing holding folders? | They expire after 14 days as promised. | open |
| 7 | Does #113 belong here? | Yes, as its own pull request: same wrap, and the leftover blocks the next backup. | open |
| 8 | The split into four pull requests, as proposed, and closing #428 with the third? | Yes. | open |
| 9 | Should a plain `cg worktree remove` refuse for undecided ignored files too? | Not now: it prints what it deletes. Alternative: refuse by default, probably in a major version. | open |

The earlier question whether the workspace's own session worktree is covered is settled by the owner's answer: it is.

## Review

Independent review by a fresh reviewer per round, 2026-12-22. It also checked the search for related issues.

- **Round 1** (whole document, content `1405e142`): 1 blocker, 8 should-fix, 3 nits, all fixed. The first squash-merge
  rule could have lost a commit made after the merge that puts a file back; the corrected rule was measured again.
  #354 and #395 were missing from the related issues.
- **Round 2** (changes, content `27a903da`): 1 should-fix, 3 nits, all fixed.
- **Round 3** (changes, content `9ace15e8`): clean, 1 nit. After it, only that nit's wording (worktrees cg can't
  address, and the mark for paths that can't be named), this section and the verdict changed.
- **Not verified by the reviewers:** the measurements, the survey of worktrees and the reproductions, which the author
  ran.

The earlier analysis of #434 alone had five rounds of its own.

## Verdict

**Proceed**, once the open decisions are answered. A spec and a plan come next; nothing is implemented before they are
agreed.

## Q→A log

- **2026-12-22, owner** ([answer](https://github.com/mnemcik/consigliere/issues/434#issuecomment-7966754441)): the
  approach for #434 alone isn't agreed yet. First one combined analysis of what the wrap may clean up by itself and what
  it must ask about, covering #434, #261 and #339, deciding whether #113 belongs, and proposing the split into pull
  requests. The six earlier decisions are asked again as part of it.
