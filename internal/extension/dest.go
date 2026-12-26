package extension

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/mnemcik/consigliere/internal/githooks"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Every file an extension ships is written to an install destination, and every
// destination is checked here (destChecker) before anything is written: hook
// wrappers and git-hook scripts, copied notes and templates, and skill files.

// destKind says what is installed at a destination, which decides its rules.
type destKind int

const (
	// destHook is a hook wrapper or git-hook script. It is always a file of
	// cg's own in the workspace: never a link, nor in a folder that leads
	// outside.
	destHook destKind = iota
	// destCopy is a note or template. It stays inside the workspace and never
	// goes to a reserved place.
	destCopy
	// destSkill is a managed skill file or skill directory. It stays inside
	// the workspace and never goes to a reserved place.
	destSkill
)

// reservedDirs and reservedFiles are where cg, git and Claude Code keep hooks,
// their registrations, configuration and records. Only a manifest's hooks and git-hooks
// entries put anything there, so that a manifest says which code it runs. A
// folder in another one is listed too, since it can be a link.
var (
	reservedDirs  = []string{hooksDirRel, githooks.DirRel, ledgerSubdir, ".cg", ".git/hooks", ".git"}
	reservedFiles = []string{settingsRel, settingsLocalRel, workspace.ConfigFile}
)

const settingsLocalRel = ".claude/settings.local.json"

// destChecker checks install destinations in the workspace at root.
type destChecker struct {
	root, rootReal string
	reservedPlaces []reservedPlace
}

// reservedPlace is a reserved path as messages name it, as written, and where
// it leads, or why that can't be told.
type reservedPlace struct {
	name, rel, at string
	err           error
}

func newDestChecker(root string) (*destChecker, error) {
	rootReal, err := resolvePath(root)
	if err != nil {
		return nil, err
	}
	c := &destChecker{root: root, rootReal: rootReal}
	add := func(name, rel string) {
		at, err := c.locate(rel)
		c.reservedPlaces = append(c.reservedPlaces, reservedPlace{name: name, rel: rel, at: at, err: err})
	}
	for _, rel := range reservedDirs {
		add(rel+"/", rel)
	}
	for _, rel := range reservedFiles {
		add(rel, rel)
	}
	return c, nil
}

// check refuses rel, a workspace-relative path, when kind may not be installed
// there.
func (c *destChecker) check(rel string, kind destKind) error {
	if kind == destHook {
		if err := c.checkOwnFile(rel); err != nil {
			return err
		}
		if err := checkInsideWorkspace(c.root, c.rootReal, path.Dir(rel), "hooks"); err != nil {
			return err
		}
		return c.checkNotInGit(rel, "where cg installs no hook files; replace the link between them with a real folder and run the command again")
	}
	if kind == destSkill {
		if err := c.checkNotSkillLocal(rel, false); err != nil {
			return err
		}
		if err := checkInsideWorkspace(c.root, c.rootReal, rel, skillFiles); err != nil {
			return err
		}
	} else if err := checkLeadsInside(c.root, rel); err != nil {
		return err
	}
	return c.checkReserved(rel, kind)
}

// checkNames refuses rel, where an extension installs a file, when
// the name of a file or folder in it has a control character or, for a note,
// template or skill file, is a Windows device name. A hook file's name starts
// with the extension's, so it can't be one. Only the commands that install call
// it (not check), so what an older cg installed keeps working.
func checkNames(rel string, kind destKind) error {
	why := ""
	if session.HasControl(rel) {
		why = "has a control character in its name"
	} else if kind != destHook {
		for _, seg := range strings.Split(CleanDest(rel), "/") {
			file, _, _ := strings.Cut(seg, ":") // Windows reads the rest as a stream of the file
			if session.IsDeviceName(file) {
				why = fmt.Sprintf("has a name that Windows keeps for a device (%s)", session.Neutralise(seg))
				break
			}
		}
	}
	if why == "" {
		return nil
	}
	return fmt.Errorf("%s %s; its author has to rename the file (cg extension remove removes an installed extension)",
		session.Neutralise(rel), why)
}

// checkOwnFile refuses rel when something other than a regular file is there.
func (c *destChecker) checkOwnFile(rel string) error {
	p := filepath.Join(c.root, filepath.FromSlash(rel))
	info, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%s is a symbolic link, and cg installs hooks only as regular files; remove the link and run the command again", session.Neutralise(rel))
	case info.Mode().Type()&^fs.ModeIrregular != 0 || isJunction(p, info): // a cloud file on Windows is irregular, and fine
		return fmt.Errorf("%s isn't a regular file; move it aside and run the command again", session.Neutralise(rel))
	}
	return nil
}

// checkReserved refuses rel, where a note, template or skill goes, when it is,
// or is in, a reserved place.
func (c *destChecker) checkReserved(rel string, kind destKind) error {
	place, err := c.reservedAt(rel)
	if err == nil && place == "" {
		// A skill may bundle a .claude folder, say in a sample project.
		place, err = c.nestedAt(rel, kind != destCopy)
	}
	if err != nil {
		return err
	}
	if place != "" {
		return fmt.Errorf("%s is in a reserved place (%s), where a note, template or skill can't be installed; its author has to use another path, or a hooks or git-hooks entry (cg extension remove removes an installed extension)",
			session.Neutralise(rel), place)
	}
	return nil
}

// checkNotSkillLocal refuses rel, a skill file to write or, with del, to delete,
// when it leads to the workspace's own SKILL.local.md of that skill: by another
// name of the file, such as its Windows short name, or through a link. A
// SKILL.local.md that is itself a link to rel is fine, so its own entry counts
// and not where it leads. For a file to write, a name that is the same on some
// systems counts too; for one to delete, only what is one file here, so that
// what is installed can go. A rel that isn't in a skill's folder passes.
func (c *destChecker) checkNotSkillLocal(rel string, del bool) error {
	target, skill := skillOf(rel)
	if skill == "" {
		return nil
	}
	folder, err := c.locate(path.Dir(rel))
	if err != nil {
		return err
	}
	leads, err := c.locate(rel)
	if err != nil {
		return err
	}
	// rel's own entry, behind the links above it, and where it leads.
	at := []string{filepath.Join(folder, path.Base(rel)), leads}
	for _, t := range skillTargets {
		local := t.Dir + "/" + skill + "/" + SkillLocalFile
		dir, err := c.locate(path.Dir(local))
		if err != nil {
			if t.Dir == target {
				return err
			}
			continue // a broken folder of another target doesn't concern rel
		}
		own := filepath.Join(dir, SkillLocalFile)
		if !slices.ContainsFunc(at, func(p string) bool {
			return p == own || !del && destKey(p) == destKey(own) || sameEntry(p, own)
		}) {
			continue
		}
		rel, local := session.Neutralise(rel), session.Neutralise(local)
		if del {
			return fmt.Errorf("%s leads to %s, the workspace's own file, which cg never deletes; "+
				"remove the link between them, but not %s, and run the command again", rel, local, SkillLocalFile)
		}
		return fmt.Errorf("%s leads to %s, or does on some systems, and that is the workspace's own file, which cg never writes; "+
			"remove the link between them, or if there is none, the extension's author has to rename the file", rel, local)
	}
	return nil
}

// skillOf returns the target folder and the name of the skill that rel is a file
// of, or "" for both.
func skillOf(rel string) (dir, name string) {
	for _, t := range skillTargets {
		if rest, ok := strings.CutPrefix(rel, t.Dir+"/"); ok {
			if name, file, _ := strings.Cut(rest, "/"); file != "" {
				return t.Dir, name
			}
		}
	}
	return "", ""
}

// sameEntry reports whether a and b are there and one file, without following a
// link at either.
func sameEntry(a, b string) bool {
	ai, aerr := os.Lstat(a)
	bi, berr := os.Lstat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

// checkSkillDelete refuses rel, a skill file or folder the run only deletes, when
// it leads outside the workspace, into .git or to the workspace's SKILL.local.md. Other reserved places are fine,
// so that a skill installed there can go. In .git cg can't tell a file of the
// user's from its own: git lists none, so none counts as edited.
func (c *destChecker) checkSkillDelete(rel string) error {
	if err := c.checkNotSkillLocal(rel, true); err != nil {
		return err
	}
	if err := checkInsideWorkspace(c.root, c.rootReal, rel, skillFiles); err != nil {
		return err
	}
	return c.checkNotInGit(rel, "where cg deletes no skill files; remove the link that leads there and run the command again")
}

// checkNotInGit refuses rel when it is in a .git of the workspace or leads into
// one; what says why and what to do, for the message.
func (c *destChecker) checkNotInGit(rel, what string) error {
	place, err := c.gitAt(rel)
	if err != nil {
		return err
	}
	if place != "" {
		return fmt.Errorf("%s leads into %s, %s", session.Neutralise(rel), place, what)
	}
	return nil
}

// checkEdited refuses rel, a file an extension adds text to, when it leads
// outside the workspace or into a reserved place.
func (c *destChecker) checkEdited(rel string) error {
	if err := checkLeadsInside(c.root, rel); err != nil {
		return err
	}
	return c.checkTextPlace(rel)
}

// checkTextPlace is the part of checkEdited about reserved places.
func (c *destChecker) checkTextPlace(rel string) error {
	place, err := c.reservedAt(rel)
	if err == nil && place == "" {
		place, err = c.nestedAt(rel, true)
	}
	if err != nil {
		return err
	}
	if place != "" && (c.isReservedName(rel) || nestedPlace(CleanDest(rel), true) != "") {
		return fmt.Errorf("%s, which .cg.json sets as the notes index, is in a reserved place (%s), where cg doesn't add an extension's text; set indexes.notes in .cg.json to a file in another place and run the command again",
			session.Neutralise(rel), place)
	}
	if place != "" {
		return fmt.Errorf("%s leads into a reserved place (%s), where cg doesn't add an extension's text; use a real file in another place and run the command again",
			session.Neutralise(rel), place)
	}
	return nil
}

// reservedAt returns the reserved place that rel is, or is in, as written or
// where it leads, or "". It fails when it can't tell.
func (c *destChecker) reservedAt(rel string) (string, error) {
	return c.placeAt(rel, c.reservedPlaces)
}

// nestedAt names the place below any folder of the workspace that git or Claude
// Code uses when it runs there, and that rel is in, as written or by where it
// leads. "" when it is in none. gitOnly leaves out Claude Code's.
func (c *destChecker) nestedAt(rel string, gitOnly bool) (string, error) {
	at, err := c.locate(rel)
	if err != nil {
		return "", fmt.Errorf("can't tell where %s leads: %w", session.Neutralise(rel), err)
	}
	if name := nestedPlace(CleanDest(rel), gitOnly); name != "" {
		return name, nil
	}
	if keyWithin(destKey(c.rootReal), destKey(at)) {
		segs := strings.Split(filepath.ToSlash(at), "/")
		below := segs[strings.Count(filepath.ToSlash(c.rootReal), "/")+1:]
		if name := nestedPlace(strings.Join(below, "/"), gitOnly); name != "" {
			return name, nil
		}
	}
	for _, p := range linkedPlaces(c) {
		if (!gitOnly || nestedPlace(p.rel, true) != "") && leadsInto(p.at, at) {
			return p.name, nil
		}
	}
	return "", nil
}

// nestedPlace is the place of .git, or unless gitOnly of .claude, that rel, a
// slash-separated path in the workspace, is in, as messages name it.
func nestedPlace(rel string, gitOnly bool) string {
	segs, keys := strings.Split(rel, "/"), strings.Split(destKey(rel), "/")
	if len(segs) != len(keys) { // never for a path in the workspace
		segs = keys
	}
	for i, k := range keys {
		if k == gitName {
			return session.Neutralise(strings.Join(segs[:i+1], "/")) + "/"
		}
		if gitOnly || k != claudeName || i+1 == len(keys) {
			continue
		}
		name := session.Neutralise(strings.Join(segs[:i+2], "/"))
		switch claudeName + "/" + keys[i+1] {
		case hooksDirRel:
			return name + "/"
		case settingsRel, settingsLocalRel:
			return name
		}
	}
	return ""
}

const gitName, claudeName = ".git", ".claude"

// linkedIn holds findLinkedPlaces' result by workspace folder. One command checks
// many destinations, for several extensions and more than once each, and reading
// a large workspace takes seconds. cg makes no links while it runs.
var linkedIn sync.Map

// linkedPlaces is findLinkedPlaces, once per workspace and run of cg.
func linkedPlaces(c *destChecker) []reservedPlace {
	if known, ok := linkedIn.Load(c.rootReal); ok {
		return known.([]reservedPlace) //nolint:errcheck,forcetypeassert // only stored below
	}
	found := c.findLinkedPlaces()
	linkedIn.Store(c.rootReal, found)
	return found
}

// findLinkedPlaces returns the reserved places of the workspace's subfolders that
// a link leads elsewhere. Nothing at such a place's target says that a link leads
// there, so it reads the workspace's folders. It follows no link: a linked folder
// in the workspace is read where it is. In a folder it can't list, such as one
// without read permission, it still looks for .git and .claude by name. A link
// deeper in such a folder isn't found, though git and Claude Code may be able to
// use it. That refuses nothing: one unreadable folder, or a mount that is gone,
// would otherwise stop every command.
func (c *destChecker) findLinkedPlaces() []reservedPlace {
	var out []reservedPlace
	look := func(p string) { // p is a .git or .claude
		if filepath.Dir(p) == c.rootReal {
			return // the workspace's own are in reservedPlaces
		}
		places := []string{"/hooks", "/settings.json", "/settings.local.json"}
		if foldName(filepath.Base(p)) == gitName {
			places = []string{"", "/hooks"}
		}
		for _, below := range places {
			rel := relTo(c.rootReal, p) + below
			if at, err := c.locate(rel); err == nil && at != p+filepath.FromSlash(below) {
				name := session.Neutralise(rel)
				if !strings.HasSuffix(below, ".json") { // a folder
					name += "/"
				}
				out = append(out, reservedPlace{name: name, rel: rel, at: at})
			}
		}
	}
	_ = filepath.WalkDir(c.rootReal, func(p string, d fs.DirEntry, err error) error { // never fails: the function below doesn't
		if err != nil {
			for _, name := range []string{gitName, claudeName} {
				look(filepath.Join(p, name))
			}
			return nil
		}
		if p == c.rootReal {
			return nil
		}
		switch foldName(d.Name()) {
		case gitName:
			look(p)
			if d.IsDir() {
				return fs.SkipDir
			}
		case claudeName:
			look(p)
		}
		return nil
	})
	return out
}

// gitAt names the .git, the workspace's or a subfolder's, that rel is in or
// leads into, or "".
func (c *destChecker) gitAt(rel string) (string, error) {
	var git []reservedPlace
	for _, p := range c.reservedPlaces {
		if p.rel == gitName || strings.HasPrefix(p.rel, gitName+"/") {
			git = append(git, p)
		}
	}
	place, err := c.placeAt(rel, git)
	if err != nil || place != "" {
		return place, err
	}
	return c.nestedAt(rel, true)
}

// checkKept refuses rel, a file cg keeps for itself about extensions, when it
// leads outside the workspace or into .git.
func (c *destChecker) checkKept(rel string) error {
	if err := checkLeadsInside(c.root, rel); err != nil {
		return err
	}
	return c.checkNotInGit(rel, "where cg keeps no file of its own for an extension; replace the link with a real file or folder and run the command again")
}

// isReservedName reports whether rel is in a reserved place as written, without
// a link.
func (c *destChecker) isReservedName(rel string) bool {
	written := destKey(CleanDest(rel))
	return slices.ContainsFunc(c.reservedPlaces, func(p reservedPlace) bool { return keyWithin(destKey(p.rel), written) })
}

// placeAt is reservedAt for some of the reserved places.
func (c *destChecker) placeAt(rel string, places []reservedPlace) (string, error) {
	at, err := c.locate(rel)
	if err != nil {
		return "", fmt.Errorf("can't tell where %s leads: %w", session.Neutralise(rel), err)
	}
	written := destKey(CleanDest(rel))
	for _, p := range places {
		if p.err != nil {
			return "", fmt.Errorf("can't tell where %s leads: %w", p.rel, p.err)
		}
		if keyWithin(destKey(p.rel), written) || leadsInto(p.at, at) {
			return p.name, nil
		}
	}
	return "", nil
}

// locate returns where rel leads (resolvePath).
func (c *destChecker) locate(rel string) (string, error) {
	return resolvePath(filepath.Join(c.rootReal, filepath.FromSlash(rel)))
}

// leadsInto reports whether p, a resolved path, is dir or below it: by name as
// destKey compares them, or because a part of p is dir on disk.
func leadsInto(dir, p string) bool {
	return keyWithin(destKey(dir), destKey(p)) || withinDir(dir, p)
}

// destKey is the form destinations are compared in: some file systems ignore
// case, or whether a letter is composed or decomposed, and Windows drops trailing spaces and dots and
// reads what follows a colon as a stream of the file. A manifest is refused
// the same way on every OS.
func destKey(p string) string {
	vol := filepath.VolumeName(p)
	segs := strings.Split(filepath.ToSlash(p[len(vol):]), "/")
	for i, s := range segs {
		s, _, _ = strings.Cut(s, ":")
		segs[i] = foldName(strings.TrimRight(s, " ."))
	}
	return foldName(vol) + strings.Join(segs, "/")
}

// DestKey is the form in which cg compares dest, a destination as a manifest or
// ledger spells it, with others: equal for two names that some system takes as one.
func DestKey(dest string) string { return destKey(CleanDest(dest)) }

// foldName maps names that strings.EqualFold or full Unicode case folding calls
// equal to one string, in composed form (NFC), without the invisible formatting
// characters HFS+ ignores. Full folding, as APFS does it, also makes "ß" and "ss"
// one (#476). It folds the decomposed form, since a letter and its mark can fold
// on their own.
func foldName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = cases.Fold().String(norm.NFD.String(s))
	return norm.NFC.String(strings.ToLower(strings.ToUpper(s)))
}

// keyWithin reports whether key p is key dir or below it.
func keyWithin(dir, p string) bool { return p == dir || strings.HasPrefix(p, dir+"/") }

// ResolvePath is resolvePath for other packages.
func ResolvePath(p string) (string, error) { return resolvePath(p) }

// maxLinks bounds how many links resolvePath follows, as EvalSymlinks does.
const maxLinks = 255

// resolvePath returns where p leads, following every symbolic link and, on
// Windows, every junction. Unlike filepath.EvalSymlinks it doesn't need the
// path to exist: a link to nothing leads to where its target would be, since
// the same run may create it.
func resolvePath(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	const sep = string(filepath.Separator)
	split := func(p string) []string {
		return strings.FieldsFunc(p, func(r rune) bool { return r < utf8.RuneSelf && os.IsPathSeparator(uint8(r)) }) //nolint:gosec // checked to be ASCII
	}
	vol := filepath.VolumeName(p)
	cur, rest := vol+sep, split(p[len(vol):])
	for links := 0; len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		if part == "." {
			continue
		}
		if part == ".." { // cur has no link in it
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, part)
		info, err := os.Lstat(next)
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return "", err
		}
		if err != nil || (info.Mode()&fs.ModeSymlink == 0 && !isJunction(next, info)) {
			cur = next
			continue
		}
		links++
		if links > maxLinks {
			return "", &fs.PathError{Op: "resolve", Path: p, Err: errors.New("too many links")}
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		vol := filepath.VolumeName(target)
		switch {
		case filepath.IsAbs(target):
			cur = vol + sep
		case target != "" && os.IsPathSeparator(target[0]): // on the current drive (Windows)
			cur = filepath.VolumeName(cur) + sep
		}
		rest = append(split(target[len(vol):]), rest...)
	}
	return longNames(cur), nil
}

// longNames gives the existing part of p, a path without links, its names as
// they are on disk on Windows, where a path can use a file's short name.
func longNames(p string) string {
	if runtime.GOOS != osWindows {
		return p
	}
	for dir, rest := p, ""; ; {
		if long, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(long, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		dir, rest = parent, filepath.Join(filepath.Base(dir), rest)
	}
}

// isJunction reports whether info, what Lstat gave for p, is a junction, also
// one that leads to nothing. To Lstat it is neither a directory nor a symbolic
// link, but Readlink gives its target, which it doesn't for another irregular
// file, such as a cloud file.
func isJunction(p string, info fs.FileInfo) bool {
	if info.Mode()&fs.ModeIrregular == 0 || info.IsDir() {
		return false
	}
	_, err := os.Readlink(p)
	return err == nil
}

// checkManifest refuses m when one of its hooks, git-hook scripts, notes or
// templates may not be installed at its destination or has a name cg refuses, or a file that installing
// it edits leads outside the workspace. Skill files are checked when their plan
// is made (planSkills), which knows them.
func (c *destChecker) checkManifest(m *Manifest, notesIndex string) error {
	own := []string{ledgerFile(m.Name)} // files cg keeps in reserved places
	var edited []string
	if len(m.Contributes.ClaudeMDSections) > 0 {
		edited = append(edited, claudeMDName)
	}
	if len(m.Contributes.Gitignore) > 0 {
		edited = append(edited, gitignoreName)
	}
	if len(m.Contributes.Hooks) > 0 {
		own = append(own, settingsRel)
	}
	if len(m.Contributes.Notes) > 0 && notesIndex != "" {
		if indexIsFile(c.root, notesIndex) {
			edited = append(edited, notesIndex)
		} else if err := c.checkTextPlace(notesIndex); err != nil {
			// Another extension of the same run may still make this file.
			return err
		}
	}
	for _, rel := range own {
		if err := c.checkKept(rel); err != nil {
			return err
		}
	}
	for _, rel := range edited {
		if err := c.checkEdited(rel); err != nil {
			return err
		}
	}
	hooks, gitHooks := hookDests(m)
	for _, p := range slices.Concat(hooks, gitHooks) {
		if err := checkNames(p, destHook); err != nil {
			return err
		}
	}
	for _, p := range copyDests(m) {
		if err := checkNames(p, destCopy); err != nil {
			return err
		}
	}
	for _, h := range m.Contributes.Hooks {
		if err := c.check(hookDestRel(m.Name, h.Wrapper), destHook); err != nil {
			return fmt.Errorf("hook %q: %w", h.Wrapper, err)
		}
	}
	for _, g := range m.Contributes.GitHooks {
		if err := c.check(gitHookDestRel(m.Name, g), destHook); err != nil {
			return fmt.Errorf("git hook %q: %w", g.Script, err)
		}
	}
	for _, p := range copyDests(m) {
		if err := c.check(p, destCopy); err != nil {
			return err
		}
	}
	return c.checkSeparate(m)
}

// checkSeparate refuses m when two of its hooks, git-hook scripts, notes and
// templates may be installed to one file.
func (c *destChecker) checkSeparate(m *Manifest) error {
	hooks, gitHooks := hookDests(m)
	dests := slices.Concat(hooks, gitHooks, copyDests(m))
	at := newPlaces(c.root)
	for i, a := range dests {
		for _, b := range dests[:i] {
			if at.of(a).mayBe(at.of(b)) {
				return errOneFile(b, a)
			}
		}
	}
	return nil
}

// errOneFile says that a and b, destinations of one extension, may be one file.
func errOneFile(a, b string) error {
	if destKey(CleanDest(a)) != destKey(CleanDest(b)) { // so the disk says it, not the names
		return fmt.Errorf("%s and %s lead to one file in this workspace; replace the link between them with a real file or folder, "+
			"or have its author give one of them another name (cg extension remove removes an installed extension)",
			session.Neutralise(a), session.Neutralise(b))
	}
	return fmt.Errorf("%s and %s are one file, or are on some systems (letter case, for example, doesn't always count); "+
		"its author has to give one of them another name (cg extension remove removes an installed extension)",
		session.Neutralise(a), session.Neutralise(b))
}

// CheckDestinations refuses m when one of its files may not be installed at its
// destination in the workspace at root, or a file that installing it edits, or
// one that old, its ledger so far (or nil), records, leads outside. notesIndex
// is the workspace's notes index, or "". ApplyWith checks it too; a run over
// several extensions checks all of them before it applies the first.
func CheckDestinations(root string, m *Manifest, old *Ledger, notesIndex string) error {
	c, err := newDestChecker(root)
	if err != nil {
		return err
	}
	if err := c.checkManifest(m, notesIndex); err != nil {
		return err
	}
	if old != nil && len(old.Hooks) > 0 { // taken out of the settings, also when m has none
		if err := c.checkKept(settingsRel); err != nil {
			return err
		}
	}
	return c.checkRecorded(old)
}

// CheckRecorded refuses when a file ledger l records, or one that reversing l
// edits, leads outside the workspace, or when the ledger or the settings leads
// into a .git. What isn't there is fine: there is nothing to change. A hook file
// that an older cg installed in a .git can still be removed.
func CheckRecorded(root string, l *Ledger) error {
	c, err := newDestChecker(root)
	if err != nil {
		return err
	}
	return c.checkRecorded(l)
}

func (c *destChecker) checkRecorded(l *Ledger) error {
	if l == nil {
		return nil
	}
	root := c.root
	kept := []string{ledgerFile(l.Name)}
	if l.was != "" {
		kept = append(kept, ledgerFile(l.was))
	}
	if len(l.Hooks) > 0 {
		kept = append(kept, settingsRel)
	}
	edited := slices.Concat(kept, l.Notes, l.Templates)
	if len(l.ClaudeMDSections) > 0 {
		edited = append(edited, claudeMDName)
	}
	if len(l.Gitignore) > 0 {
		edited = append(edited, gitignoreName)
	}
	for _, r := range l.IndexRows {
		if rel, err := CleanSubdir(r.File); err == nil && rel != "" {
			edited = append(edited, filepath.ToSlash(rel))
		}
	}
	for _, rel := range edited {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); missing(err) {
			continue
		} else if err != nil {
			return err
		}
		check := func(rel string) error { return checkLeadsInside(root, rel) }
		if slices.Contains(kept, rel) {
			check = c.checkKept
		}
		if err := check(rel); err != nil {
			return err
		}
	}
	own := slices.Clone(l.GitHooks)
	for _, h := range l.Hooks {
		own = append(own, h.Wrapper)
	}
	for _, rel := range own {
		if there, err := isThere(root, rel); err != nil {
			return err
		} else if !there {
			continue
		}
		if _, _, err := placeInside(root, rel, true); err != nil {
			return err
		}
	}
	return nil
}

// CheckCopyDestination refuses dest, a copied file's recorded destination, when
// a note or template can't be installed there.
func CheckCopyDestination(root, dest string) error {
	c, err := newDestChecker(root)
	if err != nil {
		return err
	}
	return c.check(dest, destCopy)
}

// copyDests are the destinations of m's notes and templates.
func copyDests(m *Manifest) []string {
	out := make([]string, 0, len(m.Contributes.Notes)+len(m.Contributes.Templates))
	for _, n := range m.Contributes.Notes {
		out = append(out, n.Dest)
	}
	for _, t := range m.Contributes.Templates {
		out = append(out, t.Dest)
	}
	return out
}

// FileConflict is a note, template or skill directory an incoming extension
// ships where another extension has a file.
type FileConflict struct {
	Path string // the incoming extension's destination
	Name string // the incoming extension
	// Other has a file there. Unreadable says its ledger can't be read, so it
	// may have one.
	Other      string
	Unreadable bool
	// Skill says it is a skill file of Other's, which this run updates too.
	Skill bool
}

// CheckFiles returns the destinations of incoming notes, templates and skills
// at which another extension of the resulting set has a file. As in
// CheckHooks, an incoming extension's new manifest stands for what it recorded,
// so a note or template may move from one extension to another in one run. A
// skill file may not: its old owner would delete it. A destination
// the extension already records isn't reported: an older cg let two extensions
// share a file, and refusing it would block every update of either. Two skills
// of one name are the skill checks' to refuse. targets are the skill targets, and
// skillFiles the files of each incoming extension's skills (SkillFiles).
func CheckFiles(root string, recorded map[string]InstallPaths, manifests []*Manifest, skillFiles map[string][]string, targets []string) []FileConflict {
	final := maps.Clone(recorded)
	if final == nil {
		final = map[string]InstallPaths{}
	}
	incoming := map[string]bool{}
	for _, m := range manifests {
		h := InstallPaths{name: m.Name, skills: skillFiles[m.Name]}
		if incoming[m.Name] {
			h = final[m.Name]
		}
		h.copies = append(slices.Clone(h.copies), copyDests(m)...)
		final[m.Name], incoming[m.Name] = h, true
	}
	var out []FileConflict
	at := newPlaces(root)
	for _, m := range manifests {
		own := recorded[m.Name]
		for other, h := range final {
			if other == m.Name {
				continue
			}
			add := func(dest string, has, skill bool) {
				unreadable := !has && h.Unreadable && onDisk(root, dest)
				c := FileConflict{Path: dest, Name: m.Name, Other: other, Unreadable: unreadable, Skill: skill}
				if (has || unreadable) && !slices.Contains(out, c) {
					out = append(out, c)
				}
			}
			for _, s := range m.Contributes.Skills {
				for _, t := range targets {
					if dir := SkillDir(t, SkillName(s)); !at.hasIn(own.skills, dir) {
						add(dir, at.mayHaveIn(h.copies, dir), false)
					}
				}
			}
			files := copyDests(m)
			for _, dest := range skillFiles[m.Name] {
				if !slices.ContainsFunc(out, func(c FileConflict) bool {
					return c.Name == m.Name && c.Other == other && strings.HasPrefix(dest, c.Path+"/")
				}) {
					files = append(files, dest)
				}
			}
			for _, dest := range files {
				// A file both have from an older cg, under a new name after the user deleted it.
				// The other extension may have been updated to that name already.
				shared := func(f string) bool {
					theirs := recorded[other].copies
					before, after := containsDest(theirs, f), containsDest(theirs, dest)
					return before != after && (before || !onDisk(root, dest)) && at.renamed(f, dest)
				}
				if !at.has(own.copies, dest) && !at.has(own.skills, dest) && !slices.ContainsFunc(own.copies, shared) {
					skill := incoming[other] && at.mayHave(recorded[other].skills, dest)
					add(dest, skill || at.mayHave(h.copies, dest) || at.mayHave(h.skills, dest), skill)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b FileConflict) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.Name, b.Name), strings.Compare(a.Other, b.Other))
	})
	return out
}

// places looks up where paths in the workspace at root lead, each once, so that
// many can be compared with many without reading the disk for every pair.
type places struct {
	root  string
	byRel map[string]*place
	infos map[string]fs.FileInfo // by resolved path, nil for a missing one
}

// place is where a path leads: at is resolvePath's result (the plain path when
// that can't be told: such a destination is refused before, checkReserved), key
// its destKey form, name that of the path as written, and onDisk what exists there and at the folders above it.
type place struct {
	at, key, name string
	onDisk        []fs.FileInfo
	exists        bool // onDisk[0] is at itself
}

func newPlaces(root string) *places {
	return &places{root: root, byRel: map[string]*place{}, infos: map[string]fs.FileInfo{}}
}

func (ps *places) of(rel string) *place {
	if p := ps.byRel[rel]; p != nil {
		return p
	}
	at := filepath.Join(ps.root, filepath.FromSlash(rel))
	if resolved, err := resolvePath(at); err == nil {
		at = resolved
	}
	p := &place{at: at, key: destKey(at), name: destKey(CleanDest(rel))}
	for cur := at; ; {
		info, seen := ps.infos[cur]
		if !seen {
			info, _ = os.Stat(cur)
			ps.infos[cur] = info
		}
		if info != nil {
			p.exists = p.exists || cur == at
			p.onDisk = append(p.onDisk, info)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	ps.byRel[rel] = p
	return p
}

// within reports whether p is dir or below it, as withinDir decides it.
func (p *place) within(dir *place) bool {
	if rest, ok := strings.CutPrefix(p.at, dir.at); ok && (rest == "" || os.IsPathSeparator(rest[0])) {
		return true
	}
	return dir.exists && slices.ContainsFunc(p.onDisk, func(info fs.FileInfo) bool { return os.SameFile(info, dir.onDisk[0]) })
}

// mayBeWithin is within that also counts names only some file systems take as
// one. It is for refusing; what exempts or removes a file asks within.
func (p *place) mayBeWithin(dir *place) bool {
	return keyWithin(dir.name, p.name) || keyWithin(dir.key, p.key) || p.within(dir)
}

// mayBe reports whether p and q may be one file: mayBeWithin both ways.
func (p *place) mayBe(q *place) bool { return p.mayBeWithin(q) && q.mayBeWithin(p) }

// has reports whether dest is one of files, by where they lead, so another
// spelling and a path through a link count.
func (ps *places) has(files []string, dest string) bool {
	at := ps.of(dest)
	return slices.ContainsFunc(files, func(f string) bool { return at.within(ps.of(f)) })
}

// mayHave is has by mayBeWithin.
func (ps *places) mayHave(files []string, dest string) bool {
	at := ps.of(dest)
	return slices.ContainsFunc(files, func(f string) bool { return at.mayBeWithin(ps.of(f)) })
}

// hasIn reports whether one of files is dir or below it.
func (ps *places) hasIn(files []string, dir string) bool {
	at := ps.of(dir)
	return slices.ContainsFunc(files, func(f string) bool { return ps.of(f).within(at) })
}

// mayHaveIn is hasIn by mayBeWithin.
func (ps *places) mayHaveIn(files []string, dir string) bool {
	at := ps.of(dir)
	return slices.ContainsFunc(files, func(f string) bool { return ps.of(f).mayBeWithin(at) })
}

func onDisk(root, dest string) bool {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(dest)))
	return err == nil
}
