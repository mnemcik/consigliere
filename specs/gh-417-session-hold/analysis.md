# Analysis: a session can be put on hold (#417)

Size **S**, one pull request, no plan. Written against `main` at `71a2bef`. The issue was triaged as M; reading the code
makes it S, because the record, its lock and all its readers exist already.

## The problem

An open session that waits for a person or for another session, or that was set aside, looks like one in use. cg records
nothing about it, so the owner has to remember it, and tools can't leave such a session alone. `cg active` even drops it: a
session without edits is no longer listed 4 hours after its record was last written.

## What is there today

- Each session has one record, its badge file. Writers keep fields they don't know, under a lock.
- `cg active`, the status line and the session-start gate read it. `cg overview` (extension `session-overview`) reads
  `cg active --all --json`.
- The gate runs on every prompt, through a hook that every workspace made by `cg init` has.
- `cg session pause` means that the work was handed over. It doesn't fit a session that stays open.

## Choices

1. **Where the state lives: in the badge file (proposed).** A file of its own would be a second record to lock, prune and
   release.
2. **How it is set without a model turn: the prompt `cg hold …` itself (proposed).** The gate recognises it, writes the
   record and blocks the prompt, so the model isn't called. The same text works as a command in a terminal and for the
   agent. Two alternatives fall short: Claude Code answers the output of a `!` command unless `respondToBashCommands` is
   `false` ([interactive mode](https://code.claude.com/docs/en/interactive-mode)), and a slash command is a turn. Blocking
   a prompt is documented ([hooks](https://code.claude.com/docs/en/hooks)).
3. **How it ends: the next prompt in the session ends it (proposed),** and `cg hold clear` does too. Without that, a
   forgotten hold would call a session in use a waiting one. Catch: Claude Code also runs the hook for a message from
   another session, a scheduled prompt and a subagent's report, and doesn't say which it is. For a session that waits for
   another one, the message is what it waited for. In the other cases the session works again, and can be put on hold again.
4. **`cg active` lists a session on hold whatever its age (proposed),** as it does a paused one. The alternative, a new
   `state` value, would hide the session from tools that look for `live`, among them the wrap's check before it removes a
   worktree. So `state` stays `live` and the hold is a key of its own.

## Related issues

Searched: the titles of all open issues, and of those closed since 2026-09-30, in this repository, cg-extensions,
cg-extensions-registry and claude-marketplace; the text of all issues in the first two and claude-marketplace for "waiting
session", "blocked session", "keep-alive", "session state", "sleep", "set aside" and "badge". No other tracker was searched.

| Issue | In common | What happens to it |
|---|---|---|
| cg-extensions#119, keep-alive for the prompt cache | reads this record to leave sessions alone | Stays its own item. It gets the record from `cg active --all --json`, and decides which holds it leaves alone. A ping is a prompt, so it ends a hold: if it pings a session on hold, it has to settle that |
| #290 (closed), `cg overview` | shows which sessions wait on the user | Its rules stay. Showing the hold there is a follow-up in cg-extensions |
| #232, `cg active` drops idle sessions | same listing rule | Stays open. Solved here only for a session on hold. A record is still pruned after `session.pruneDays`, a hold too |
| #205, the last message doesn't show the state | the same question, seen in the message | Stays its own item: that is what the agent writes, this is what cg records |
| #276 and #352, status line | same line | Stay their own items. This adds one short mark after the badge |
| #204, sessions that never record a project | a hold needs the record | Stays its own item. Without a record `cg hold` says what to run |
| #466, a damaged part of a record isn't reported | adds one more part | Stays its own item. A damaged hold counts as none, as other parts do |
| #340, who acts next for a todo | "waits for whom", but for a todo | Stays its own item: a todo isn't a session |
| #422, resuming a paused project | the other "not working" state | Unchanged. A pause ends a hold, so a session has one state |
| #418, sessions outlive their work | open sessions pile up | Unchanged |
