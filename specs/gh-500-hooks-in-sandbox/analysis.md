# Analysis — the git hook dispatcher needs a writable temporary folder (#500)

Size **S**: a few lines of the dispatcher, one test, one sentence in the docs. Written against `main` at `d6fde06`.

## Problem

cg's dispatcher at `.git/hooks/<hook>` runs the user's own earlier hook and the approved extension scripts. Several of
them may read what git sends the hook, so it first saves that input in a temporary file:
`input=$(mktemp) || exit 1`. When `mktemp` fails, nothing runs, the user's own hook included:

- a `pre-…` hook, `commit-msg` and `prepare-commit-msg` stop the git command;
- with `post-checkout`, the checkout is done but `git checkout` or `git switch` reports a failure;
- after a hook such as `post-commit` the commit is there, and the scripts just didn't run. All there is to see is
  `mktemp`'s own error, which doesn't name cg or the scripts.

**Confirmed on macOS 27.3:** with writing to the user's own temporary folder denied (`sandbox-exec`) and `$TMPDIR`
writable, plain `mktemp` fails with `Operation not permitted`, because on macOS it uses that folder and not
`$TMPDIR`. That is the case of the Claude Code sandbox, found in check T17 of
[the trial of #456](../gh-456-session-identity/trial.md).

**The cause is wider than this sandbox.** A full disk or a read-only temporary folder has the same effect on any
system, and on Linux and Windows so does a `$TMPDIR` that doesn't exist. The input is usually empty or a few lines: of the hooks cg supports, git sends input to `pre-push`
and `post-rewrite`.

## Recommendation

**Keep the input in a shell variable and give it to each script through a pipe.** The dispatcher then writes no file,
so there is no folder that has to be writable, in this sandbox or anywhere else.

**Tested** with a small copy of the dispatcher's loop that keeps the input exactly, line ends at its end included (it adds
one character after the input and takes it off again): the scripts got the same bytes, and the exit code was the last
failing script's, with Bash 3.2 and dash on macOS, dash and Bash 5.2 on Debian, and BusyBox on Alpine. Inputs: empty, a
few lines (with bytes that aren't valid UTF-8, a backslash and `%s`), no newline at the end, only newlines, and 7.8 MB. A script that doesn't read its input
causes no message, also when the broken-pipe signal is ignored. Not tested yet: Git Bash on Windows; CI's Windows jobs run
on the branch before the pull request opens.

**Cost:** none that shows for a normal push. In the extreme case, a push of 60,000 refs (7.8 MB), Bash 3.2 on a busy
Mac took 2 to 4 seconds per script.

## Dispatchers that are already installed

Normally nobody has to do anything. cg compares the installed dispatcher with its own text and replaces it when they differ: at
the next session start with the new cg, or with `cg init`, `cg sync --apply` or an extension command. The first two
lines, by which every cg version recognises its dispatcher, stay the same. Until then the old one works as it does today.
An older cg on the same machine puts its own text back at its next check, as with every change of the dispatcher.

**One exception:** while `core.hooksPath` is set, cg installs nothing. If that setting names the folder the dispatcher is
in, the old one keeps running until the setting is removed.

## Alternatives

- **`mktemp "${TMPDIR:-/tmp}/…"`.** One line, and right for this sandbox. Where that folder isn't writable either, the
  hooks still don't run.
- **A temporary file in the git folder.** Writable whenever a commit works, but a push also works from a read-only
  git folder. A dispatcher that is killed leaves files there.
- **Only a clear message.** The scripts still don't run, and a `pre-…` hook still blocks every commit in the sandbox.

## Limits

- Scripts read their input from a pipe instead of a file, as they would from git itself. A script can no longer jump
  back in it. None of cg's own extensions does: their two git-hook scripts don't read it.
- The shell drops zero bytes. Git sends none.
- A script that leaves a background process holding an unread input of more than about 64 KB makes the dispatcher wait
  for that process. Git itself would wait there too.
- A hook script that needs a temporary folder of its own still has to find one.
- When `git` itself fails inside the dispatcher (finding the git folder, computing a script's id), the script doesn't run
  and only git's own error is shown. That has nothing to do with the temporary folder and stays as it is.

## Related issues

Searched: the titles of all open issues and of those closed since 2026-09-26 in `mnemcik/consigliere`,
`mnemcik/cg-extensions` and `mnemcik/cg-extensions-registry`, and the text of all issues in the first two ("mktemp", "sandbox",
"TMPDIR", "dispatcher", "temporary folder", "githooks", "post-commit") and in `mnemcik/claude-marketplace` ("sandbox",
"mktemp", "git hook"). No open pull request changes `internal/githooks`.

- **#456** (open): its step 3 runs author sessions in the sandbox. After this fix the dispatcher no longer needs the
  extra writable folder that the trial listed.
- **#511** (open): hooks that are links. Same package, comes after this one. Both of its cases stay there.
- **#488** (open), point 2: names the dispatcher prints. Same text, another part; stays its own item.
- **#185** (closed): one run at a time installs hooks. It left the dispatcher's text to this item; nothing here changes
  how it is installed.
- **mnemcik/cg-extensions#36** (open): might add a hook that gets input on every ref change. The new way of passing
  input would serve it too; stays its own item.
