# Spec — the "cg updated" notice reaches the session

See [analysis.md](analysis.md). One pull request, no plan.

## Terms

- **Marker:** `updated.json` in cg's config folder. The background update writes it, as today.
- **Session start:** `cg session pull-latest`, the SessionStart hook.
- **Hook command:** a cg command that something other than a person or an agent starts: `cg session start-gate`, `mark-dirty`,
  `repo-gate`, `end`, `statusline`, `pull-latest` and `rename-names`, and `cg push-policy gate`.

## The notice of an update of cg

- **R1** The notice has two places: stderr of a command, and session start. Each shows a marker once, whatever the other did.
- **R2** Each place remembers the marker it showed last, in a file of its own beside it (`updated-shown-command` and
  `updated-shown-session`), as a copy of the marker. A marker equal to that copy was shown. cg no longer deletes the marker; the
  next update replaces it.
- **R3** A place shows a marker only when the cg that runs has the version the marker names. So a marker says nothing after a later
  update by hand, or to a second, older cg on the machine, and neither uses it up.
- **R4** The copy is written first, and the line is shown only when that worked: at most once, never at every run.
- **R5** Hook commands leave the stderr place alone: they neither print there nor write its copy. They still start the background
  check for updates. A mark on the command itself says that it is one, for later ones to use.
- **R6** Session start puts the line first in its `systemMessage`, in the same words as on stderr:
  `✅ cg updated to v2.16.0 (from v2.15.2)`. It writes the copy as its last step before the output, since the hook can be ended
  while it waits for git.
- **R7** `additionalContext` then tells Claude: which version cg updated itself from and to, that the user was shown this, not to
  raise it unprompted, and the address of the release notes for when the user asks.
- **R8** Session start shows it wherever it finds a workspace, also when it pulls nothing: without git, with local landing, or
  with a `.cg.json` that can't be read. Outside a workspace it shows nothing and writes nothing.
- **R9** `CONSIGLIERE_NO_UPDATE_NOTICE=1` silences both places, and neither writes its copy, as today.
- **R10** A marker that can't be read or parsed says nothing and stays; the next update replaces it. What the marker says is
  neutralised before it is printed, as today.

## A notice about a commit

For a change that cg makes to a workspace in the background. Nothing writes one yet.

- **R11** The record is one file, `cg-notice.json` in the git folder that all worktrees share: the commit, a text for the user, and
  one for Claude. Writing a record replaces the one before it, shown or not.
- **R12** Session start shows the record when the commit checked out in the main checkout is that commit or comes after it. Until
  then the record stays, and nothing is said. It looks after its pull, as its last step before the output, like R6. It deletes the
  record first and shows it only when that worked: at most once, as in R4.
- **R13** The texts go where the other lines of session start go: after the line of R6, before the rest. They are neutralised there.
- **R14** Showing and writing take turns through a lock held only for that, so of two session starts one shows the record, and a
  record written meanwhile isn't lost. When the lock is held, session start doesn't wait for it: the next one shows the record.
- **R15** The file is read without following a link, up to a fixed size. One that can't be read or parsed counts as none. The
  record names the commit by its full hash; anything else counts as none, and is never given to git.
- **R16** `CONSIGLIERE_NO_UPDATE_NOTICE` doesn't silence it: it is about the workspace, not about cg.

## For #219

- One call to write a record: commit, text for the user, text for Claude. It replaces an older one, so an update that is built
  again after the remote moved needs no cleaning up: the record of the dropped commit is replaced, and until then it isn't shown.
- Session start is the one place where the lines of #216 §4 are shown. The lines that go by a state ("needs a yes", "cg is older",
  "failed 3 times") don't belong to a commit; #219 adds them there as it does its own checks.
- The mark of R5 for `cg sync --auto`, so it takes no notice. It has to turn off the background check itself.

## Docs

- `docs/auto-update.md`: where the notice shows, the two new files, and that `updated.json` stays. The README's sentence on it.
- `docs/cg-subcommands.md`: what session start shows, and the record.

## Known limits

- The line shows in one session per machine, not in one per workspace. The update is the machine's.
- Two sessions that start at the same moment can both show the line of R6.
- A headless run (`claude -p`) in a workspace uses up the session's line, and nothing tells the hook that nobody is watching.
  `CONSIGLIERE_NO_UPDATE_NOTICE=1` in its environment keeps the line for the next session.
- A workspace without the SessionStart hook shows nothing in the session, as today.
- An older cg on the same machine still deletes the marker.

## Acceptance criteria

- **A1** After a background update, session start shows the line once in `systemMessage` and the text of R7 in
  `additionalContext`, one JSON object in all. The next session start doesn't. (R1, R2, R6, R7)
- **A2** The same when a command showed the line on stderr before, and when each hook command ran before. A command after a session
  start still shows it once. (R1, R5)
- **A3** A test goes through the hook wrappers and the status line that `cg init` installs, and fails when the command one of them
  runs has no mark. (R5)
- **A4** A marker for another version than the running cg shows nothing in either place and is still shown by the cg it
  names. (R3)
- **A5** When the copy can't be written, nothing is shown. (R4)
- **A6** Session start shows the line without git, with local landing and with an unreadable `.cg.json`; outside a workspace it
  prints and writes nothing. (R8)
- **A7** The variable silences both places and uses up neither. A broken marker says nothing. Control characters in one aren't
  printed. (R9, R10)
- **A8** A record isn't shown while its commit isn't in the main checkout, also when the session is in a worktree that has it. It is
  shown once it is there, also when the pull of the same start brings it, and is gone after that. (R12)
- **A9** A record that can't be deleted isn't shown. A second record replaces the first. Two session starts at once show one record once. With the lock held, session start
  goes on without the record, and it is still there. (R11, R12, R14)
- **A10** A record that is a link, is too big, isn't valid or names something other than a full hash is neither shown nor passed to
  git. (R15)
- **A11** `make e2e-autoupdate` covers the marker from a real update to both places. The tests pass on Linux, macOS and Windows.
