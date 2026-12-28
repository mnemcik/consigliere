# Analysis — a mistake in `.cg.json` turns off the push check's refusals

Size **M**, one pull request. Written against `main` at `55999dd`.

## What this is about

A hook finds the session's workspace in two ways: through `CG_WORKSPACE`, which `cg start` sets, or through
`CLAUDE_PROJECT_DIR`, which Claude Code sets. Each way has its own code that reads `.cg.json`. When the file can't be
read, the first still finds the workspace and the second finds none (`hookWorkspace` in `cmd/pushpolicy.go`). Without a
workspace the push check has no area files, so it refuses nothing, and says nothing.

The refusals come from the area files. They don't need `.cg.json` at all.

## What was tried

A Linux container, `org/r` declared `pr`. Answers to `git push origin main`; a `direct-to-main` landing got the same.

| `.cg.json` | `CLAUDE_PROJECT_DIR` | `CG_WORKSPACE` |
|---|---|---|
| valid | deny | deny |
| `"pruneDays": "7"`, a comma too many, empty, `[]` | none | deny |
| `null` | none | deny |

And with both set, where the file of `CG_WORKSPACE` can't be read and the project folder is another workspace that
declares nothing: no answer to the push (the landing wasn't tried there).

- **That last case is the same fault the other way round:** a `CG_WORKSPACE` that can't be read gives way to the project
  folder's workspace, whose area files are then used instead.
- **At session start,** the first way brings only `git hooks: reading .cg.json: …`, for `null` nothing. The second way
  brings nothing.
- **The other hooks share the lookup** (read in the code): the reminder before the first write in another repository is
  off too, and the pull at session start doesn't run. With `CG_WORKSPACE` that pull does run, with the default landing
  branch and strategy, whatever the file was meant to say.

## Choices

- **One reader and one order for both ways,** instead of a special case for `CLAUDE_PROJECT_DIR`. A folder whose
  `.cg.json` is there but can't be read is the workspace, and the hooks use the defaults for its settings.
- **Not taken: read what is readable** in a file with one wrong value. Many commands read the file and write it back, so
  they would silently drop the wrong value. And a syntax error would still need the rule above.
- **Not taken: deny every push while the file can't be read.** The area files still say which pushes to refuse, and
  only those.
- **Telling the user at session start and at a push or landing.** Session start alone misses a mistake made during the
  session. Every Bash command would be noise.
- **No pull at session start while the file can't be read.** cg can't know which branch to pull, or that the workspace
  wants no pull. The catch: when the mistake was committed and is already fixed on `origin`, the user pulls by hand.

## Related issues

- **#570** (an empty `.git` folder, a sentence on bare repositories) and **#572** (contradicting rows in another letter
  case, two texts): the same check, but how it reads a clone and the table rows. This change doesn't touch those lines.
  Both stay their own items.
- **#569:** what the reminder reads in a git command. It stays its own item.
- **#309:** cg's session commands trust a workspace found from the current folder. The hooks' lookup never does that, and
  that stays so here. It stays its own item.
- **#559:** an error about a JSON file can be long. The new message holds such an error, and the fix there covers it.
- **#483:** a ledger that is a broken link is taken for a missing one. For `.cg.json`, the hooks' lookup now counts such a
  link as a file that can't be read. The ledgers stay there.
- **#567** (closed): its rule that a bad `githubSshHosts` never stops the check stays.

Searched: the titles of all open issues and of those closed since 29 September in consigliere, cg-extensions,
cg-extensions-registry and claude-marketplace, and the text of all issues there for the two variables, `.cg.json` and the
push check.
