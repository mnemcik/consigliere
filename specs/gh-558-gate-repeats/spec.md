# Spec: a short gate once the area and project are recorded (#558)

Implements the recommendation in [analysis.md](analysis.md). Size **S**, no plan. Written against `main` at `b65da59`.

## Rules

- **R1** `cg session start-gate` prints the short form when the session's badge file, the one the gate names today, can be
  read, holds an area and a project that aren't blank, and isn't marked as paused (`paused` is true). It reads the file after
  the pruning of old state files. In every other case, a badge file that
  can't be read and an invalid session ID included, it prints today's text, unchanged.
- **R2** The short form is, between the same `<user-prompt-submit-hook>` lines as today:

  ```text
  Session: area "<area>", project "<project>". For other work, or to resume a paused project (cg active lists them), run:
    cg session set-context --session-id <id> --area <area-slug> --project <project-slug>
  ```

  Area and project are neutralised and quoted, so a name can't add a line or read as cg's own text.
- **R3** When today's text would warn about a main worktree, one more line follows. So a `session.gateTemplate` without
  `{{worktree_warning}}` gets no warning in the short form either. In the session's own workspace:

  ```text
  ⚠️ You are in the MAIN worktree. Before writing files, move to a session worktree if your workflow uses them (cg worktree create <slug>).
  ```

  In another repository:

  ```text
  ⚠️ You are in the MAIN worktree of <repo>. Before writing files, move to a session worktree (cg worktree create --repo <repo> <slug>).
  ```

  In the sentence the path is printed as `session.QuotePath` does, in the command quoted for the shell. For a path that
  neutralising changed, the text in brackets is
  `(cg worktree create --repo with this repository's path; it holds characters cg doesn't print, so no command is given)`.
- **R4** Apart from that check, the short form doesn't use `session.gateTemplate`. It doesn't look for or list paused
  projects.
- **R5** Unchanged: which prompts get no text at all, the pruning of old state files, the hook and its settings, every
  template, and every other command. No new setting and no new state file.
- **R6** `docs/cg-subcommands.md` describes the short form where it describes the gate's template and the set-context
  block, and is corrected where the short form makes it wrong: the warning that names another repository, the gate in
  another workspace, the list of paused projects, and the notice that the lookup was incomplete.

## Acceptance criteria

- **A1** After `set-context`, the gate's output in a linked worktree is exactly the text of R2, with and without a
  `gateTemplate`.
- **A2** In the workspace's main worktree, and in that of another repository, the line of R3 follows. A path with a
  control character gives no command. With a `gateTemplate` without `{{worktree_warning}}`, no line follows.
- **A3** Today's text comes, byte for byte, when: there is no badge file; only a worktree is recorded; the area or the
  project is blank; the badge has a pause marker; the badge file is broken, or is a link; the session ID is invalid.
- **A4** After `cg session release`, and after `cg session pause`, the next message gets today's text; after `set-context`
  again, the short form.
- **A5** With a paused project in another worktree, the short form doesn't list it, and no lookup for paused projects
  runs. `cg active` lists it, and `set-context` for it prints how to resume it. Tests that check that lookup through the
  gate use a session that has recorded nothing, `TestNoPauseWarningOutsideGit` among them, so they go on testing it.
- **A6** A name with a line break, a quote or a control character stays on its line, inside its quotes.
- **A7** A slash command and a quick question still give no output after `set-context`.
- **A8** The tests pass on Linux, macOS and Windows.

## Known limit

A session that never records an area and a project gets the whole text on every message, as today.
