# Spec — framework content follows cg's updates by itself (#219)

Implements the owner's [answers](https://github.com/mnemcik/consigliere/issues/219#issuecomment-8265961241) on
[analysis.md](analysis.md): all five as recommended. [plan.md](plan.md) says how it is delivered: two pull requests. Where this
spec settles something the analysis left open, or changes it, it is listed under [Changes since the
analysis](#changes-since-the-analysis).

## Terms

- **Part:** one piece of framework content that `cg sync` handles: a section of `CLAUDE.md`, a note, or a file under
  `.claude/`. **Pending:** a part that `cg sync` lists as updatable or new.
- **Main checkout:** the workspace's folder in the repository's main worktree, also when the session runs in another
  worktree. Without git, the workspace's folder. Where cg can't confirm it, as for a submodule or a separate git folder
  (the check that renames make), the session's folder stands for it in R3 to R8, and R9 applies.
- **Link:** a symbolic link or a submodule inside the workspace; the rules treat both alike. A workspace that is itself in a
  submodule is R9's case, one reached through a symbolic link is R22's.
- **Landing tip:** the last commit of the landing branch: `origin/<branch>`, or the local branch when landing is local.
- **The run:** the detached process that updates. **The update:** the commit it lands.
- **The workspace** is always the session's own, found as the pull finds it: `CG_WORKSPACE`, or the folder Claude Code
  was started in. Never the current folder's: a repository cloned from someone else can carry a `.cg.json` of its own.
- **Older, same, newer, unknown:** as `syncpkg.CompareVersions` says of the running cg.

## Switching it off

- **R1** On by default, in existing workspaces too. `"sync": {"auto": false}` in `.cg.json` switches it off for everyone
  who shares the workspace, and so does any other value than `true`; `CONSIGLIERE_NO_AUTO_SYNC=1` for one machine.
  Then nothing runs and nothing of this spec is said, except a record (R19) of an update that has landed. `cg sync` works as before.
- **R2** Session start and session end read `sync.auto` in the main checkout. The run reads it there and at the landing
  tip; `false` in either is enough.

## What session start does

After the pull and after the renames, by the version and the files on disk in the main checkout, the first that applies:

- **R3** Nothing: switched off; `.cg.json` can't be read (said already, as today); cg's version is the same or unknown;
  no manifest, unless cg is older; a bare repository.
- **R4** cg is older: one line says that this cg is older than the one that last updated the workspace, and to run `cg
  update`.
- **R5** The manifest can't be read: one line says so, and that `cg sync` says why.
- **R6** cg is newer and nothing is pending: nothing. A version number alone is never raised.
- **R7** The manifest at the landing tip has cg's version or a newer one: nothing. The main checkout is only behind.
- **R8** cg is newer, something is pending, and one of these holds: another major version; landing by pull request; no
  git; the landing branch has no commit; the manifest, `.cg.json` or a managed file is on disk but not at the landing
  tip (one below a link that is committed there counts as there: R13). Whether it lands by pull request is what the
  `.cg.json` at the landing tip says, where there is one. Where `worktree.landingStrategy` or `worktree.landingBranch`
  there differ from the main checkout's and it doesn't ask for pull requests, nothing runs and nothing is said: the
  update comes once the main checkout has the new settings. In the cases that apply, Claude is asked to offer the user
  the update with `/cg-sync`: the text says why cg doesn't do it by itself, and to look first for an open pull request
  that changes `.cg/manifest.json`, and not to offer then.
- **R9** Nothing runs, and that is said as a failure (R17), when landing is by a push and the landing branch here has
  commits that `origin` doesn't have, or when cg can't confirm where the main checkout is.
- **R10** Otherwise it starts the run and waits up to 5 seconds for it, within the time limit the hook has for renames
  and updates together. If the update lands in that time, this start shows the line (R19). If the run goes on and a
  section of `CLAUDE.md` is pending, Claude is told that the instructions are being updated, and to read `CLAUDE.md` in
  the main checkout again before it relies on a rule in it.

R4, R5 and R8 follow from the state alone, so they are said at every start while it lasts.

## What session end does

- **R11** It starts the run, without waiting, when all of these hold: not switched off; cg is newer, within the same
  major version; landing is local; git doesn't sign commits (`commit.gpgSign`); the session didn't end by `/clear` or
  `/resume`. It decides this from `.cg.json`, the manifest and git's settings, and leaves the rest to the run. It prints
  nothing. Releasing the session's claim comes first.

## The run

- **R12** It takes the workspace's lock, the one that renames, landings and `cg sync --apply` take, then checks R1 to R9
  again. It ends where one of them applies, without a word except for R9, and also without a word where it can't get the
  lock within its waiting time. After every fetch, and each time it starts again (R16), it also compares at the landing
  tip: it goes on only while cg is newer than the tip, within the same major version, something is pending there (for
  linked parts, as R13 says), `sync.auto` doesn't switch it off, and `worktree.landingStrategy` and
  `worktree.landingBranch` say the same as in the main checkout. So it never puts older content in place of newer. It ends
  after 10 minutes at the latest. It starts no background update of cg.
- **R13** It reads from the landing tip, after a fetch where landing is by a push, into a temporary folder of its own,
  and runs there what `cg sync --apply` runs. It follows no link there. A part that is, or is below, a link at the
  landing tip is judged by what `cg sync` says of it in the main checkout: if it is pending, R15 applies; else it stays
  as it is, and counts as edited only if `cg sync` says so. The new files become one commit on the landing tip. It
  creates no worktree and no branch. Of the files that a sync compares or changes, cg reads no device, no pipe and
  nothing over 16 MiB, in the run, at session start and in `cg sync`: a note, skill or hook that is one counts as
  edited, and the sync fails when `.cg.json`, the manifest, `CLAUDE.md` or `.gitattributes` is one. `cg sync` also
  fails when `.claude/settings.json` is one or `.gitignore` is too big; the run changes neither, and then counts no
  hooks that aren't wired. `cg sync --apply` stops at a note that is there but can't be read, instead of writing over
  it, and a script over 16 MiB keeps its line endings.
- **R14** The commit holds:
  - every pending part, the manifest, and `version` in `.cg.json`;
  - cg's block in `.gitattributes`, when it is missing or old, so that scripts stay LF on Windows;
  - nothing else. `settings.json` and `.gitignore` stay as they are. Parts that are edited, removed or no longer shipped
    stay as they are.

  Hook scripts are executable in the commit on every system. Its title is `chore: update cg's instructions to v<to>`, and its message ends
  with the trailer `Cg-Auto-Sync: v<to>`. It is signed when git is set to sign.
- **R15** Nothing lands, and nothing is pushed, when:
  - a file the commit changes has changes in the main checkout that aren't committed, staged or not, also ones that git
    is told not to show; or a file that git doesn't track, ignored or not, is where a new one goes. The same holds for
    another worktree that has the landing branch checked out;
  - `CLAUDE.md`, the manifest, `.cg.json`, `.gitattributes` or a pending part is, or is below, a link at the landing
    tip;
  - cg can't confirm where the main checkout is, checked again;
  - git stores one of the files it reads in another form (the attributes `filter` or `working-tree-encoding`);
  - on Windows, a file that cg reads in the main checkout is a link to another machine. Session start doesn't follow it,
    because a lookup there can take long, and says that the update has to be made with `/cg-sync`.
- **R16** It lands as `cg migrate names --apply` does, locally or by a push, and never merges or rebases. When the
  landing branch moved, it starts again from R13, a few times at most.

## Failures

- **R17** A run that fails changes nothing on the landing branch or in the main checkout. The one exception is a push
  whose result couldn't be read: the message then says that the update may have landed. Every later start tries again. A
  failure is said at the next start, unless the last one said had the same reason and the same cg version. The message
  says what is in the way, by kind, and what the user can do about it. When an update has worked, or a start finds the
  same version, nothing pending or an update at the landing tip (after a manual sync, for example), what was said is
  forgotten, and a failure not said yet is dropped. Only "may have landed" is still said, once. A run that was killed
  leaves no reason, so nothing is said about it.
- **R18** What is remembered for R17 is one file in the shared git folder, `cg-auto-sync.json`. It is read without
  following a link, up to a fixed size; one that isn't valid counts as empty.

## The line

- **R19** After landing, the run writes a notice about the commit (#217). A session start shows it once the main
  checkout has the commit.
  - **For the user:** `cg updated this workspace's instructions to v2.17.0.` If something was left: `3 parts you edited
    stay as they are, and 1 hook isn't in settings.json; cg sync lists them.` Hooks aren't counted when `settings.json`
    isn't in the commit or isn't valid.
  - **For Claude:** the same; the commit; to read `CLAUDE.md` in the main checkout again, when a section changed; and
    how to take the update back if the user asks: `git revert <commit>`, then `sync.auto: false`, or the next start
    applies it again.
- **R20** When sections changed, the text for Claude names them and asks it to compare them once with the user's own
  rules, and to raise a contradiction with the user.
- **R21** A notice that replaces one that wasn't shown yet takes over its changed sections and its commit, so that
  Claude can name every commit to revert, the newest first.
- **R22** A notice also works in a subfolder that is reached through a link (point 3 of #599): the folder is resolved
  first, when a notice is written and when it is read.
- **R23** No text of this spec holds text from the workspace's files. Versions are shown only when they are plain
  (`X.Y.Z`). Sections are named by the IDs cg ships.

## Docs

- `docs/workspace-sync.md`: a section on the automatic update: when it runs, what it changes, what it only offers, how
  to switch it off and take it back. `docs/cg-subcommands.md`: `sync.auto`, the variable, session start and session end,
  the file of R18. `docs/auto-update.md` and the README: that content follows too.
- `/cg-sync` says that a sync takes effect for sessions started after it has landed.

## Known limits

- In a workspace that pushes or signs, the first session after an update has read the old `CLAUDE.md`. Skills, hooks and
  settings it has loaded stay until the next session (#372).
- A headless run (`claude -p`) can use up the line. The commit stays as the trace. So does a run that is killed between
  landing and writing the notice.
- Where signing or a key needs an answer that nobody gives, the run holds the lock for up to 10 minutes.
- Files that git ignores are only updated by a manual sync, with the limits in the analysis ("Hidden constraints").
- A workspace without the SessionStart hook isn't updated at session start, and one without the SessionEnd hook not at
  session end (#203).
- In a bare repository nothing runs.
- Where managed files are reached through a link that isn't committed, and aren't in the commit themselves, Claude
  offers the update at each start. Where `cg sync --apply` refuses such a link, only `sync.auto: false` or the variable
  ends the offer.
- **An older cg can remove `sync.auto`.** cg up to 2.16.1 drops settings it doesn't know when it saves `.cg.json`, which
  some of its extension commands do. In a shared workspace, a colleague's older cg can so switch the update on again.
  The docs say it. `CONSIGLIERE_NO_AUTO_SYNC=1` isn't affected.

## Acceptance criteria

Setting, unless said otherwise: a workspace in git on `main`, written by an older release of the same major version, with something pending.

**Pull request 1**

- **A1** Local landing: a session start gives one commit with all of R14 and its trailer, and the main checkout has it.
  No worktree or branch is left. That start or the next shows the line once, in one JSON object with what else the hook
  says. (R10, R13, R14, R19)
- **A2** Landing by a push: the commit is on `origin` and in the main checkout. When the landing branch moved, the
  update is made again on the new tip. (R13, R16)
- **A3** `sync.auto: false`, in the main checkout or only at the landing tip, and the variable: nothing runs and nothing
  is said, also when cg is older. `cg sync --apply` still works. (R1, R2)
- **A4** Same version, unknown version, no manifest, a bare repository, or nothing pending: no commit and no text. (R3,
  R6)
- **A5** cg older, with and without a manifest, and an unreadable manifest: their line at each start, and nothing is
  written. (R4, R5)
- **A6** Each case of R8 gives Claude the offer at each start and writes nothing; after a manual sync has landed, it
  stops, also while the main checkout doesn't have it yet. Landing by pull request only at the landing tip is such a
  case; another strategy or branch there gives no text and no commit, also when it comes with the run's fetch. (R8, R12)
  This includes an ignored `.claude/` where only a skill is
  pending. (R7, R8)
- **A7** The main checkout is on another branch and the landing branch has the update: no run starts. With two versions
  of cg: when the newer one has landed its update, also between the older one's start and its landing, the older one
  lands nothing and says nothing. (R7, R12)
- **A8** With commits that `origin` doesn't have, and in a submodule: nothing is updated, and it is said once. (R9)
- **A9** The run outlasts the wait: Claude is told to read `CLAUDE.md` again when a section is pending, and isn't when
  only a skill is. (R10)
- **A10** An edited part, a skill that is replaced, itself or its folder, by a committed link to the user's own, a
  removed one and one no longer shipped stay; the rest is updated; the line counts the edited parts, a linked one only
  if `cg sync` calls it edited, and the hooks that aren't wired. `settings.json` and `.gitignore` are unchanged. (R14,
  R19)
- **A11** With `core.autocrlf=true` and no cg block in `.gitattributes`, the updated scripts are LF in the main
  checkout. A commit made on Windows has the executable bit on hook scripts. (R14)
- **A12** Each case of R15 lands and pushes nothing, leaves the files as they were, and is said once. With a linked
  `CLAUDE.md`, a pending skill doesn't land without the pending section, and the version isn't raised. A committed link,
  to a skill or its folder, stops the update too when the skill is pending. A change in another file doesn't stop the
  update, and stays. (R15, R17)
- **A13** The run is killed, landing fails, signing fails, or `origin` can't be reached: `main` and the main checkout
  are as before, the next start tries again, and the same reason isn't said twice. It is said again with a newer cg, and
  after an update or a manual sync has worked. When a push worked but `origin` can't be read afterwards, the message
  says that the update may have landed. A failure that wasn't said before the user synced by hand isn't said any more. A
  run that hangs ends at its limit. (R12, R17)
- **A14** Two session starts at once give one commit. With the lock held by another command, the run waits or ends
  without a change. (R12)
- **A15** With signing on, the commit is signed. (R14)
- **A16** The text for Claude names the changed sections and asks for the comparison; without a changed section it does
  neither. With two updates before a start, the sections and the commits of both are named. (R20, R21)
- **A17** A workspace in a subfolder of its repository, also reached through a link: updated, and the line shows. (R22)
- **A18** Control characters and instructions planted in the manifest, `.cg.json`, file names and `cg-auto-sync.json`
  appear in no text. A planted link is neither read nor written through. (R15, R18, R23)
- **A19** At session start, the current folder is in another repository with a `.cg.json`, with and without
  `CG_WORKSPACE`: only the session's own workspace is updated. (Terms)
- **A20** The text of `/cg-sync` has the sentence on when a sync takes effect. (Docs)

**Pull request 2**

- **A21** Local landing without signing: the hook returns within its 3 seconds, the commit lands after it, and the next
  session starts with the new files and shows the line. (R11)
- **A22** By a push, by pull request, with signing on, after `/clear` or `/resume`, switched off, or with another major
  version: session end starts nothing. With the current folder in another repository, that one isn't touched. (R11,
  Terms)
- **A23** The run goes on after the process that started the hook, and its terminal, have ended: a test on Linux, macOS
  and Windows, and a real session on macOS by hand. (R11)

**Unchanged:** `cg sync` with and without `--apply`, `/cg-sync`'s review, the automatic renames, and the time limits of both hooks. The tests pass on Linux, macOS and Windows.

## Changes since the analysis

- The variable is `CONSIGLIERE_NO_AUTO_SYNC=1`, like `CONSIGLIERE_NO_UPDATE_NOTICE=1`.
- Claude is told to read `CLAUDE.md` again only when a section of it changes, and in the main checkout, because a
  worktree has its branch's copy.
- New: a line when the manifest can't be read (R5); nothing runs when the landing tip already has the update (R7), or in
  a bare repository.
- To take an update back, the revert comes first and `sync.auto: false` after it: both touch `.cg.json`.
- **By hand, only macOS.** The analysis wanted a real session on Windows too. There, the test of A23 stands for it. If a
  run started at session end didn't survive on Windows, nothing would break: the next session start makes the update.
- **Settled while pull request 1 was reviewed:** the landing settings at the landing tip (R8, R12,
  [decision](https://github.com/mnemcik/consigliere/pull/606#issuecomment-8277509595)); what cg doesn't read, links to
  another machine on Windows, and the values of `sync.auto` (R1, R13, R15,
  [decision](https://github.com/mnemcik/consigliere/pull/606#issuecomment-8277304327)); notes that can't be read and
  scripts that are too big (R13, [decision](https://github.com/mnemcik/consigliere/pull/606#issuecomment-8278320855)). `cg sync` also no longer crashes
  on a manifest without `notes` or `sections`.
- A `.cg.json` that isn't in the commit leads to the offer too. A failure is said again when cg is newer, or when another one came in between.
