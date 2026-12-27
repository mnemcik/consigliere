# Analysis: the session-start gate repeats its whole text (#558)

Size **S**: one more form of the gate's text in `internal/session/gate.go`, its tests, and two places in
`docs/cg-subcommands.md`. Written against `main` at `b65da59`.

## Cause

`session.Gate` decides from the prompt alone. A slash command or a quick question is let through; every other message gets
the whole text. It never reads the session's badge file, although that file says whether the session has done what the
text asks: `cg session set-context` writes the area and the project there.

Tried with a build of `main` in a new workspace, with the built-in text:

| Session | Text added to a message |
|---|---|
| Nothing recorded, main worktree | 769 bytes |
| Area and project recorded, main worktree | 769 bytes, the same |
| Area and project recorded, own worktree | 564 bytes; only the warning is gone |

A workspace with a text of its own pays more: about 2,500 characters in the one measured in the issue, 12,000 to 25,000
tokens by the end of a long session. #422 describes a second cost. The warning about the main worktree came before every
message, so an agent took it for boilerplate and passed over it when it mattered.

## Recommendation

**Once the badge file holds an area and a project, the gate prints one line instead of its whole text.** The line names
both and gives the `set-context` command. In a main worktree a one-line warning follows. The exact texts are in
[spec.md](spec.md).

- **The badge file decides, not a record of what was already said.** After a compaction the agent may no longer have the
  gate's text. A record would still say "told". The badge file stays right, and the line repeats what the agent needs: its
  area, its project, its session ID.
- **It goes back by itself.** `cg session release` and a clean session end delete the badge file, and a pause marks it. In
  each case the next message gets the whole text again.
- **Less work for each message.** The short form doesn't look for paused projects, so it doesn't list the worktrees.

For the measured workspace, a repeat goes from about 2,500 characters to about 200, or 300 to 450 with the warning. Most
of the 12,000 to 25,000 tokens go away. What is left is one whole text for each message until the area and project are
recorded, and the short lines.

## Choices in it

1. **One line, not silence.** Silence saves about 50 tokens more for each message. But the agent then gets no reminder to
   record a change of project, and after a compaction nothing gives it the session ID.
2. **It also applies when the workspace has a text of its own** (`session.gateTemplate`). The large numbers in the issue
   come from such a workspace. Its text still comes in full until the area and project are recorded. A workspace that wants
   a text on every message can add a hook of its own.
3. **A session that records nothing still gets the whole text every time.** For such a session the gate is the only thing
   that asks for the step (#204). This includes sessions whose user said that no project is needed.
4. **The short form doesn't list paused projects.** The line says that `set-context` is also the way to resume one; that
   command looks for the pause, with more time for git, and prints how to pick it up.

## Alternatives

- **Remember that the text was shown**, as the write-time prompt for other repositories does, and show it once. It would
  also cover sessions that record nothing. But it needs a reset after a compaction, so another hook in `settings.json`, and
  a workspace without that hook would lose the text for good.
- **Show the whole text on every tenth message.** Simple, but arbitrary: it still repeats what is done, and can be missing
  just after a compaction.
- **Shorten the built-in text.** It doesn't help workspaces with their own, which pay the most.

## Related issues

Searched: the titles of all open issues and of those closed in the last 90 days, and the text of all issues for the
start gate, `UserPromptSubmit` and `set-context`, in consigliere, cg-extensions, claude-marketplace and
cg-extensions-registry. Other trackers were not searched.

| Issue | In common | What happens to it |
|---|---|---|
| #422 | The repeated warning is read as boilerplate | Stays open. The warning gets short once a project is recorded; noticing a skipped step of a resume is its own work |
| #204 | A session that never runs `set-context` | Stays open. The whole text keeps coming for such a session |
| #396 | What the gate has the agent read | Stays open. This changes how often the gate speaks, not what gets read |
| #263 | Seeing what fills the context | Stays open |
| #513 | The gate's git calls can take too long | Stays open. The short form no longer lists the worktrees; its other git calls stay |
| #437 | The gate prints names of paused projects without quotes | Stays open. The new line quotes its names |
| #195 (closed) | Every gate has to give the `set-context` command | Kept: the short line gives it too |
| #502, #506 (closed) | A pause must not be missed without a word | Kept: the whole text is unchanged, and the short line points to the command that looks |
| mnemcik/claude-marketplace#123 | Where the numbers come from | Nothing changes there |

The open pull request #367 changes `gate.go` and the badge code too. It rules out invalid names in the badge file; this
change works with and without it.
