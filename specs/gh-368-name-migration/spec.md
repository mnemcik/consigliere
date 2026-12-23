# Spec — find and rename project and area names that break the name rule (#368)

Implements the owner's answers on the analysis ([issue
comment](https://github.com/mnemcik/consigliere/issues/368#issuecomment-7843676758)): decisions 1–4 of
[analysis.md](analysis.md#open-decisions) as proposed. Each scenario below is one behaviour and maps to at least one
test, except P (a documented procedure, checked by hand). [plan.md](plan.md) says how it is delivered. Written against
`main` at `3f4815a` (2.6.1) and #367 at `6384108`.

Where this spec settles a detail the analysis left open or changes its wording, it is listed in [Changes since the
analysis](#changes-since-the-analysis).

## Terms

- **Name:** what #343's agreed spec calls a name: it matches `^[a-z0-9][a-z0-9._-]*$`, doesn't end in `.`, is at most
  64 bytes long and isn't a Windows device name (`con`, `nul.txt`, …), on every platform.
- **Checkout:** the workspace as checked out in one worktree of its repository (`session.Checkouts`), the caller's own
  first.
- **Project folder:** an entry of a checkout's `projects/` that is a directory. **Area file:** an entry of its
  `areas/` whose name ends in `.md` and that is a file, other than `INDEX.md`, the configured areas index, `.md`
  itself and macOS companion files (`._*`). Its area name is the file name without `.md`. A folder in `projects/` that
  starts with `.` is left out (a tool's folder, not a project) unless it holds a `README.md` or `resume.md`. An entry
  that is a link counts by its own name and what it leads to, but nothing is read through it.
- **Item:** a project folder or area file whose name isn't a name. Entries of one kind spelled the same, byte for
  byte, in several checkouts are one item.
- **Reference:** a place in a checkout that names the item in one of the forms R1–R5.
- **Configured:** as the checkout's own `.cg.json` says (index paths, `share`), with cg's default index paths where it
  says nothing. For the caller's own checkout this is the configuration cg loads to recognise the workspace, as every
  command does, so one that fails to load is an error (L3). Another checkout's is read like every searched file; one
  that L8 doesn't search, or that can't be parsed, is reported and the defaults apply. The search for R5 follows L8 in
  every checkout.
- **The procedure's address:** `https://github.com/mnemcik/consigliere/blob/main/docs/renaming-projects-and-areas.md`.

## The listing: `cg migrate names` (L)

- **L1** WHEN it runs in a workspace with `projects/My Project/` and `areas/Ops.md` THEN it lists both items, each
  with what breaks the rule, the proposed name (`my-project`, `ops`), the checkouts that hold it and its references
  with file and line; it exits 0 and writes nothing.
- **L2** WHEN no item exists THEN it exits 0 and prints one line: every project folder and area file has a valid name;
  or, when anything of L7 or L8 applies, that none was found in what was checked. L9's closing notes are left out.
- **L3** WHEN it runs outside a workspace (no `.cg.json`, or one that can't be read or parsed, as for `cg migrate`),
  or with an argument or an unknown flag (`--apply` included, before or after `names`), THEN it fails with exit 1 and
  writes nothing. An existing failure class keeps its exit code; finding items is never a failure.
- **L4** WHEN `projects/My Project/` is in the main checkout and two worktrees THEN it is one item naming all three
  checkouts. WHEN it is only in another worktree THEN that worktree is the one named.
- **L5** WHEN a checkout's `projects/<item>/resume.md` exists, as the start gate finds it, THEN that checkout is
  marked as holding the paused project, with the instruction to rename it there as well.
- **L6** What breaks the rule is said in words, every reason that applies: a character a name can't hold (upper case
  and spaces included), a first character that isn't a letter or digit, a final `.`, more than 64 bytes, a Windows
  device name. The reasons are empty exactly when the string is a name.
- **L7** WHEN the other worktrees can't be listed (git fails, or takes longer than 5 seconds) and a `.git` entry
  exists at or above the workspace root THEN the listing covers the caller's checkout and says on stderr that others
  weren't checked. With no `.git` entry there is no such line.
- **L8** WHEN `projects/`, `areas/`, or a file that would be searched for references can't be read, is a link, or is
  larger than 4 MiB, THEN the listing says what was not searched, and carries on. A missing `projects/`, `areas/` or
  index, and a worktree whose folder is gone, count as empty and aren't reported.
- **L9** WHEN there are items THEN the output ends with what the listing doesn't cover (plain-text mentions, wiki
  links, data kept by extensions), that nothing was changed, and the address of the rename procedure (P). Every folder
  name, file name and path any scenario here prints is neutralised.
- **L10** WHEN `cg migrate` runs without `names` THEN it behaves as today, `--apply` included.

### Proposed names (N)

- **N1** The proposal is made in this order: lower-case; each run of characters outside `[a-z0-9._-]` becomes one `-`;
  cut to 64 bytes; leading characters that aren't a letter or digit, and trailing `.` and `-`, are removed.
- **N2** There is no proposal, and the listing says why, WHEN the result isn't a name (`###`, `CON`), WHEN it equals,
  upper and lower case taken as the same, the name of any other entry in a checkout that holds the item (for an area,
  the entry `<proposal>.md`; so `_index.md` never gets `index`, which is `INDEX.md` on macOS and Windows), or WHEN it
  equals the proposal of another item of the same kind in such a checkout (`My Project` and `my project`: neither gets
  one). One blocked checkout blocks the item, and the reason names that checkout.
- **N3** The item itself never blocks its own proposal, so `Ops` gets `ops` on a case-insensitive file system too.
- **N4** WHEN the proposed name exists only in a checkout that doesn't hold the item THEN the proposal stands, with a
  note naming that checkout (usually the same item, already renamed there).

### References (R)

Looked up in every checkout that holds the item:

- **R1** a row of the project index (the configured one) whose `Folder` cell gives the project's folder, or whose
  `Areas` cell lists the area, read as `cg match` reads the index;
- **R2** a table row of the areas index (the configured one) with a cell that is the area name, with or without
  backticks, or a link to its file;
- **R3** an `areas:` field that lists the area, in frontmatter (flow list, block list or a comma-separated scalar) or
  as an `**Areas:**` bullet of a `## Meta` section, in any searched Markdown file. The line is the element's own in a
  block list;
- **R4** a Markdown link, inline (images included) or a reference definition, whose target resolves to the project
  folder, anything in it, or the area file. An anchor, a query and a link title are ignored; `%20`, `<…>`, spaces
  written as they are (`(../projects/My Project/README.md)`, which `cg match` also reads) and balanced parentheses are
  understood; a target starting with `/` is taken from the workspace root. A link is listed only when its target
  spells the item's name: a link between two files inside `projects/My Project/` that doesn't, keeps working after the
  rename;
- **R5** a project key in the `share` block of `.cg.json`.

And:

- **R6** Every `.md` file of the checkout is searched, except under `.git`, `node_modules` and a folder that is itself
  a git checkout. Links in code blocks are listed as well.
- **R7** One line is listed once per item, with each form it matched. Checkouts are compared by file and line text,
  not line number: a line whose text the same file already gave in an earlier checkout isn't listed again, and the
  number shown is the earlier one's. A reference not in the first checkout that holds the item names its checkout.
- **R8** References are compared byte for byte, percent-decoding aside, also where `cg match` ignores case: a link
  already spelled `ops` isn't listed for `Ops`.
- **R9** WHEN an item has no reference THEN the listing says so.

## The warning in `set-context` (W)

- **W1** WHEN a claim's project, or an element of its comma-separated area list with spaces around it removed, isn't a
  name THEN the badge is written exactly as today, exit code and stdout included, and stderr carries one warning per
  such value: the flag, the value (neutralised), that the next major version of cg refuses it, what breaks the rule,
  and this fixed advice: if a folder or file has this name, run `cg migrate names`, and the address of the procedure.
  cg doesn't look the folder or file up. A repeated element is warned about once.
- **W2** WHEN an element of the area list is empty (`a,,b`) THEN its warning says that the list has an empty element
  and that the next major version refuses it, without the pointer (there is nothing to rename).
- **W3** The warnings are printed once the badge is written, also when a later step (`--worktree`, the hand-over)
  fails.
- **W4** WHEN every value is a name (`--area 'platform, billing'` included) THEN there is no warning. A claim that
  isn't written, and `--worktree` alone, print none.

## The start gate (G)

- **G1** WHEN the gate's paused-project notice lists a project whose folder isn't a name THEN that entry says, on its
  own line, that the next major version of cg refuses the name and names `cg migrate names`.
- **G2** WHEN every listed project has a name THEN the gate's text is unchanged. There is no gate line for items that
  aren't paused (decision 4).

## The rename procedure (P)

`docs/renaming-projects-and-areas.md`, the page every pointer above gives the address of. It covers:

- **P1** the name rule, and what a rename changes and doesn't: the folder or file, R1–R5, and extension data; not
  worktrees, `session/<slug>` branches or badges;
- **P2** the order: save the listing's output (after the rename it no longer lists the item); check with `cg active`
  that no other live session works on the item; rename and fix the references in one commit in a session worktree;
  land it; pull it in every other clone; merge it into, or remove, each worktree that still holds the old folder;
  check that the old path hasn't come back once older branches land;
- **P3** a rename that only changes case on a case-insensitive file system, with commands that work on macOS and
  Windows;
- **P4** a paused project: renamed on the landing branch first when its folder is there too, then the same rename in
  its own worktree before it resumes;
- **P5** extension data: each extension's own documentation;
- **P6** that neither the listing nor a rename needs a claim, so a workspace that already runs the major version can
  still do both.

Checked by hand before the PR opens, with the result in its description: following the page for a project, an area, a
case-only rename on a case-insensitive file system and a paused project, `cg migrate names` then lists nothing, and
#367's build accepts the new names and resumes the project.

## Order of release

- **O1** This ships in a 2.x minor release (`feat:`), which is out for at least 14 days before #367 merges.
- **O2** #343 is amended (text below). The owner's agreement to this spec covers it, and it is posted on #343 as an
  agreement comment for the owner, as every amendment is. #367's author carries it out; this PR doesn't touch #367.

> **Amendment to #343's spec (N3, D1, D2 and Q5), decision 3 of #368.** The error with which `set-context` refuses a
> project or area that isn't a name (not an empty list element, where nothing can be renamed) also names `cg migrate
> names` and the address of the rename procedure (`docs/renaming-projects-and-areas.md`), and so does the `BREAKING
> CHANGE:` footer. #368's warning in `set-context` is removed, since the refusal replaces it; the start gate's marker
> says that cg refuses the name, not that the next major version will. Every text that #368 added about the next major
> version (`docs/cg-subcommands.md`, the procedure page, help texts) then says what cg does now, and #367's own
> sentence in `docs/cg-subcommands.md` that such a folder has to be renamed points at the procedure. The name rule in
> `internal/session` that #368 brought to `main` is used as it is. #367 merges no earlier than 14 days after the 2.x
> release that ships #368, and still only on the owner's go.

## Not changed

- cg renames nothing and rewrites no file; `set-context` in 2.x still accepts every value it accepts today.
- `cg active`, `cg match`, `cg status`, `cg tags`, the status line, badges and the badge file format.
- The templates: no workspace file changes on `cg sync`.

## Documentation

`docs/cg-subcommands.md` (the subcommand table, a section on `cg migrate names`, the claim-time warning, the paused
notice's marker), the README's command table, `cg migrate names --help`, and a pointer to it in `cg migrate --help`.

## Changes since the analysis

1. **R4's condition that the link spells the name.** The analysis lists every link that resolves to the folder. That
   would include each link between files inside the project, none of which a rename breaks.
2. **Left out:** folders in `projects/` that start with `.` (with the exception under Terms), a configured areas index
   with another file name, `areas/.md` and `areas/._*`, and Markdown under `.git`, `node_modules` and nested git
   checkouts (R6).
3. **N2 ignores case when it compares with other entries.** The analysis compares byte for byte, so that `Ops` can
   become `ops`; that still works (N3), and a proposal can no longer land on `INDEX.md`. References stay byte for byte
   (R8).
4. **R7:** one reference repeated across checkouts is listed once. The analysis merges items across checkouts but
   doesn't say what happens to their references.
5. **L7 and L8:** the listing says when it is incomplete.
6. **W2:** an empty list element is refused by #367 too, so it gets a warning, but nothing can be renamed.
7. **The rule's code comes with this item,** because it ships before #367: the same rule and wording as on #367's
   branch, which then drops its copy (O2).
8. **The caller's own `.cg.json`** is loaded as every command loads it, so also through a link; the search for R5
   doesn't read it through one. The analysis reads nothing through a link.
