# Spec: follow-ups from the install checks (#414)

Implements the recommendation of [analysis.md](analysis.md). Each scenario is one behaviour and maps to at least one
test. Point 1 of the issue is handled separately. Written against `main` at `f1964c4`. Order and pull requests:
[plan.md](plan.md).

## Terms

- **Destination:** the workspace path an extension's file is installed to: a hook wrapper, git-hook script, note,
  template or skill file.
- **May be one file:** two paths that, once cleaned (`./x` is `x`), are the same as `destKey` compares them, or that
  lead to one place on disk. Letter case, composed or decomposed Unicode letters (new here), invisible formatting
  characters, trailing spaces and dots, and what follows a colon don't count. Used to refuse. For two names, the answer
  is the same on every system.
- **Is one file here:** two paths that lead to one place on this machine's disk. Used to keep or delete.
- **The checked commands:** `cg extension install`, `cg extension update`, and `cg init` when it restores an extension.
- **Refuse:** stop with an error before anything in the workspace changes. `--force` doesn't skip it.

## A. One comparison for every kind of file

- **A1** The checked commands refuse an extension with two destinations that may be one file, on every system. This
  covers hook wrappers, git-hook scripts, notes, templates and skill files, in any combination, and a note or template
  inside the folder of one of its own skills. The error names both and says to give one another name. Still fine: one
  wrapper used by several hook entries, and one skill file installed for several targets, also when one target's folder
  is a link to the other's.
- **A2** The checked commands refuse a hook path that may be one file with a hook path of another extension, with the
  error and the exceptions of #415 (its C1 to C5). Two installed extensions that already have such a pair keep working.
  As in #415, updating one is refused until one of them is removed or its new version drops the file.
- **A3** The checked commands treat a hook wrapper, git-hook script, note or template as renamed when the ledger
  records it under a name that differs from the new one only in ways `destKey` ignores. The rest of the run then goes
  as if the file had always had the new name:
  - An unedited file gets the new version. A note or template the user edited is kept or left pending, and one the user
    deleted stays deleted, by the rules for an update without a rename.
  - A hook is registered once, under the new name, and a git-hook script stays approved.
  - A file that moves between notes, templates and skill files in the same update isn't lost either.

  It isn't a rename when a file has the old name and the new name doesn't lead to it, as on Linux. Then the new file is
  installed, and the old one is handled as a dropped file is today, so one the user edited stays. When only the new
  name exists, or neither does, it is a rename.
- **A4** Where both names lead to one file (macOS, Windows), a renamed file gets its new name on disk too, whether or
  not its content changes. The same goes for a file whose name on disk differs in this way from the one the ledger
  already has, for example after a clone in which git kept the old name.
  - Where git still tracks the old name, cg says so and gives the `git mv` command, as it does for skill files. It says
    nothing when the name on disk didn't change.
  - If applying the extension's files fails, the old name comes back.
  - cg renames only files the ledger records, never a file of the user's own, and leaves the names of folders as they
    are.
- **A5** Removing an extension, or updating it to a version that drops a file, keeps that file when it is one file here
  with a file of another installed extension. A file that only may be one file with it is removed as usual. (#415
  used one comparison for refusing and for keeping; this changes that.)
- **A6** An extension whose ledger can't be read counts as having every hook path that may be one file with a path of
  its form, both when cg refuses and when it keeps.
- **A7** An update on Windows from a version installed under a name with trailing spaces or dots still works as #406
  (H1 to H3) describes.
- **A8** An older git-hook path (#406) isn't approved when it may be one file with a hook path another extension
  records.

## B. One rule for names

- **B1** The checked commands refuse a destination in which the name of a file or folder contains a control character
  (U+0000 to U+001F, U+007F to U+009F).
- **B2** They refuse a note, template or skill file when the name of a file or folder in its destination is a Windows
  device name, by the rule badge names use (`nul`, `con.md`, `COM1.txt`), on every system. Hook files can't have one,
  because the extension's name comes first.
- **B3** They refuse a skill file whose path leads to that skill's `SKILL.local.md`, for example by its Windows short
  name or through a link. `cg extension remove`, and an update that drops such a file, refuse to delete it. The error
  names both files. A `SKILL.local.md` that is itself a link to a skill file is fine, as today.
- **B4** cg never writes a script whose name has a control character to the list of approved git hooks. It reports such
  a script as not approved, without the advice to install or update the extension again.
- **B5** An extension that is already installed and breaks A1, A2, B1 or B2 keeps working: its commands run, its git
  hooks stay approved (except for A8 and B4), its pending files can be resolved, and it can be removed. Only the
  checked commands refuse it. On a new machine that includes `cg init`, which, as for every refusal today, then
  restores no extension. The error names the extension and says to remove it with `cg extension remove` or have its
  author rename the file.

## C. Reading ledgers and sources

- **C1** `cg migrate` reads the ledgers of the extensions in `.cg.json`, with the checks every other command uses. When
  one can't be read or is refused, it stops before changing anything, with an error that names the ledger file. A file
  in `.cg/ext/` that belongs to no installed extension is ignored.
- **C2** `cg migrate` leaves a note alone when an installed extension's ledger records it under a name that is the same
  as `destKey` compares them, for example `./notes/x.md`.
- **C3** When cg has no earlier source of an extension, it reads none. A `cg-extension.json` in the current folder has
  no effect on `cg extension remove`.
- **C4** A ledger with a skill for a target this cg doesn't know is refused on load when one of the skill's files is a
  `SKILL.local.md` directly in any folder named after the skill. Today only the first such folder in the path counts.

## Documentation

`docs/extensions.md`: the hook section no longer says that names differing only by case aren't compared; the list of
refusals gains A1 and B1 to B3.

## Not changed

- Install paths, the ledger format, and what `Manifest.Validate` accepts.
- Colons and backslashes in names: refused for skill files, accepted for notes and templates, as today.
- The spelling of a skill file's name after a failed update (#452). For the files in A4, a failed update puts the old
  name back.
- `SKILL.local.md` in a folder below a skill's own: an extension may ship one, as today. The one exception is C4, for a
  target this cg doesn't know and a folder with the skill's own name.
- cg's own extensions: none has a destination that these rules refuse.
