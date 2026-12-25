# Analysis — git hooks that are links (#511)

Size **S**: about 30 lines of the dispatcher, 25 lines of Go, tests, one paragraph in the docs. Written against `main`
at `16251aa`.

## Problem

cg puts a dispatcher at `.git/hooks/<hook>` and keeps the user's own hook beside it as `<hook>.pre-cg`. Reproduced on
macOS:

**1. The user's code silently stops running.** `pre-push` is a symbolic link to `pre-commit`, which holds the user's code
and exits 1. The dispatcher looks for the user's hook under the name it was started by.

| cg took over | Starting `pre-push` today |
|---|---|
| only `pre-commit` | looks for `pre-push.pre-cg`, finds nothing, exits 0 |
| both hooks (not in the issue) | the kept link `pre-push.pre-cg` starts `pre-commit`'s dispatcher, which looks for `pre-push.pre-cg.pre-cg`, finds nothing, exits 0 |

**2. A link to itself.** `post-commit.pre-cg` is a symbolic link to `post-commit`. When cg removes its dispatcher, or finds
no `post-commit` at all, it renames the link to `post-commit`. The link then points to itself, and cg can't read or
install that hook any more.

## Recommendation

**1. The dispatcher follows the links.** It looks beside the file it really is, not beside the name it was started by. When
the hook kept there leads to another dispatcher, it goes on to the hook kept beside that one. It stops after a fixed
number of steps, so links that go round in a circle end with nothing to run. It then starts the user's hook as today, with
the same arguments and input, and the exit code counts as today. Hooks that aren't links take the same way as before,
and no other program is started for them.

**2. cg deletes a kept link that leads back to its own hook** instead of putting it back. Such a link holds no code:
it leads to cg's dispatcher or to nothing.

**Tried** as an uncommitted draft with tests: eight arrangements of links, a link that leads back directly and through
another link, and a circle. The tests of the package pass on macOS. The dispatcher alone was also tried with dash and
Bash on Debian and with BusyBox on Alpine. Without the fix, every arrangement fails in which cg took over a hook that
another one links to. Not tried yet: Git Bash on Windows; CI's Windows jobs run on the branch before the pull request
opens.

## Limit: the name a shared hook sees

A hook shared through a link may look at the name it was started by (`$0`) to tell `pre-push` from `pre-commit`. After this
fix it runs, but sees `pre-commit.pre-cg` also when git started `pre-push`, so it can take the wrong branch. A script
can't be started under another name without a link or a file of that name.

This is part of a limit that exists today: every kept hook sees `<hook>.pre-cg` instead of `<hook>`. The way out is a copy
of the script instead of a link. cg leaves the copy alone, or keeps it as `pre-push.pre-cg` when a script needs that hook. The
docs will say so.

## Alternatives

- **cg adds links of its own**, `pre-push.pre-cg` to `pre-commit.pre-cg`, for each link of the user's. The shared hook
  then sees `pre-push.pre-cg`. cg would have to keep these links in step whenever either hook is installed, removed or
  changed by the user, tell them from the user's own, and still solve the case where both hooks are taken over. That is
  size M, with new ways to leave something behind.
- **Only a warning** that the hook doesn't run. The user's check stays off until they change something.
- **Case 2: leave the kept link where it is.** Nothing breaks, but a link that leads nowhere stays behind.

## Not covered

- A link to itself that an earlier version left has to be deleted by hand once, as today.
- A link the user made straight to `<hook>.pre-cg` leads nowhere once cg puts that hook back.
- Hard links need nothing: cg replaces only the one name, and the other keeps the user's code.

## Installed dispatchers

As with #500: cg replaces them at the next session start with the new version. While `core.hooksPath` is set, cg
installs nothing, so an old one in that folder stays.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-26 in `mnemcik/consigliere`,
`mnemcik/cg-extensions` and `mnemcik/cg-extensions-registry`, and the text of all issues and pull requests there
("pre-cg", "dispatcher", "hook symlink", "symbolic link", "githooks", "hooksPath").

- **#185** and **#500** (closed) changed the same package. Their rules stay: one run at a time, never a moment without a
  hook, no temporary file, the same input for all.
- **#488** (open), point 2: names the dispatcher prints. The same script, another part. Stays its own item.
- **#504** (open): links among an extension's files. Another package and another cause. Both change
  `docs/extensions.md`, in different sections.
- **mnemcik/cg-extensions#36** (open): may add another git hook. It would get this behaviour too. Stays its own item.
