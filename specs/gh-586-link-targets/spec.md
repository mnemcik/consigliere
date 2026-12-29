# Spec — cg looks at where a link leads before it follows it

See [analysis.md](analysis.md). One pull request, no plan. Extends R7 of `specs/gh-586-known-workspace-lookup/spec.md`; its other
rules stay. It applies on Windows. Nothing changes on Linux and macOS.

## Terms

- **Looking folder:** the folder that holds the `.git`, the git file, the `.cg.json` or the marker that cg reads.
- **Elsewhere:** a path that begins neither with a drive letter nor with the share that the looking folder is on, compared as in
  R7 of #586. The looking folder's share counts as it is written and as it resolves. A volume mounted in a folder
  (`\\?\Volume{…}`) isn't elsewhere, but a link to a folder inside such a volume is.

## The change

- **R1** One function says whether a path leads elsewhere. It walks the path part by part, reads the target of each symbolic
  link and junction without following it, and goes on in that target. It stops at the first target that is elsewhere, without
  looking it up. A path with more than 255 links, or with a link whose target can't be read, counts as leading elsewhere. Only
  symbolic links and junctions are links here. Any other reparse point, such as a file or folder that a sync client keeps in the
  cloud, counts as an ordinary file or folder. At a part that doesn't exist the walk ends, and the path doesn't lead elsewhere.
  `..` in a relative target counts from the target of a symbolic link before it, also when the looking folder is reached
  through one. The path that was checked is the one that is looked up afterwards, in the same spelling.
- **R1a** Only one form of a path is followed, the one that cg, Go and Windows all read the same way. It holds for the path that
  cg asks about, below the looking folder, and for the target of each link. Anything else counts as leading elsewhere, before
  anything is looked up under that name. The form is:
  - It begins with a drive letter, a colon and a backslash, or with a server and a share. A link's target can also be relative:
    then it begins with a name, or with one or more `..`, which stand nowhere else. One `.\` may stand before either.
  - The separator is a backslash. No name ends in a dot or a space, and none has a control character or one of `<>:"|?*`.
  - `..` doesn't lead out of a folder that is a junction, nor out of a drive, a share or a volume that is mounted in a folder.
  - A target isn't relative when the path began on a share and a link on the way has led to another volume. The looking folder's
    own path counts for that too.

  A path from one of git's files is first put into the form (`/` turned into `\`, then cleaned), and exactly that form is checked
  and looked up. When cg resolves such a path, the result is a new path: it is used only when it is in the form too, else the
  checkout counts as not confirmed. A workspace's own folder counts under its resolved name only when that is the same folder.
  The target of a link is read in full: one with a zero character in it isn't in the form.
- **R2** The parts of a path that are the looking folder itself aren't checked: whoever asks is there already. They are the looking
  folder only when they are written exactly like it. In another spelling, upper and lower case included, they are checked.
- **R3** Before cg follows `.git`, the path that `gitdir:`, `commondir` or `gitdir` names, one of those files, or `objects` or `refs`
  of a shared git folder, it asks R1. WHEN the path leads elsewhere THEN cg doesn't look there, and the checkout counts as not
  confirmed.
- **R4** WHEN a folder's `.cg.json` leads elsewhere THEN cg doesn't read it, and it counts as a `.cg.json` that is there and can't be
  read, never as a missing one. The reason names the cause: its link leads to another machine or a device, and cg doesn't
  follow it there, or cg can't tell where its link leads. The path of the file is in the message, as for every such file. All commands do what they do today for one:
  the push check gives no allow.
- **R5** WHEN `CLAUDE.md`, `areas/INDEX.md` or `projects/TODO.md` leads elsewhere THEN the folder doesn't count as a workspace by its
  markers. The push check then goes by that folder's own refusals, gives no allow, and says which file isn't followed. That
  holds when no other marker is missing: a folder that lacks one isn't a workspace either way. When the project directory leads to
  the folder, the hooks treat it like one whose `.cg.json` can't be read; for every other command it isn't a workspace. A folder
  that can't be looked at, or where the lookup of a marker fails, isn't such a folder: the refusals of the workspace around it
  still count.
- **R6** A `gitdir:` path that passes a junction isn't followed, as today, wherever the junction leads.
- **R7** Device names such as `CON` get no rule of their own.
- **R8** The docs name the limit next to the one of #586, and `.cg.json` where they say what happens when it can't be read. For
  `.cg.json` they also give the way out: a real file in the folder instead of the link, or for a local file a link whose target
  is written with its drive.

## Every place that reads `.git`, `.cg.json` or a marker

A test lists the functions that may look something up, and fails when another one does. It covers the non-test Go code in
`internal/known` and in `internal/workspace/workspace.go`, and watches `os.Stat`, `os.Open`, `os.OpenFile`, `os.ReadFile`,
`os.ReadDir` and `filepath.EvalSymlinks`, and what wraps them there: `openFollowNoBlock`, `evalSymlinks`, `resolve`,
`readSmall`, `SamePath` and `sameFolder`. It also lists the functions that may resolve links without `resolve`, which checks the
result (R1a).

**Asks R1 first**

| Place | What it follows |
|---|---|
| `known.LookAt` | a linked `.git`, and the path after `gitdir:` |
| `known.Checkout.CommonDir` | `commondir`, and the path in it |
| `known.Checkout.In` | `gitdir`, the path in it, and the common git folder |
| `known.isGitDir` | `objects` and `refs` |
| `known.PlaceOf` | the common git folder, when it resolves it |
| `workspace.readConfig`, for `Detect`, `Inspect`, `FindRoot`, `Locate` and `LocateForHook` | `.cg.json` |
| `workspace.markers`, for `HasStructuralMarkers`, `FindRoot`, `Locate` and `LocateForHook` | the three markers |
| `landedWorkspaceRoot` in `cmd/share.go` | the same workspace's folder in the main checkout |
| `danglingConfig` in `cmd/external.go` | `.cg.json`; one that leads elsewhere isn't dangling, it can't be read |

**Doesn't, and why**

| Place | Why |
|---|---|
| `known.SamePath` and `PlaceOf`, for a workspace's own folder | whoever asks is there, or the path passed the check before |
| `known.Is`, for its entries | they are in the user's config folder |
| `sessionRepoWorktreePath`, `listedWorktreeOf` | git has looked at the listed paths already, and the list is of the session's own repository |
| `linkedWorktreeRoot`, `sessionWorktreeFor`, `gitx.FoundByDotGit`, the repo gate, `rename.confirmedMain`, `githooks` | they compare what a git command they just ran has printed |
| `findRepoMarker` for `cg start`, `cg init`'s look at `.git` | the user names the folder, and git runs there first or right after |
| `workspace.Save`, `SetVersion` | `Save` writes a config that was read before, `SetVersion` refuses a link |
| the places that only use `Lstat` on `.git` or `.cg.json` (`session`, `namecheck`, `rename`, `cmd/migrate_names.go`, `gitx/ignored.go`) | they don't follow a link |
| `cg sync`, `cg init` and extensions, for `CLAUDE.md` and the indexes | they run after `.cg.json` was read, in the workspace the user chose |

## Known limits

- Two setups change on Windows. A `.cg.json` on a local drive that is a link to a share can't be read any more. Nor can one on
  a share that is a link to the same share under another spelling of the server's name. R8 gives the way out.
- A local link that isn't written in the form of R1a isn't followed any more on Windows. Examples are one to `\folder` on the
  current drive, and one that leads up with `..` out of a folder that is a junction. A target with the drive in it works.
- When a link leads from a drive to a share, Go can lose the backslash after the share's name and look for another share name on
  the same server: after a link to the top of the share, after a relative link there, and when `..` leads back to it. That server
  is the one that the looking folder is on.
- A path through a folder that the user may not look at isn't followed.
- A link that is put in place between the check and the lookup isn't noticed.
- A drive letter that is mapped to a share counts as a drive, as in #586.
- Other files of a workspace are read as today once cg uses it.

## Acceptance criteria

- **A1** On Windows, for each kind of link in R3, with a link that leads to a real repository elsewhere: cg takes nothing from
  there. Each case fails without its check. (R1, R3)
- **A2** The same for a link that leads to another link. (R1)
- **A3** A `gitdir:` path through a junction, to a local folder and to a link that leads elsewhere, isn't followed. The function of
  R1 sees where the second one leads. (R1, R6)
- **A4** A `.cg.json` that leads elsewhere is reported as one that can't be read, with the file and the reason. In such a folder, and
  in one inside a workspace whose rules allow the push, the push check gives no allow. (R4)
- **A5** A folder whose marker leads elsewhere isn't a workspace. In such a folder with a policy of its own, with and without a
  workspace around it, the push check refuses what that policy refuses, gives no allow, also when the workspace around it allows
  the push, and names the file. A push that only the workspace around it refuses gets no answer. When another marker is missing,
  nothing changes. (R5)
- **A6** Links to local folders and files work as before, for `.git`, the git files and `.cg.json`. So does a `.git` that is a
  junction to a local folder. (R1)
- **A7** For a folder on a share, and for one reached through a local link to that share, links that stay on that share work as
  before, `.cg.json` included. (R2)
- **A8** R1 is tested by itself for too many links, a link that can't be read, a missing part, `..` after a symbolic link and out
  of a junction, a relative target on another volume than the path began on, each part of the form in R1a, for a path and for a
  target, a looking folder in another spelling, a mounted volume, and a reparse point that is neither a symbolic link nor a
  junction. What CI can't make is named in the pull request as not tried. (R1)
- **A9** The test that lists the places fails when one is added, also one that calls a wrapper. (Every place)
- **A10** The tests pass on Linux, macOS and Windows.
