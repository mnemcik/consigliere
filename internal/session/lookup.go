package session

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Lookup finds paused projects in a workspace's checkouts, under every name
// they have. The pause-mode wrap writes resume.md in the session worktree and
// commits it to the unlanded session branch, so a session started in the main
// checkout (or in another worktree) only finds it there.
//
// Its answers are Found values, which say whether cg could look everywhere: a
// lookup that failed must never read as "nothing is paused".
type Lookup struct {
	cs    []Checkout
	names *aliases
	// folders are the entries of each checkout's projects folder.
	folders [][]string
	// problems are why it is incomplete whatever is asked. ownProblem is that the
	// caller's own projects folder can't be listed. Only Paused gives it: Find
	// asks for a file by name, and returns the error when it can't. Without the
	// list, Find can miss a pause under a renamed project's old name.
	problems   []string
	ownProblem string
}

// Found is an answer of a Lookup.
type Found struct {
	Resumes []Resume
	// Incomplete says why cg couldn't look everywhere, in cg's own words and
	// printable. It is "" when cg could, also in a workspace outside git, which
	// has no other worktrees.
	Incomplete string
}

// Unknown reports that nothing was found, but cg couldn't look everywhere.
func (f *Found) Unknown() bool { return len(f.Resumes) == 0 && f.Incomplete != "" }

// LookUp lists the workspace's checkouts, each folder once, and reads what a
// Lookup needs from them. git gets limit for all its calls. An empty wsRoot
// gives a complete lookup that finds nothing.
func LookUp(ctx context.Context, wsRoot string, limit time.Duration) *Lookup {
	if wsRoot == "" {
		return newLookup(nil)
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cs, err := listCheckouts(ctx, wsRoot)
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	l := newLookup(cs)
	switch {
	case err == nil:
	case errors.Is(err, errNoRepository) && outsideGit(wsRoot):
	case timedOut:
		l.problems = append(l.problems, fmt.Sprintf("git didn't answer within %s", limit))
	case errors.Is(err, errOtherRepository):
		l.problems = append(l.problems, "git names a repository that this workspace isn't in")
	default:
		l.problems = append(l.problems, "git failed while listing the worktrees")
	}
	return l
}

// newLookup reads the project folders and the records of renames in cs.
func newLookup(cs []Checkout) *Lookup {
	l := &Lookup{}
	seen := map[string]bool{}
	misread := false
	for _, c := range cs {
		// Before the check for a folder seen already: what git's list gives for
		// its path can be the folder of another worktree. One that git calls
		// prunable is usually gone and holds no pause, like any missing folder;
		// one that git can't look into is missed.
		misread = misread || c.Misread && !c.Prunable
		dir := canonical(c.Dir)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		folders, err := readProjects(c.Dir)
		if err != nil && !absent(err) {
			p := cantRead(filepath.Join(c.Dir, "projects"))
			if c.Own {
				l.ownProblem = p
			} else {
				l.problems = append(l.problems, p)
			}
		}
		l.cs = append(l.cs, c)
		l.folders = append(l.folders, folders)
	}
	if misread {
		l.problems = append(l.problems, "the path of a worktree can't be read from git's list")
	}
	l.names = aliasesOf(l.cs)
	return l
}

// outsideGit reports whether neither dir nor a folder above it has a .git
// entry, so that git had no repository to find. Asked only after git found
// none: with a .git there, git failed.
func outsideGit(dir string) bool {
	dir = canonical(dir)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil || !absent(err) {
			return false
		}
		up := filepath.Dir(dir)
		if up == dir {
			return true
		}
		dir = up
	}
}

// absent reports whether err says that there is nothing at a path, also because
// a part of it is a file.
func absent(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func cantRead(path string) string { return "can't read " + QuotePath(path) }

// found is the answer with these resumes and, next to the lookup's own, more
// problems.
func (l *Lookup) found(resumes []Resume, more []string) Found {
	problems := slices.Concat(l.problems, more)
	const shown = 3
	if n := len(problems) - shown; n > 0 {
		problems = append(problems[:shown:shown], fmt.Sprintf("and %d more", n))
	}
	return Found{Resumes: resumes, Incomplete: strings.Join(problems, "; ")}
}

// Find looks project's resume.md up in each checkout, the caller's own first,
// under its other names too. A missing file is skipped. Any other error is returned when it comes from
// the caller's own checkout and the name asked for; from another worktree (a
// sibling directory the caller cannot read, an odd mount) it makes the answer
// incomplete, so one bad worktree cannot break every lookup.
//
// A project that isn't PathSafe (a badge value such as "../x") builds no path:
// it has no resume, so it is never paused.
func (l *Lookup) Find(project string) (Found, error) {
	if !PathSafe(project) {
		return Found{}, nil
	}
	others := l.names.others(project)
	var found []Resume
	var problems []string
	for i, c := range l.cs {
		var here []fs.FileInfo
		for _, name := range l.spelled(i, project, others) {
			f := ResumeFile(c.Dir, name)
			fi, err := os.Stat(f)
			if err != nil {
				switch {
				case c.Own && name == project && !errors.Is(err, fs.ErrNotExist):
					return l.found(found, problems), err
				case !absent(err):
					problems = l.addProblem(problems, i, f)
				}
				continue
			}
			// A directory is not a cursor, as in Paused. Where case doesn't count,
			// two names can lead to one file.
			if fi.IsDir() || slices.ContainsFunc(here, func(o fs.FileInfo) bool { return os.SameFile(o, fi) }) {
				continue
			}
			here = append(here, fi)
			found = append(found, l.resume(c, name, f))
		}
	}
	return l.found(found, problems), nil
}

// addProblem adds that file, in checkout i, can't be read, unless the whole
// projects folder there can't.
func (l *Lookup) addProblem(problems []string, i int, file string) []string {
	if slices.Contains(l.problems, cantRead(filepath.Join(l.cs[i].Dir, "projects"))) {
		return problems
	}
	return append(problems, cantRead(file))
}

// Paused lists every paused project, one entry per project (the caller's own
// checkout wins, then worktree order), sorted by project. An error in the
// caller's own checkout makes the answer incomplete, like one elsewhere.
func (l *Lookup) Paused() Found {
	var out []Resume
	var problems []string
	if l.ownProblem != "" {
		problems = append(problems, l.ownProblem)
	}
	seen := map[string]bool{}
	for i, c := range l.cs {
		for _, name := range l.folders[i] {
			f := ResumeFile(c.Dir, name)
			r := l.resume(c, name, f)
			if seen[r.Project] {
				continue
			}
			// A dangling symlink is absent; skipping it before marking the
			// project seen keeps a valid cursor in a later worktree visible.
			fi, err := os.Stat(f)
			if err != nil {
				if !absent(err) {
					problems = l.addProblem(problems, i, f)
				}
				continue
			}
			if fi.IsDir() {
				continue
			}
			seen[r.Project] = true
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Project < out[j].Project })
	return l.found(out, problems)
}

// spelled returns the names to look up in checkout i: first those that are the
// name of a folder there exactly, so that the folder's own spelling is reported.
func (l *Lookup) spelled(i int, project string, others []string) []string {
	if len(others) == 0 {
		return []string{project}
	}
	names := append([]string{project}, others...)
	var out []string
	for _, f := range l.folders[i] {
		if slices.Contains(names, f) {
			out = append(out, f)
		}
	}
	for _, n := range names {
		// The folder of another name is listed above, unless it is spelled in
		// another way.
		if !slices.Contains(out, n) && (n == project || otherSpelling(n)) {
			out = append(out, n)
		}
	}
	return out
}

func (l *Lookup) resume(c Checkout, folder, file string) Resume {
	return Resume{
		Project: l.names.project(folder), Folder: folder, File: file, Checkout: c,
		Recorded: l.names.projects[folder] != "",
	}
}
