# Project Structure — File Conventions & Workflow

## Meta

- **Category:** process
- **Tags:** `project-structure`, `knowledge-base-structure`, `workflow`, `ai-instructions`
- **Framework note:** shipped by Consigliere and loaded on demand when creating a project or working with project files. Safe to edit for your workspace.

## Summary

Each project lives in its own folder under `projects/`, named for the project slug, and contains four standard files. This note holds the full mechanics: the file-purpose tables, the rules for working with project files, projects with no finish line, index rows (identity, numbering, conflicts), the new-project workflow, and the per-session update checklist. The one-line overview and the two load-bearing rules (read `README.md` first; keep files current) stay inline in `CLAUDE.md`.

## Standard Files

Every project folder contains these files:

| File | Purpose | Template |
|------|---------|----------|
| `README.md` | **Main project file.** Current state, goals, scope, stakeholders, dependencies. This is the authoritative source of truth for the project. Must stay concise — no historical baggage. | `templates/project/README.md` |
| `decisions.md` | **Decisions log.** Append-only. Each decision has a status (`active`, `superseded`, `reversed`) to prevent AI tools from misinterpreting old decisions. | `templates/project/decisions.md` |
| `todo.md` | **Action items.** Checkbox list of what needs doing. "What's next" when picking up a project. | `templates/project/todo.md` |
| `log.md` | **Activity log.** Chronological record of what happened — session summaries, findings, trial results, meeting notes. Newest first. | `templates/project/log.md` |

## Optional Files

| File | When to use | Template |
|------|-------------|----------|
| `references.md` | When a project accumulates external links (Slack threads, Confluence pages, repos, tickets). | `templates/project/references.md` |
| `resume.md` | **Transient — written by `/wrap pause`, not authored by hand.** Captures the in-flight cursor (active todo item, mental context, dirty state, next concrete action) so a mid-work session can be picked up later. It lives in the paused session's worktree, committed to its unlanded branch, not in the main checkout; `cg session set-context` and the session-start gate say where. The Session-Start Rule reads it, surfaces it, and **deletes it and commits the deletion**, with the command that `cg session set-context` prints for it, once the user confirms work has resumed (`cg worktree land` refuses to land it); a paused project should therefore have at most one, and a project that is not paused should have none. Durable content belongs in `log.md` or `decisions.md`, not here. | `templates/project/resume.md` |
| Any other file/folder | Project-specific content (e.g., `trials/`, `candidates.md`, `adr-draft.md`). Freeform — no template needed. | — |

## Rules for Working with Project Files

1. **Always read `README.md` first** when starting work on a project. It has the current state.
2. **Keep `README.md` concise.** It should answer "what is this project and where does it stand" — nothing more. No decision history, no session logs, no link collections.
3. **Record every decision in `decisions.md`**, not in README.md. Use the structured format with status. When a decision is superseded, update the old entry's status to `superseded` and add a `Superseded by: DEC-XXX` line — do not delete old decisions.
4. **Update `todo.md`** whenever new actions are identified or completed. This is the first place to look for "what's next" on a project. When a task is done, close **every** open item that describes it — search the project folder for its key terms, since the same task is often recorded more than once — and before adding an item, check that none already covers it.
5. **Log session activity in `log.md`** at the end of any session that produced meaningful progress, findings, or outcomes for the project. Keep entries brief — bullet points, not essays.
6. **Move external links to `references.md`** rather than accumulating them in README.md. Create the file on first use.
7. **Project-specific files** can be added freely. Reference them from README.md with relative links.
8. **One project owns each piece of work.** A project's implementation work, bugs, plans and roadmap live only in that project's folder. Another project may name it as a dependency and say how it uses it, but doesn't track its work. Work found in one project that belongs to another moves there (as an item in that project's `todo.md`); it isn't kept as a shared todo in both.
9. **Before starting an old todo item, check the live system first.** Work tracked in another project may already have done it, and its session may not have ticked it here. If it is done, tick it, pointing to the evidence (commit, decision or log entry), instead of doing it again.

## Projects With No Finish Line — `## Standard to Maintain`

Some projects are recurring duties: a weekly review, a standing monitoring pass, an ongoing membership. They generate work indefinitely and can never be `done`. **The discriminator is a README heading, not the status.** A project README carries **exactly one** of:

- **`## Goals`** — the project terminates. Chase it toward its goals, and treat having no open task as stalled.
- **`## Standard to Maintain`** — the project is a standing duty. The section answers *what does "in good shape" look like?* **Never chase it for an outcome; having no open task is normal for it, not stalled.**

A README with neither heading has not been classified yet. That is a gap to fix, not a third kind of project.

**Why a heading and not a status value.** `status` is a lifecycle axis: where the work sits right now (`defining` → `in-progress` → `done` | `on-hold`). Whether a project has a finish line is a permanent property, not a position in that lifecycle. Folding it into `status` would lose the ability to say a standing duty is paused for a month (`on-hold`) or has been dropped (`done`). Standing projects keep the normal status vocabulary.

**Where they sit in the index.** In `projects/TODO.md`, standing projects go in the `## Standing Commitments` table, below `## Active Projects`, with the same columns. A standing project is never picked as the next thing to work on, whichever table its row sits in (see [`selecting-next-project.md`](selecting-next-project.md)): a recurring duty is not pickable work. Standing projects are still reviewed on their own cadence; that is their point. An index created before this table existed may lack it; add the heading and an empty table the first time a standing project needs a row. `cg status` counts a project as standing when its row is in that table or its README carries `## Standard to Maintain`, and reports standing projects apart from the active count.

**The guard.** If you can write a real finish line, it is a normal project. `## Standard to Maintain` is not a way to avoid defining goals, and it is not for long-running work that does eventually end.

## Index Rows — Identity, Numbering, Conflicts

These rules hold for both indexes: the project index and the idea backlog.

1. **An item is identified by its slug**: the project's folder, the idea's file. Refer to it by slug or link, never by a row number. Rank in the project index is row order.
2. **Leave any `#` column empty in a new row, and never renumber.** An index may have a `#` column. Idea numbers that records cite must keep pointing at their idea, and project numbers are not the rank (row order is) and go stale once rows move. Existing project numbers may be cleared where nothing in the workspace's records cites them: a session clears them when the owner says so, never on its own, and never renumbers. Before clearing, it searches its checkout's tracked files (the index itself excluded) for citations of those numbers; it tells the owner what the search covered, and if it finds any, it shows the owner what it found and clears only if the owner, having seen it, still says so. For branches not yet landed it takes the owner's word.
3. **An index's own note wins until the owner changes it.** The note is the text above the index's tables. A session about to add or move a row in an index whose note asks for numbering or renumbering follows the note and, unless the index carries the line `<!-- cg: index numbering kept deliberately -->`, tells the owner once in that session that the note conflicts with this rule; once the note is dropped or the marker added, the notice stops. A session never edits an index's note on its own; it proposes the change, and makes it when the owner says so.
4. **On a conflict, keep both rows.** When a rebase or merge conflicts on an index because both sides added rows, keep both rows (in the project index, in rank order). There is no number to fix up.
5. **The columns cg reads from the project index** are `Project`, `Status`, `Areas` and `Folder`, by header name, in any order and any case; other columns are ignored. A table whose header doesn't name all four is read by position as `# | Project | Status | Areas | Folder`. Keep the four names in the header. A cg older than 2.3.0 reads every table by position: it reads a table without `#` as no projects and a table with reordered columns into the wrong fields. So don't drop the `#` column or reorder the four columns while any machine that reads the workspace runs an older cg.
6. **The `#` column is no longer needed.** cg reads the project index by column name since 2.3.0, and the `cg init` that ships this text creates both indexes without the `#` column. In an index that still has it, a session drops it when the owner says so, once every cg that reads the workspace, on every machine, is 2.3.0 or newer: an older cg reads a project index without `#` as no projects at all. In the idea backlog, only where no record cites an idea number, or once those citations name the idea's slug. No session drops the column without the owner's word, and cg never drops it. Before dropping, the session checks what it can: that its own cg is 2.3.0 or newer, and, for the idea backlog, that none of its checkout's tracked files (the index itself excluded) cites an idea number without also naming the idea's slug. It tells the owner what the search covered. If a check fails, it shows the owner what it found and drops the column only if the owner, having seen it, still says so. For other machines, and for branches not yet landed, it takes the owner's word.

## Creating a New Project

1. Create the folder: `projects/{slug}/`
2. Copy the 4 standard templates (`README.md`, `decisions.md`, `todo.md`, `log.md`) from `templates/project/` into the folder
3. Fill in README.md with project details. Keep `## Goals` if the project terminates; replace it with `## Standard to Maintain` if it is a recurring duty with no finish line (see above)
4. Add the project to `projects/TODO.md`: the `## Active Projects` table, or `## Standing Commitments` for a project whose README carries `## Standard to Maintain`; leave any `#` empty, the slug identifies it (see [Index Rows](#index-rows--identity-numbering-conflicts))
5. Create an initial entry in `log.md` recording when and why the project was started

## Keeping Project Files Up to Date

Claude MUST keep project files current during every session that touches a project:

- **README.md**: Update status, scope, stakeholders, or dependencies if any changed during the session.
- **decisions.md**: Append any decisions made. Mark superseded decisions.
- **todo.md**: Check off completed items — every copy of each, including checklists in side files. Add new items discovered during the session, unless an existing item already covers them.
- **log.md**: Add a dated entry summarizing what was done or learned.
- **references.md**: Add any new external links encountered.

**This is not optional.** Stale project files are worse than no files — they mislead future sessions.
