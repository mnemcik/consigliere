# Analysis — the "cg updated" notice reaches the session

Size **M**, one pull request, no plan. Written against `main` at `7936a79`. Part of #216 (design §4).

## The problem

After a background update, `updated.json` in the user's config folder says so. The first cg run after that prints one line to
stderr and deletes the file, whichever command it is. In a workspace that is a hook: `cg session pull-latest`, or the status
line. Claude Code doesn't give stderr of a hook that exits with 0 to Claude, and sends the user to its debug log for it
([hooks reference](https://code.claude.com/docs/en/hooks)), so nobody sees the line.

Hooks aren't the only runs nobody watches: the agent runs cg commands too, and only the agent reads those. So leaving out hooks
alone isn't enough. The session's line must not depend on what ran before it.

## Choices

1. **Two places, each shown once (proposed).** A command's stderr and the session start each remember which update they
   showed. `updated.json` stays until the next update replaces it. Catch: someone who uses both sees the line twice, once in each.
2. **One place takes it, hooks except `pull-latest` don't.** Smaller, but a cg command in a terminal, or one the agent runs,
   still takes the line from the session. The issue rules that out.
3. **Print to stderr only on a terminal.** The agent's runs would no longer count. But in Git Bash's own window on Windows a
   terminal looks like a pipe to a Windows program, so those users would lose the line.

For the notice about a commit, which later parts of #216 need, there was one more choice: a list of records or one. One is
enough: the design has a single line that belongs to a commit, and a newer update of the workspace replaces the older one.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-30 in this repository, cg-extensions, the extension
registry and the plugin marketplace; the text of all issues in this repository and cg-extensions for "updated.json", "updated
notice", "notice record", "systemMessage", "stderr", "background update", "UPDATE_NOTICE" and "headless"; and every issue that
mentions this one.

- #216: the parent. This is its §4 for the program's own notice, and the record the other lines about a commit use.
- #219: comes after this and is the first to write such a record. What it gets is in the spec, "For #219".
- #223: its phrase "undo the workspace update" is in the text #219 records. Nothing is decided for it here.
- #224: documents how the two updates fit together. This changes `docs/auto-update.md` only for the notice.
- #225: next in #216. It changes other code; nothing in common but the parent.
- #450: tests could delete the developer's own notice. Its first point is already solved on `main`: `TestMain` in `cmd` gives
  every test a config folder of its own. Its second point is something else, so it stays its own item.
- #372: files that a pull brings at session start take effect one session later. The record here is shown by the commit in the
  main checkout, not by what the session has read. Stays its own item.
- cg-extensions#87: a headless run gets the reminders of a session start. It would also use up this line. The way out is the
  same kind of variable, and `CONSIGLIERE_NO_UPDATE_NOTICE=1` exists already. Stays its own item.
- #577 and #492: other lines of the same hook. Unchanged.

The notice about a new major version goes to stderr as well, so a user of Claude Code doesn't see it either. It isn't used up,
and #216 doesn't list it. Nothing changes for it here.
