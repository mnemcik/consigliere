# Analysis — lookup of known workspaces: what an entry says, and two leftovers (#586)

Size **S**: one package (`internal/known`), its tests and two sentences in the docs. Written against `main` at `014d2e3`.

## Problem

1. **An entry doesn't say what kind of folder it holds.** `dir` is either a repository's shared git folder or, outside git,
   the workspace's own folder (R3 and R4 of `specs/gh-309-workspace-trust/spec.md`).
2. **The test for special files doesn't cover a FIFO that a process holds open.** With the check in `readOpen` removed, all
   tests still pass.
3. **The comment on `PlaceOf` names a limit too narrowly.** What counts is who can write to the git folders, not which user
   that is.
4. **One sentence in the docs can be read wrongly** (point 3 of #588): when a workspace can't be recorded, only `cg start` and
   bare `cg` warn, the gate says nothing.
5. **On Windows, a path can name a folder on another machine.** cg looks up the paths that a checkout's `.git` names, in every
   hook. When such a machine doesn't answer, the hook may have to wait. This isn't confirmed yet.

## Recommendation

- **The kind goes into the entry and is compared.** An entry without one, written by a build from before this change, says
  nothing. The next session started in that workspace records it again.
- **A shared git folder has to look like one:** `HEAD`, `objects` and `refs`, the three things git itself looks for. cg only
  looks for the files, it runs no git. Otherwise the workspace's own folder counts, as today when a checkout can't be confirmed.
- **Point 5 only when a run on Windows shows the wait.** Then cg doesn't look up such a path, unless the checkout is on the
  same share. Otherwise it is left out.

## Alternatives

- **Only the check for a git folder, no kind.** Smaller, but the entry still wouldn't say what it holds.
- **Leave entries without a kind valid.** Then cg would have to guess the kind. Recording again costs the user nothing in the
  workspaces they work in.

## Related issues

Searched: the titles of all open issues and of those closed since 29 September in consigliere, and of all open ones in
cg-extensions, cg-extensions-registry and claude-marketplace; the text of all issues in the four for "fifo", "special file",
"internal/known" and "PlaceOf".

| Issue | In common | What happens to it |
|---|---|---|
| [#309](https://github.com/mnemcik/consigliere/issues/309) (closed) | Brought the entries and this lookup | Its rules stay; R3 and R4 get the additions here |
| [#588](https://github.com/mnemcik/consigliere/issues/588) (open) | The same feature | Point 3 is solved here; points 1 and 2 stay there |
| [#589](https://github.com/mnemcik/consigliere/issues/589) (open) | The gate's choice of workspace | Stays its own item; that code isn't touched |
| [#337](https://github.com/mnemcik/consigliere/issues/337) (open) | Special files and swapped entries, in `cg init` and `cg start` | Stays its own item; other code |
