---
title: "Analysis — decide on a removed worktree's ignored files during the wrap"
created: 2026-12-22
item: "https://github.com/mnemcik/consigliere/issues/434"
depth: full
change_size: L
verdict: proceed
---

# Analysis — decide on a removed worktree's ignored files during the wrap (#434)

Written against `main` at `3f4815a` (v2.6.1); code references are to that commit.

## Question

When `/wrap` removes a finished worktree of an external repo, its git-ignored files are moved to a holding folder and
deleted 14 days later. Nobody decides whether they matter, at the one moment when somebody knows. The owner decided
**that** the decision moves into the wrap and the holding folder goes; this is a "how" item: who sorts the files, by
which rule, and how the holding folder is retired without breaking workspaces that still use it.

## Current state (evidence)

- `/wrap` Phase 8 removes, without asking, a worktree this session recorded, that is clean and whose pull request is
  verified merged, with `cg worktree remove --keep-ignored` (`templates/skills/wrap/SKILL.md`, "Session worktrees of
  external repos", step 2). For any other external worktree it asks, and lists the ignored files the removal deletes
  (step 3).
- `--keep-ignored` moves every ignored path to `<config root>/kept-worktree-files/…` after all other checks and right
  before the deletion (`keepIgnored` in `cmd/worktree.go`; hook point `Before` in `internal/worktree/remove.go`), and
  moves them back when git then refuses. Every `cg worktree create` and `remove` deletes folders older than 14 days
  (`pruneKeptFiles`).
- Without the flag, `cg worktree remove` deletes ignored files and says nothing about them.
- The move, the copy fallback, the move back and the expiry are `internal/keptfiles`: about 530 lines with a file per
  platform, plus about 880 lines of tests. It first shipped in v2.6.0 (2026-12-18), so few holding folders can exist.

**Current / expected / unchanged**

| | |
|---|---|
| Current | Every ignored file is moved away; the clean-up decides 14 days later. |
| Expected | Each ignored file is deleted, put where it belongs, or asked about, before the worktree goes. |
| Unchanged | No question for a worktree with only build output. The clean and merged checks. `cg worktree remove` without the flag. |

**What real worktrees hold.** I compared the ignored files of the linked worktrees on one development machine with
their main checkouts (read-only). Nine worktrees of external repos held any; most held none. Of those nine:

- **None** had only files identical to the main checkout, and no ignored path in them was identical to its
  counterpart there. Eight had a path that also exists in the main checkout with other content.
- **None** held a directory with a cache tag (`CACHEDIR.TAG`, below).
- Four held Python bytecode caches, always beside something else. The rest were tool-specific build folders, scratch
  folders, editor state and small tool-written state files.

So rules that cg can check alone would have settled none of the nine completely. Someone who knows what the session
ran has to judge the rest. By kind of content, four of the nine held only tool-made build
folders, which a wrap that ran the tool could delete without a question; the other five also held scratch, state or editor files and would lead to one. That split is
an assumption (medium): nobody can now check what those sessions ran. The sample is small, from one machine, and holds
only worktrees that still exist.

**Submodules (probed, git 2.54).** `git status --ignored` in the superproject doesn't show an ignored file inside a
submodule. An unforced removal is refused by git; a forced one, which the wrap uses after a squash merge, deletes the
file with no trace. This gap exists today and is documented (`docs/cg-subcommands.md`).

**Recon checked:** the wrap skill, `cmd/worktree.go`, `internal/worktree`, `internal/keptfiles`, `internal/gitx`, docs;
the #277 and #360 specs and the owner's decisions on #277; #428 with its unagreed analysis (gaps confirmed there);
related open issues #339, #358, #393. External: the
[Cache Directory Tagging Specification](https://bford.info/cachedir/) (v0.6), a marker file by which a tool declares a
directory's contents regenerable. No existing extension or tool that decides this was found in the repo.

## Validity

| Question | Answer | Evidence |
|---|---|---|
| Does the problem exist? | Yes | The move is unconditional and the expiry looks only at the folder's name. |
| Is the expected behaviour right? | Yes | The owner decided it on the issue; it replaces the text agreed on #277. |
| Is it still current? | Yes | Nothing on `main` after v2.6.0 changes it; #428 was turned down in its favour. |
| Is it the right problem? | Yes | #428 repairs the holding folder; this removes the need for it. |

**Verdict:** valid

## Options

### Recommended — cg lists and guards; the wrap decides

**In cg, two parts:**

- `cg worktree ignored [--repo <repo>] -- <slug>` lists the worktree's ignored paths with their class. It only reads,
  and doesn't depend on the branch being landed or the tree being clean.
- `cg worktree remove --check-ignored [--discard <path>]…` sorts again right before deleting, after every other check.
  With any undecided path it refuses (exit 2), lists those paths and deletes nothing. `--force` doesn't override it.

| Class | Rule |
|---|---|
| Identical | Same path, type and content in the main checkout. Links are compared as links, never followed. |
| Recreatable | A directory with a valid `CACHEDIR.TAG` (a regular file starting with the specified signature), `__pycache__`, `node_modules` beside a `package.json`, or a `.DS_Store` file. That is the whole list. |
| Undecided | Everything else, ignored files in submodules included, and anything cg can't read |

The list has one line per ignored path as git reports it, so a wholly ignored directory is one line. A directory that
isn't recreatable itself is sorted by its contents: it is undecided as soon as one entry is, and its line names a few of
those entries as detail and says how many more there are. An ignored file in a submodule gets its own line, with its
path from the worktree's root. `--discard` takes a line's path, so one argument decides a whole build folder. Names like
`build`, `dist`, `bin` or `tmp` are not in the table: they can hold anything.

**In `/wrap`**, in the clean-up phase, once the session's own work is committed and landed, so that an unanswered question
never holds that up. The wrap first picks the external worktrees whose removal can succeed: clean, and either landed, or
recorded for this session with a pull request verified merged (today's step 2). The others stay as they are,
with their files untouched, and the summary says why. Then it lists the ignored files of the picked ones, and for each
undecided path:

1. **Clearly recreatable:** discard it without asking, but only if the wrap can name the command that made it (a build,
   install or test this session ran, or one the repo defines) and a look at the contents shows nothing else. A nested
   git repository, a note, data or a possible secret inside makes it unclear.
2. **Worth keeping, and it is clear where:** copy it there without asking, for example a finding into the workspace's
   notes, then discard the original. An identical file already there counts as saved. Never replace a different one,
   and never do this with a possible secret: that always joins the question.
3. **Everything else:** one question for the whole wrap, covering all worktrees. Per file: what it seems to be, and a
   recommendation (delete, or keep and where).
4. **No answer:** in a run with nobody there, or when the question isn't answered, the worktree stays. The summary
   names it, the files and the reason.

The wrap only ever copies. An original goes only when cg deletes the whole worktree, so a worktree that stays, for
whatever reason, is still complete. A copy that went into the workspace is committed and landed before the worktree it
came from, and the session's own, are removed. A worktree the wrap must ask about anyway (today's step 3) joins the same
question and is removed without `--force`, as today.

The removal uses `--check-ignored` and one `--discard` per path decided on. After a squash merge, `--force` is added
under the same conditions as today (merge verified, tree clean, branch unchanged). A path that turns up only at the
removal makes cg refuse, and the worktree stays.

**Retiring the holding folder:** nothing is moved there any more, and the moving code is deleted.

- `--keep-ignored` stays as a deprecated spelling of `--check-ignored`. cg updates itself, but the wrap skill changes
  only when a workspace runs `cg sync`, so old skill text will call the new cg. Nothing is lost then, but the old text
  copes only partly: it asks, and after a squash merge the removal it then offers is refused, so the worktree stays
  until the workspace is synced. It may also mention a holding folder that doesn't exist. Decision 4 has the
  alternative.
- Existing folders still expire after 14 days, as promised. The expiry code (about 60 lines) stays through the next
  major version, so that someone who upgrades late doesn't keep an old folder, secrets included, for good.

- **Trade-off:** more questions than today, whenever a file is neither provably nor evidently recreatable. The wrap's
  own judgment decides some deletions; cg guarantees only that nothing undecided or unnamed is deleted.
- **Wrong choice when:** wraps mostly run with nobody there; worktrees then stay until someone returns.
- **Rabbit holes:** growing the fixed name table per ecosystem; judging a file by its age or size; patterns for
  `--discard`.

### Alternative — skill text only (runner-up, smallest)

- **What:** the wrap lists ignored files itself, decides, then runs the plain `cg worktree remove`. The holding folder
  code is deleted.
- **Trade-off:** least code, but nothing checks the decision: a file missed in the listing, or created after it, is
  deleted silently. The comparison with the main checkout becomes agent work, against the direction of #358.
- **Wrong choice when:** a missed file matters.
- **Rabbit holes:** shell comparison commands that work on all three platforms.
- **Wins instead if:** the owner wants no new cg surface and accepts that risk.

### Alternative — cg decides alone

- **What:** only the identical and recreatable classes are deleted; everything else is asked.
- **Trade-off:** fully predictable, but in the sample above all nine worktrees would have led to a question
  instead of an estimated five, against "no question for a worktree that only has build output".
- **Wrong choice when:** projects build into ordinary folder names, which is common.
- **Rabbit holes:** a configurable name list per repo to win those cases back.
- **Wins instead if:** the owner doesn't want an agent to judge what is recreatable.

Doing nothing isn't credible: the owner has decided against the current behaviour.

## Acceptance criteria

cg (each a test):

- WHEN `cg worktree ignored` runs, on a branch with unlanded commits or a dirty tree too, THEN it prints every ignored
  path with its class and changes nothing; with none it prints nothing.
- WHEN every ignored path is identical, recreatable or named with `--discard`, or there is none, THEN `--check-ignored`
  removes the worktree and prints what it deleted and why.
- WHEN at least one path is undecided, THEN it exits 2, lists every undecided path, and worktree, branch and files are
  untouched, with `--force` too.
- WHEN a file in a directory differs from the main checkout or is missing there, THEN that directory is undecided and
  its line names such files, up to a limit, and the number of those not shown.
- WHEN a build folder with many files is named with one `--discard`, THEN the whole folder is decided.
- WHEN a link points into the main checkout but isn't the same link there, THEN it is undecided.
- WHEN a directory has one of the ambiguous names (`build`, `dist`, `bin`, `tmp`) and no cache tag, THEN it is sorted
  by its contents.
- WHEN a `CACHEDIR.TAG` is a link or lacks the signature, THEN it counts for nothing.
- WHEN an ignored file appears after the listing, outside a directory already discarded, THEN the removal refuses.
- WHEN a submodule holds an ignored file, or a path can't be read or compared, THEN it is undecided.
- WHEN the repository is bare, THEN nothing counts as identical.
- WHEN `--discard` names a path that isn't a listed ignored path, THEN cg refuses and deletes nothing.
- WHEN `--keep-ignored` is used, THEN it behaves as `--check-ignored`, says it is deprecated, and creates no holding
  folder.
- WHEN a holding folder from an earlier version is older than 14 days, THEN `create` and `remove` still delete it.
- **Unchanged:** `cg worktree remove` without the flag; the order and exit codes of the other refusals.

`/wrap` (manual check in a throwaway repo, one run each):

- WHEN the worktree holds only output of a build the session ran, THEN it is removed without a question.
- WHEN that build folder also holds a note or a nested git repository, THEN it is part of the question.
- WHEN a worktree holds a note whose place is clear, THEN the note is copied there, committed and landed, and the
  summary says so.
- WHEN the place already has a different file of that name, or the file may be a secret, THEN it is part of the
  question.
- WHEN several removable worktrees hold unclear files, one of them landed but not recorded for this session,
  THEN there is one question, with a recommendation per file.
- WHEN a worktree's pull request is still open, THEN the worktree stays, its files are untouched and not asked about,
  and the summary says so.
- WHEN the user answers and the pull request was squash-merged, THEN the worktree is removed as answered.
- WHEN a worktree holds such a note and an unclear file, and nobody answers, THEN the worktree stays with both files.
- WHEN nobody answers, THEN the session's own work is already landed, the worktree stays, and the summary names it, the
  files and the reason.

**Change size:** L: new behaviour in cg and in the wrap, plus retiring a shipped feature; confirmed. It fits in one
pull request: most of the diff is deleted code, and a cg half without the skill half would leave the skill's text
wrong.

## Hidden constraints

- **Reversibility:** a decided deletion is final; there is no 14-day net any more. That is the point of the change,
  and why cg refuses by default.
- **Failure midway:** neither cg nor the wrap moves anything, so when git refuses, or cg is killed before the deletion,
  the files are still in place. When git fails partway through deleting, some are gone, but only files already decided
  on.
- **A cache tag can be wrong:** the specification calls it a hint. A tool or person that tags a directory holding real
  work would lose that work. Accepted, because writing the tag is a deliberate statement that the contents are
  disposable, and the summary names what was deleted.
- **Remaining race:** a file added inside a directory after that directory was decided on is deleted with it.
- **Security:** secrets get no second copy on disk unless the user chooses one. The question names files, never shows
  their contents. File names are data, as the skill already says.
- **Performance:** comparing reads at most the ignored files that also exist in the main checkout, and stops at the
  first difference.
- **Platforms:** comparing must not depend on mode bits. The three platform-specific move files disappear.
- **Main checkout:** a bare repository has none, so nothing counts as identical there.
- **Worktrees left behind:** the session's record of them ends with the wrap, so only `cg worktree list --repo` still
  shows them. Noticing them later belongs to #393.
- **Other users:** the wrap skill shows as drifted on `cg sync` where it was edited. Old skill with new cg asks; new
  skill with old cg gets an unknown-flag error, and the worktree stays.

**#428 until then:** none of its open gaps is worth fixing separately, because all sit in the moving code that this
change deletes:

| #428 item | Until this ships | After |
|---|---|---|
| 3 directory modes on moving back | Cosmetic | Gone |
| 4 interrupted move leaves no record | Can lose files after 14 days; needs cg to be killed mid-move | Gone for new removals. A folder left by an earlier interrupted move still expires; accepted, as its name doesn't show that it is one. |
| 5 another worktree at the same path | Needs git to refuse and a swap in the same moment | Gone |
| 6 backslash in a path on Windows | Nothing lost; git never prints such a path | Gone |
| 7 holding folder checked and used separately | Needs a process that can already write the user's config folder | Gone |

#428 can be closed when this merges.

## Open decisions

| # | Decision | Recommended answer | Status |
|---|---|---|---|
| 1 | Who may call a file clearly recreatable? | cg by its fixed rules, and the wrap when it can name the command that made it. Alternative: cg alone, with a question in most wraps that have ignored files. | open |
| 2 | May the wrap save a file worth keeping to its place without asking? | Yes, when the place is clear, nothing is replaced and it can't be a secret. Alternative: always part of the question. | open |
| 3 | Does this also cover the workspace's own session worktree, whose removal deletes ignored files without listing them? | Not here; file it as its own issue. #434 is about external worktrees. | open |
| 4 | What does the new cg do when an unsynced wrap skill still uses `--keep-ignored`? | Refuse and leave the worktree, as described above. Alternative: keep moving files for `--keep-ignored` until the next major version; smoother for those workspaces, but the holding folder and its gaps (#428) live on until then. | open |
| 5 | What happens to existing holding folders? | They expire after 14 days as promised. | open |
| 6 | Close #428 when this merges? | Yes. | open |

## Review

Independent review by a fresh reviewer per round, 2026-12-22; round 1 covered the whole document, later rounds the
changes. The last round, on content `92b4932b`, was clean; only this section, the verdict and one line break changed
after it.

- **Round 1:** 2 blockers, 5 should-fix, 2 nits, all fixed. The wrap needed a list without attempting the removal, and
  the claim that old skill text copes with the new cg was wrong after a squash merge (now decision 4).
- **Rounds 2 to 4:** 5 should-fix, 3 nits, all fixed. Most came from the wrap moving files out of a worktree that might
  stay; it now copies only.
- **Round 5:** no findings.
- **Not verified by the reviewers:** the sample of nine worktrees and the submodule probe, which the author ran.

## Verdict

**Proceed**, once the open decisions are answered. A spec and a plan come next; nothing is implemented before they are
agreed.

## Q→A log

None yet.
