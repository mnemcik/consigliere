# Spec: reserved names for cg's own extensions (#440)

Implements the recommendation of [analysis.md](analysis.md), as agreed in
https://github.com/mnemcik/consigliere/issues/440#issuecomment-8012782187. Each scenario is one behaviour and maps to at
least one test. Written against `main` at `440d4c2`, with the agreed spec of #414 and its first pull request (#471) in
mind: this work starts after #414 is finished. Order and pull requests: [plan.md](plan.md).

Two points go beyond the agreement and need the owner's decision: **S1**, how long to wait between the cg release and
the renamed extensions (plan, step 3), and **S2**, that a failed install or update is undone completely for every
extension (C6).

## Terms

- **Reserved name:** `cg`, or a name that starts with `cg-`.
- **Installed name:** the `name` in an extension's manifest. **Catalogue name:** the part after `cg/` in
  `cg extension install cg/tmux`.
- **Entry:** an extension's record in `.cg.json`. It holds the installed name, the repository and the folder in it.
- **cg's repository:** `github.com/mnemcik/cg-extensions`, or a later address of it that is built into cg.
- **The checked commands:** `cg extension install`, `cg extension update`, and `cg init` when it restores an extension.
- **Refuse:** stop with an error before any extension is applied. Install and update have then changed nothing in the
  workspace, apart from the left-over ledger of C7; `cg init` has written its own files by then, as today. `--force` and `--switch-source` don't skip it, unless
  a scenario says so.
- **Rename:** an installed extension `x` becomes `cg-x`.

## A. Reserved names

- **A1** The checked commands refuse an extension with a reserved name, unless it comes from cg's repository or from a
  folder on this machine. The error names the extension and its source, and says that names starting with `cg-` are
  for cg's own extensions.
- **A2** cg's repository is recognised at any of its addresses in these spellings, and in no other:
  - `https://github.com/mnemcik/cg-extensions`
  - `ssh://git@github.com/mnemcik/cg-extensions` and `git@github.com:mnemcik/cg-extensions`

  each with or without `.git` and a final `/`, with or without the default port in the URL forms, with a user name or
  token in the https form, and in any letter case. So `http://`, an ssh host alias from the user's own configuration, a
  fork, and an address with any other character in it (`%`, `?`, `#`, `\`, a second `@`, a space) aren't cg's.
- **A3** A folder on this machine is an absolute path, or a `file://` address without a host or with `localhost`. A
  path that starts with two slashes or backslashes, also after `file://`, is a network share, and doesn't count.
- **A4** The environment variable that replaces the built-in catalogue (`CONSIGLIERE_EXTENSIONS_REGISTRY`) doesn't
  change A1 to A3.
- **A5** Install and update refuse a skill whose name starts with `cg-`, for target `claude`, from a source that A1
  doesn't accept. When the version installed from the same source already ships that skill, or `cg init` restores it, cg
  warns instead. The
  names of cg's own skills and commands stay refused for every extension, as today.
- **A6** An extension that is already installed and breaks A1 keeps working: its commands, launcher and hooks run, its
  git hooks stay approved, its pending files can be resolved, and it can be removed. Other extensions can be updated by
  name. Updating it is refused, and so are `cg extension update` for all and `cg init` on a machine without its source.
  The error says how to remove it.

## B. One source for each name

- **B1** `cg extension install` refuses an extension whose name is already installed from another source. The error
  names both sources and gives the option `--switch-source`. This holds for every extension.
- **B2** With `--switch-source` the new source replaces the old one. Files are treated as in an install from the same
  source, so the user's edited notes and templates are kept. Without another source to switch from, the option has no
  effect.
- **B3** Two sources are the same when they are
  - one repository on one host, whatever the spelling: https or ssh, user name, default port, `.git`, a final `/`; the
    letter case of the path counts, except for cg's repository; or
  - one folder on this machine, whatever the spelling; or
  - two addresses of cg's repository (A2); or
  - otherwise, the same text.

  The folder inside the repository doesn't count, so an extension that moves within its repository isn't refused.
- **B4** `--switch-source` never renames an extension (C1) and never makes A1 accept one.

## C. The rename

- **C1** The checked commands rename an installed `x` when all of these hold: the new manifest's name is `cg-x`; it comes
  from the same source (B3) and the same folder as the entry `x`; A1 accepts it; and `x` isn't itself a reserved name.
  This includes `cg extension install` of `cg-x`, which then installs no second copy, and `cg init` for an entry that
  records no commit.
- **C2** After a rename, only the new name is in `.cg.json`, the ledger folder, the hook files, the git-hook scripts,
  `.claude/settings.json` and the markers in `CLAUDE.md`, `.gitignore` and the notes index. Each hook is registered
  once. The entry keeps its place in `.cg.json`. The git hooks are approved as after any update.
- **C3** The extension's text stays where it stands in `CLAUDE.md`, `.gitignore` and the notes index, with the text
  around it unchanged. The new version's text replaces the old between the markers, as in any update.
- **C4** Notes, templates and skill files keep their paths, and the rules for an update without a rename apply: an
  edited file is kept or left pending, and a deleted one stays deleted.
- **C5** cg refuses, and names the extensions and what to do:
  - any other change of an extension's name, or a rename from a source A1 doesn't accept;
  - a rename when `cg-x` is already installed as well; the user removes `x`;
  - installing an old version named `x` when `cg-x` from the same source and folder is installed;
  - a rename when the text of one block stands under both names in a file;
  - a rename when `.cg.json` lists `x` twice, which only a hand edit does;
  - a rename when the ledger of `x` is missing, because only it says what has the old name; the user restores it from
    git, or, when git has no copy, removes `x`, deletes its old texts and hooks by hand and installs it again.
- **C6** When an install, an update, a rename or a restore by `cg init` fails before it is recorded in `.cg.json`, every
  file of that extension is as it was before, and the old version keeps working. In a run over several extensions, those
  already finished stay as they are and are recorded in `.cg.json`, also in `cg init`. *(S2: this covers every
  extension, not only a rename.)* Exception: when an extension of the run fails, and its entry records a source that
  this run fetched, cg removes that source again, also when another extension of the run was already applied from it.
  That one stays recorded, but its commands don't run until the failure is fixed and `cg init --force` has run; after an
  update, the error says so.
- **C7** When a rename is cut off (the machine stops, the process is killed) before `.cg.json` has the new name, running
  `cg extension update` or the same install again finishes it, with the result of C2 to C4, as long as the source has no
  newer version by then. Once `.cg.json` has the new
  name, the rename counts as done, and only the old ledger can be left. The next install, update or removal of any
  extension first deletes such a ledger: one of `x`, while `.cg.json` has `cg-x` from a source A1 accepts and no `x`.
- **C8** After a rename, cg says that `x` is now called `cg-x`, and once at the end of the run that open agent sessions
  have to be restarted.
- **C9** Until someone updates, `x` works as before with the new cg.

## D. What users type

- **D1** When `cg extension remove`, `update`, `diff` or `resolve` is given `x`, which isn't installed, and `cg-x` is,
  the error gives the new name.
- **D2** When the catalogue has no `cg-x` but has `x`, the error of `cg extension install cg/cg-x` says to use `cg/x`.
- **D3** The summary of an install from a catalogue shows the name the user typed (`cg/tmux`) as the source, and
  `cg-tmux` as what was installed.

## E. The extensions and the registry

- **E1** Each of the 14 manifests in cg-extensions has the name `cg-` plus its folder, is a version 2 manifest, and has
  `requires.cg` set to the release that brings A to D, or higher. The folders, catalogue names, commands and skills
  don't change.
- **E2** cg-extensions' CI fails when a manifest's name isn't `cg-` plus its folder.
- **E3** Text an extension ships that contains its own installed name has the new one: the notes of `1password`,
  `obsidian` and `spec-driven`, the `CLAUDE.md` text of `gh-account-resolver`, and any other text that names an
  installed extension, its hook file or its markers. The READMEs show `cg/tmux` for installing and `cg-tmux` for
  updating and removing.
- **E4** Each extension gets a new minor version. Its changelog says what the rename changes in a workspace, to update cg
  first on every machine that shares it, and to restart open sessions.
- **E5** The registry's schema refuses a catalogue entry with a reserved name. All 14 entries have the new versions.
- **E6** A cg that is too old refuses to install a renamed extension. From cg 2.0 on, the error gives the version it
  needs.

## Documentation

- `docs/extensions.md`: installed name and catalogue name; reserved names (A); one source for each name (B), which
  closes the open point about equal names; the rename, with what an older cg does (its `cg extension update` stops until
  cg is updated); that an update that was cut off should be run again before anything else is done with that extension;
  that a rename should be committed before others change their extensions in the same workspace; and that
  the user's own files that name an old hook file, such as a permission rule, have to be changed by hand.
- `EXTENSIONS.md`: the reserved names for authors, that a fork has to rename its copies, and that these renames aren't
  major versions.
- The READMEs of cg-extensions and the registry, and the description of `name` in both of the registry's schemas.

## Not changed

- An extension's own settings and state, also where they contain its old name: git config keys (`bundle-backup.dest`),
  folders (`.claude/gh-account-resolver/`), status files and environment variables.
- Commands, the names of existing skills, and the paths of notes and templates. If someone else's extension has one of
  those first, cg refuses its own extension and names both, as today.
- What `Manifest.Validate` accepts, and the format of `.cg.json` and the ledger.
- A command other than the one that was cut off. An update that is cut off can leave a hook or text that no ledger
  records, today as after a rename (C7). Running the update again settles it. Removing `x` instead, installing it from
  another source, or an update that meets a newer version by then can leave those parts behind, or a note pending. The documentation says to run the update again first.
- `cg extension remove` when it fails partway: that part of #449 stays there.
- Two cg runs at the same time in one workspace.
- A name isn't a signature. The rule says which repository an extension comes from, and extensions still aren't signed.
