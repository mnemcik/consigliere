# Renaming projects and areas

cg is getting a rule for project and area names. The version you have still accepts any name and warns about the ones
that break the rule. **The next major version refuses them:** a session can't claim such a project or area, or resume
it when it is paused, until it is renamed. **In most workspaces cg renames them by itself** when a Claude Code session
starts. You can also do it yourself:

```bash
cg migrate names          # lists the names to change; changes nothing
cg migrate names --apply  # renames them
```

This page describes what happens by itself, what a rename changes and what it leaves to you, then how to rename by hand.

## What happens at session start

When a session starts in a workspace that has the session-start hook, cg looks at the landing branch, after its pull:

| What it finds | What it does |
|---|---|
| Names with a proposed new one; the workspace lands locally or by pushing | Renames them, as [`cg migrate names --apply`](#rename-with-cg-migrate-names---apply) does, and says so in one line |
| The same, but the landing branch here has commits that `origin` doesn't have | Changes nothing and says so. Push them, and a later start renames |
| The same, but the workspace lands through pull requests | Changes nothing. Claude offers you to run the command, which opens the pull request. It isn't offered while the branch of an earlier run exists |
| A name without a proposed one | Claude suggests a name and asks you |
| A link, a submodule, or a project with a submodule in it | Says that you have to rename it by hand |
| A pull that brought a rename from another machine | Moves the files git doesn't track to the new folders. An old folder with a `README.md` is a new project and stays |

The rename is a process of its own. The session waits for it for at most 5 seconds; what happens after that is said at
the next session start. Files are only counted, not named: when it says that git no longer ignores some, correct
`.gitignore` before your next commit (`git status` shows them).

Files that git doesn't track are moved only by the run that renames and right after the pull that brought a rename, never
at a later start: by then, the old folder can be a new project. When some stay, because their place is taken or the time
ran out, it says so once. A run that is killed, for example by a restart, can't say it. Move what stays by hand;
`.cg/renames.json` has the old and the new names.

When the rename fails, the reason is said once and each
later start tries again. `cg migrate names --apply` shows the full reason. The run ends after 10 minutes, for example when nobody answers a
window that asks for a password.

A rename, the commands that change the same files, such as `cg extension update` or `cg sync --apply`, and
`cg worktree land` while it moves the main checkout [take turns](extensions.md#one-command-at-a-time). A rename that had
to wait goes by the workspace's settings as they are after the wait. A rename at session start that finds one of them at
work for over a minute says nothing, and a later start tries again.

**An old name that came back** in a file, for example because another program saved what it had read before the rename:
commit and land it, then run `cg migrate names --apply`.

There is no setting to turn this off. A workspace without the hook is left alone: use the command there. What a rename
does to [branches](#rename-with-cg-migrate-names---apply) and [paused projects](#paused-projects) is described below. To
take a rename back, `git log -- .cg/renames.json` shows its commit for `git revert`; the next session start renames
again.

## The rule

A name is lower-case letters, digits, `.`, `_` and `-`. It starts with a letter or digit, doesn't end in `.`, is at
most 64 bytes long and isn't a Windows device name (`con`, `nul`, `com1`, …, also with an extension, such as
`nul.txt`). It is the same on Linux, macOS and Windows.

| Name | Valid | Proposed |
|---|---|---|
| `api-gateway` | yes | |
| `My Project` | no: upper case and a space | `my-project` |
| `Ops` | no: upper case | `ops` |
| `_archive` | no: starts with `_` | `archive` |

The name of a project is its folder in `projects/`; the name of an area is its file in `areas/`, without `.md`. Titles
and headings aren't names and can stay as they are.

## Rename with `cg migrate names --apply`

It renames everything on the landing branch that has a proposed name, as one commit. You can run it from any worktree;
you don't need to claim a project or area. The workspace has to be in git. Besides the main checkout, only a worktree
that has the landing branch gets the rename.

**Not in every repository:** when the workspace is a git submodule, was made with `git init --separate-git-dir`, or has
git's `core.worktree` set, the command refuses and changes nothing, because it can't confirm where the main checkout is. Rename
[by hand](#rename-a-project-or-an-area-by-hand) there, before the next major version. Also rename by hand when the separate git folder is itself called `.git`: run from
a linked worktree, the command can't always tell, and an ignored file in the way in the main checkout could be lost.

**What it changes:** the folder or file, and what refers to it:

- the project index, the areas index and the ideas backlog (the `Areas` column);
- `areas:` fields, in frontmatter or a `## Meta` section;
- Markdown links, links in HTML tags and wiki links that lead to it;
- paths written out in Markdown files, such as `projects/My Project/notes.md`, in text and in code;
- project keys in the `share` block of `.cg.json`. The project appears under its new name in the share repository at
  the next publish.

It also adds the rename to `.cg/renames.json`, the workspace's record of old and new names. Keep that file.

**How it lands:** the way your workspace lands. A pull request renames nothing until you merge it. When a step before
landing fails, nothing has changed: fix the cause the message gives and run it again. One such cause is a file that git
doesn't track where a new folder goes: move it away, or choose another name.

**What it leaves,** each named in the output:

- the old name in ordinary text, in files that aren't Markdown and in data that extensions keep. Change those by hand
  where they mean the project or area;
- a project or area without a proposed name. Choose one and give it with the ID from the list:

  ```bash
  cg migrate names --apply --name p-3f2a=my-project
  ```

- one that is only on another branch. Run the command again once that branch has landed;
- one that is a link or a submodule, or a project with a submodule in it: rename it by hand;
- links on disk that led to a renamed project or area: make them again;
- rules in `.gitignore` that spell the old name. Correct them before your next commit: the output names the files they no
  longer cover, and a session start says how many;
- files git doesn't track, when they can't be moved to the new folder, also because a folder has an access list. When the main checkout doesn't have the rename
  yet, as with a pull request, the output only says so: once it has it, look in the old folders and move them yourself.

**Take it back** with `git revert` and the commit from the output. The next run or session start renames again.

**Branches made before the rename** get the new names when you land them with `cg worktree land`: cg rebases the
branch, with the new names in each of its commits. You don't have to do anything first. When you and someone else
changed the same lines, you resolve that as in any rebase, or go back with `git rebase --abort`.

In these cases the branch lands as it is, can conflict with the rename or bring the old folder back, and the output
says why:

- it takes a rename back, gave the item another new name, or has a file under both names with different content;
- it changed the record of renames (`.cg/renames.json`) so that it can't be read, or removed or changed an entry there
  that this version of cg doesn't know;
- it lands through a pull request and has one open already, or has a merge of its own, or its copy on `origin` has
  commits that aren't from this branch.

The same goes for a branch that you land without `cg worktree land`, or that already has the landing branch merged
into it. If the old folder came back, the list says that the new name is taken: move the files to the new folder and
delete the old one. When only references came back, run `cg migrate names --apply` again.

While a [paused project](#paused-projects) isn't landed, its branch keeps the old name.

## What a rename touches

The rest of this page is for renaming by hand.

Change:

- the folder `projects/<name>/` or the file `areas/<name>.md`;
- the project index (`projects/TODO.md`): the `Folder` column for a project, the `Areas` column for an area;
- for an area, the areas index (`areas/INDEX.md`) and every `areas:` field, in frontmatter or a `## Meta` section;
- Markdown links and links in HTML tags (`src`, `href`, `srcset`, `poster`, `data`) to the folder, to a file in it, or to the area file;
- project keys in the `share` block of `.cg.json`;
- the `Areas` column of the ideas backlog (`ideas/BACKLOG.md`), and any other table that names an area;
- data that extensions keep ([below](#data-kept-by-extensions)).

`cg migrate names` lists all of these except the last two. It doesn't list the name in plain text or in wiki links
(`[[name]]`) either, nor a Markdown link whose target is on the next line, or a link written with HTML entities (`R&amp;D`). So search
for the old name as well.

Leave alone:

- session worktrees and their `session/<slug>` branches: cg has always given them valid names;
- badges (`.claude/session-context/`): old ones stay readable, and the next claim writes the new name;
- links between files inside the project's own folder that don't spell its name.

## Rename a project or an area by hand

You don't need to claim the project or area for any of this, so it also works after you have installed the major
version.

1. **Save the list.** Once an item is renamed, `cg migrate names` no longer lists it or its references.

   ```bash
   cg migrate names > ~/names-to-change.txt
   ```

2. **Check that nobody is working on it.** `cg active --all` lists the sessions with a claim. Finish the ones on this
   project or area first: a rename that lands while another branch edits the old folder can conflict there, or leave
   a file behind in the old folder. If the list says the project is paused, read [Paused projects](#paused-projects)
   first.

3. **Rename it in a session worktree.** `cg worktree create` prints the worktree's path; change to it before the
   rename. If a worktree of that name was left from earlier, the command reuses it, so check that the
   `git status` command below prints nothing.

   A new worktree starts from the landing branch. If the list names the item only in another worktree, whose branch
   hasn't landed, rename it in that worktree instead, or land that branch first.

   ```bash
   cg worktree create rename-my-project
   git status --porcelain --untracked-files=all
   git mv 'projects/My Project' projects/my-project
   ```

   For an area, `git mv 'areas/Ops.md' areas/ops.md`. When only upper and lower case change in the name of a *folder*,
   see [Only the case changes](#only-the-case-changes).

   Keep the single quotes around the old name in every command on this page: in double quotes, a shell would act on a
   `$` or a backtick in it. Write a single quote in the name as `'\''`. The commands also work in PowerShell, but not
   in `cmd.exe`. PowerShell takes curly single quotes (`‘ ’ ‚ ‛`) for quotes as well: there, write each single quote in
   the name twice, straight or curly. In the listing, `\"` stands for a double quote and `\\` for a backslash in the
   name. When the listing notes that a `?` in a name can stand for a character that can't be shown, don't copy the name
   from it: let the shell complete the name in the command instead (type its first letters, then Tab).

4. **Fix the references** in the saved list, file by file. In a link, a space may be written `%20`. A file inside the
   renamed folder is now under the new name.

5. **Search for what the list doesn't cover,** and fix what should change:

   ```bash
   git grep -n -i -F -e 'My Project' -e 'My%20Project'
   ```

6. **Commit the rename and the references together, and land them.** The worktree had no other changes (step 3), so
   `git add -A` adds nothing else.

   ```bash
   git add -A
   git commit -m 'Rename project My Project to my-project'
   cg worktree land
   ```

   If you renamed the item in another worktree, with work of its own that isn't finished, stage only the rename and the
   references, by name, and don't land yet: the rename lands with that work.

7. **Bring the rename everywhere else.** Pull it in every other clone. In each other worktree that still has the old
   folder, merge the landing branch (`git merge main`), or remove the worktree if you are done with it. First check
   that your [local `main` has the rename](#when-your-local-main-is-behind).

   Git leaves a folder behind when it holds files git doesn't track, such as `.DS_Store`. The list then still shows the
   old name there, and says that the new one is taken. Look at what is in the folder
   (`ls -A 'projects/My Project'`, or in PowerShell `Get-ChildItem -Force -LiteralPath 'projects/My Project'`), move
   what you need to the new folder and delete the old one.

8. **Check.** `cg migrate names` no longer lists the item. Look again after branches that were open during the rename
   have landed: a file they added can bring the old folder back. Move such a file to the new folder.

### When your local `main` is behind

The commands on this page take the landed rename from your local `main`. It can lack it: when the workspace lands
through a pull request that isn't merged yet, or when the main checkout had uncommitted changes, so that landing
couldn't update it. Check with `git ls-tree --name-only main projects/ areas/`, run at the top of the workspace, and
look for the new name. If the workspace lands by pushing, you can take the rename from the remote instead:
run `git fetch origin` and write `origin/main` for `main`. If its landing branch has another name, use that name.

## Only the case changes

On macOS and Windows, `Ops` and `ops` are usually the same folder to the file system, and `git mv` can't rename a
folder to itself. Go through a temporary name; this works on every system:

```bash
git mv projects/Ops projects/ops-tmp
git mv projects/ops-tmp projects/ops
```

A file (`git mv 'areas/Ops.md' areas/ops.md`) needs only one step.

When you merge or pull such a rename, a folder that holds files git doesn't track can keep its old spelling on disk.
`cg migrate names` then still lists it there. Rename it on disk, again through a temporary name:

```bash
mv projects/Ops projects/ops-tmp
mv projects/ops-tmp projects/ops
```

## Paused projects

A project paused with `/wrap pause` has its `resume.md` in its own worktree, on a branch that hasn't landed.
`cg migrate names` marks that worktree with "paused there". There the folder keeps its old name while the project is
paused.

**With `cg migrate names --apply` there is nothing more to do.** Resume the project under its new name, as usual.
`cg session set-context` finds the paused worktree, releases the claim of the session that paused it, and says that the
folder there still has the old name. Work in that folder, and don't create one with the new name: `cg worktree land`
usually renames it, with the references in the branch's commits. If the branch lands with the old name,
`cg migrate names` lists it again. You can pause and resume the project again before that.

**When the paused worktree is the only place that has the folder,** `--apply` can't rename it yet. You can resume it
under the name `cg migrate names` proposes, if nothing else has that name. The branch lands with the old name, and
`--apply` renames it after that.

### Rename a paused project by hand

A rename by hand isn't in the record, so cg doesn't know that the two names are one project. Rename the project in the
paused worktree as well, before you resume it:

**The project's folder is in the main checkout too** (the list names it as well):

1. Rename the project in a session worktree and land it, as above. Check that your
   [local `main` has the rename](#when-your-local-main-is-behind).
2. In the paused worktree (the list gives its path), commit what is left and rebase onto the landed rename. That
   renames the folder there too, `resume.md` included, and brings in the fixed references.

   ```bash
   git commit -a -m 'Pause notes'
   git -c merge.directoryRenames=true rebase main
   ```

   If the first command says that there is nothing to commit, go on. If the rebase stops with a conflict in the
   project index, both branches changed the project's row: keep the new folder name and the paused branch's other
   values (its status, for example), then go on with the rebase, with the same option as before:

   ```bash
   git add projects/TODO.md
   git -c merge.directoryRenames=true rebase --continue
   ```

   If the branch is also on `origin` (`/wrap pause` pushes it when the workspace lands by pushing), replace the copy
   there, or the next pause can't push:

   ```bash
   git push --force-with-lease origin HEAD
   ```

   Don't repeat the rename by hand instead: git would then stop on `resume.md` when the branch lands. References in
   lines that only this branch has still need the fix; run `cg migrate names` before the rebase to see them.

**The paused worktree is the only place that has the folder:** rename it there, fix the references the list shows and
commit. There is nothing to land first.

```bash
git mv 'projects/My Project' projects/my-project
git commit -a -m 'Rename project My Project to my-project'
```

In both cases, don't land the paused branch itself: it still holds paused work. Then resume the project under its new
name, as usual.

The session that paused the project keeps its claim on the old name, because resuming after a rename by hand doesn't
release it. `cg active` can go on listing it for a while. To remove it, take the session's ID from `cg active --json` and run
`cg session release --session-id '<id>'`.

## Data kept by extensions

An extension can keep a project's or an area's name in files of its own, such as reminders or a shopping list. cg
doesn't know those formats and doesn't list them. The search in step 5 finds them; each extension's documentation says
how to change them.

## When a name has no proposal

`cg migrate names` proposes nothing when the name leaves nothing usable (`###`), when the proposed name is taken, or
when two names would become the same one (`My Project` and `my project`). It says which, and `--apply` leaves the item.
Pick any valid name that is still free, and give it with `--name`, or rename by hand.

Names are compared exactly as they are stored. An accented letter can be stored in two ways, so on macOS a name such
as `Café` can appear as two items, or without the lines that use it. Give both the same new name, and rely on the
search in step 5.
