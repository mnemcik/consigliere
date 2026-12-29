# Spec: `cg hold` (#417)

Implements the proposed choices in [analysis.md](analysis.md). Size **S**, no plan.

## Rules

- **R1, the record.** A session on hold has a key `hold` in its badge file, the only record of it:

  ```json
  "hold": {"for": "person", "note": "Alex, contract review", "since": "2026-12-29T14:00:00Z"}
  ```

  `for` is `session` (waits for another session), `person` (waits for a person) or `sleep` (set aside on purpose). `note` is
  free text and can be missing. `since` is in UTC. A value of another shape, or another `for`, counts as no hold and never
  costs the rest of the badge.
- **R2, the command.** `cg hold <session|person|sleep> [<note>…]` sets it, replacing an earlier one; `cg hold clear` removes
  it, and succeeds when there is none. `--session-id` and its defaults are those of `cg session pause`, and so is the badge
  file it writes. The words of the note are joined with spaces and trimmed; a note longer than 200 characters is refused.
  A session that has recorded no project is refused, with the `cg session set-context` command to run. It prints one line
  saying what it did. When the agent is in another workspace, a hold is set where `cg session pause` writes, and `clear`
  also reaches the session's badge file in its own workspace, as R4 does.
- **R3, the prompt.** A prompt that is one line, and is `cg hold` alone or starts with `cg hold` and a space, never
  reaches the model. The start gate does what R2 says for the hook's session and answers with
  `{"decision": "block", "reason": …}`, where the reason is the line of R2 or the error. After `cg hold` come the word and
  the note as typed, without shell quoting; one pair of quotes around the whole note is dropped. A flag isn't recognised there.
- **R4, the end of a hold.** Any other prompt that the gate doesn't let through silently ends the session's hold, before the
  gate's text is made. The prompts it lets through (slash commands, "just a quick …") leave it. `cg session set-context` with
  an area and project, `cg session pause`, and everything that deletes the badge end it too. So does `cg session end`
  when it keeps the badge (unwrapped work, or a pause); the badge's age stays as it was.
- **R5, `cg active`.** A session on hold is listed with the state `live` whatever its age, until its badge is pruned, and
  so counts in `--slugs` and in the warning of `cg worktree create` about another live session. Its text line gets a seventh column, such as
  `person: Alex, contract review (since 2026-12-29 14:00)`, in local time. Its `--json` record gets the key `hold` with the
  three keys of R1 (`note` is `""` when there is none). Entries without a hold are unchanged. A badge that counts as `paused`
  stays `paused`.
- **R6, the status line.** After the badge, and after the red dot when there is one: `⏳` for `session`, `👤` for `person`,
  `💤` for `sleep`, then the note, cut to 40 characters with `…`.
- **R7** The note is data: wherever cg prints it, other than in `--json`, it is neutralised as area and project are.
- **R8, docs.** `docs/cg-subcommands.md` (the table of commands, the badge file, its lifecycle, `cg active`), the README's
  list of commands, and `templates/notes/selecting-next-project.md` (a session on hold is live, so its project isn't free).

Not changed: `.cg.json`, every hook and its settings, and the gate's text.

## Acceptance criteria

- **A1** Each of the three holds, with and without a note, is in the badge file as in R1, and all other keys, unknown ones
  included, are kept. `clear` removes only `hold`.
- **A2** An unknown word, a note over 200 characters, an invalid session ID and a session without a recorded project each
  fail, and change no file.
- **A3** The gate given the prompt `cg hold person Alex` prints only the JSON of R3, and the hold is set. With a wrong
  word it blocks with the error. `cg holding`, a prompt with `cg hold` later in it, and one of several lines get the gate's
  usual text.
- **A4** An ordinary prompt ends a hold; `/compact` and "just a quick question" don't. Without a hold, the gate doesn't write the
  badge file. The gate's text is the same, byte for byte, as without the hold.
- **A5** `cg session end` on a dirty badge ends a hold and keeps the badge's modification time. `set-context` with area and project, and `pause`, end a hold; `mark-dirty` and `set-context --worktree` keep it.
- **A6** A clean badge older than both windows is listed as `live` in `cg active`, `--slugs` and `--json` when it is on
  hold, and isn't without the hold. `cg worktree create`'s warning counts it too.
- **A7** The text and JSON output for sessions without a hold are byte for byte as before.
- **A8** The status line shows R6 for each hold. A control character or a line break in a note shows as `?`; a
  damaged `hold` shows no mark and keeps the badge.
- **A9** The tests pass on Linux, macOS and Windows.

## Known limits

- In Claude Code, a scheduled prompt, a subagent's report and a message from another session end a hold as a typed
  prompt does: the hook isn't told which it is.
- The badge is pruned `session.pruneDays` (7 by default) after its last write, and the hold with it (#232).
- A session that crashed on hold is listed until then.
- A prompt, `clear` and the end of the session reach the same workspaces as cg's other session hooks: the one the agent is
  in, and the one `CG_WORKSPACE` names. A hold in any other workspace the session was in stays until its badge is pruned,
  or until `cg hold clear --session-id <id>` runs there.
- A session that moved to another workspace and recorded no project there can't be put on hold until it does so.
- In the VS Code extension, Claude Code can put the open file's path or the selected text before a prompt. A `cg hold`
  prompt isn't recognised then: it reaches the model and ends an earlier hold. The command in a terminal works, and so does
  the prompt with the extension's settings Attach Open File and Attach Selection turned off.
- With another agent than Claude Code, or a workspace without the gate hook, only the command works, and only
  `clear`, `set-context` or `pause` end a hold.

## Left for later

- `cg overview` shows the hold (cg-extensions, a new issue).
- Which holds the keep-alive leaves alone, and how its ping keeps one (cg-extensions#119).
- A rule that tells agents to put themselves on hold.
