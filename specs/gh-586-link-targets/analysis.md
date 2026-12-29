# Analysis — cg looks at where a link leads before it follows it

Size **S to M**, one pull request, no plan. Written against `main` at `dd23f2e`.

## The problem

A lookup can hold up a hook: up to about 20 seconds were measured in #586. Since #590 cg doesn't look up a path that a
checkout's git files name directly, when it is one that R7 of #586 leaves out. A link to such a path is still followed: `.git`
or a file in the git folder, a folder on the way, and `.cg.json`. Which of them cg follows was tried on Windows, with links that
lead to another spelling of a folder on the same machine.

## Choices

1. **Look at each link's target first, then do the lookup as today (proposed).** One function walks a path, reads each link
   without following it, and says whether one leads to a path that R7 of #586 leaves out. The lookups after it stay as they
   are. Catch: a path is walked twice, and a link swapped in between isn't noticed. #590 accepted the same limit.
2. **Follow no links at all.** Simpler, but a linked `.cg.json`, which cg supports, and repositories reached through local links
   would stop working.
3. **A time limit around each lookup.** The lookup still runs, and a blocked call can't be cancelled.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-30 in this repository and cg-extensions, and the text
of all issues for "symlink", "junction", "network share" and "UNC".

- #586: the same rule for paths written directly. This extends its R7.
- #309: which workspaces a session follows the agent into. Unchanged.
- #591: the same code. Stays its own item; nothing is decided for it here.
- #582: what cg says about a `.cg.json` that can't be read. One more reason for that state comes with this change; its points
  stay there.
- #285: `Save` and `SetVersion` treat a linked `.cg.json` differently. Stays its own item: this changes only what is read.
- #370: a junction at a badge path. Other code, stays its own item.
