//go:build windows

package nofollow

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// maxLinks is how many links Leads goes through, as filepath.EvalSymlinks does.
const maxLinks = 255

// tagMountPoint marks a junction, or a volume mounted in a folder.
const tagMountPoint = 0xA0000003

// volumePrefix starts the target of a volume that is mounted in a folder.
const volumePrefix = `\\?\Volume{`

// Leads looks at where path leads before a caller follows it, for one that looks
// from the folder base. It reads the target of each symbolic link and junction on
// the way without following it, and returns ErrElsewhere when path or a target is a
// device path or on a network share other than base's: a lookup there can hold up a
// hook for about 20 seconds. It returns ErrLinks when it can't tell for sure where
// Windows would go. The parts of path that are base itself aren't checked. It returns
// nil for a path that doesn't exist. A link swapped in after the look isn't noticed.
func Leads(path, base string) error {
	path, err := absolute(path)
	if err != nil {
		return err
	}
	if base, err = absolute(base); err != nil || path == base {
		return err
	}
	w := walk{base: base}
	if rest, ok := below(path, base); !ok {
		err = w.whole(path)
	} else if !names(rest) {
		err = ErrLinks
	} else {
		_, err = w.from(base, rest)
	}
	return err
}

// absolute returns p clean, from the current folder when it names no volume. It isn't
// filepath.Abs, which drops a dot or a space at the end of p.
func absolute(p string) (string, error) {
	if filepath.VolumeName(p) != "" {
		return filepath.Clean(p), nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if p != "" && os.IsPathSeparator(p[0]) {
		dir = filepath.VolumeName(dir)
	}
	return filepath.Join(dir+`\`, p), nil
}

// below returns the part of path below the folder base, both clean. In another case,
// base can be another folder.
func below(path, base string) (string, bool) {
	return strings.CutPrefix(path, strings.TrimSuffix(base, `\`)+`\`)
}

// walk goes along a path as Windows does: a symbolic link is replaced by its target,
// and a junction stays in the path.
type walk struct {
	// base is the folder that looks, "" on a walk along base itself, where nothing
	// is refused for where it leads.
	base string
	// real is base with its symbolic links resolved, "" until it is needed.
	real  string
	links int
}

// whole walks p, which must be absolute.
func (w *walk) whole(p string) error {
	vol := filepath.VolumeName(p)
	if vol == "" {
		return ErrLinks
	}
	if err := w.check(p); err != nil {
		return err
	}
	_, err := w.from(vol+`\`, p[len(vol):])
	return err
}

// check looks at how p is written, before anything is looked up under that name.
func (w *walk) check(p string) error {
	if elsewhere, err := w.elsewhere(filepath.VolumeName(p)); err != nil {
		return err
	} else if elsewhere {
		return ErrElsewhere
	}
	if !written(p) {
		return ErrLinks
	}
	return nil
}

// elsewhere reports whether the volume vol is neither a drive letter nor the share
// that base is on, as it is written or as it resolves.
func (w *walk) elsewhere(vol string) (bool, error) {
	if w.base == "" || vol == "" || isDrive(vol) || sameShare(vol, filepath.VolumeName(w.base)) {
		return false, nil
	}
	r, err := w.resolved()
	return !sameShare(vol, filepath.VolumeName(r)), err
}

// resolved returns base with its symbolic links resolved.
func (w *walk) resolved() (string, error) {
	if w.real == "" {
		vol := filepath.VolumeName(w.base)
		r, err := (&walk{}).from(vol+`\`, w.base[len(vol):])
		if err != nil {
			return "", err
		}
		w.real = r
	}
	return w.real, nil
}

// from walks rest from at, a folder that was walked already, and returns where it leads. rest is names, after ".."
// when it comes from a link's target.
func (w *walk) from(at, rest string) (string, error) {
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' })
	for i, part := range parts {
		if part == ".." {
			var err error
			if at, err = up(at); err != nil {
				return "", err
			}
			continue
		}
		next := filepath.Join(at, part)
		info, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			return filepath.Join(append([]string{next}, parts[i+1:]...)...), nil
		}
		if err != nil {
			return "", err
		}
		target, kind := linkTarget(next, info)
		if kind == notALink {
			at = next
			continue
		}
		w.links++
		if w.links > maxLinks || target == "" {
			return "", ErrLinks
		}
		if kind == junctionLink {
			// Whether its target leads elsewhere, and then on from the junction.
			if w.base != "" {
				if err := w.whole(target); err != nil {
					return "", err
				}
			}
			at = next
			continue
		}
		if err := w.check(target); err != nil {
			return "", err
		}
		left := `\` + strings.Join(parts[i+1:], `\`)
		if vol := filepath.VolumeName(target); vol != "" {
			return w.from(vol+`\`, target[len(vol):]+left)
		}
		if w.base != "" && strings.HasPrefix(target, "..") {
			// It may lead out of base, which wasn't resolved.
			if in, ok := below(at, w.base); ok || at == w.base {
				r, err := w.resolved()
				if err != nil {
					return "", err
				}
				at = filepath.Join(r, in)
			}
		}
		return w.from(at, target+left)
	}
	return at, nil
}

// up returns the folder that at is in. ".." out of a junction leads to another folder
// for Go than for Windows, and there is nothing above a drive or a share.
func up(at string) (string, error) {
	info, err := os.Lstat(at)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(at)
	if _, kind := linkTarget(at, info); kind != notALink || dir == at {
		return "", ErrLinks
	}
	return dir, nil
}

// written reports whether p is written in the one form that is followed, which Go and
// Windows read the same way: a drive and a backslash, or a server and a share, and
// then names. The target of a symbolic link can also be relative: names, with ".."
// only before them.
func written(p string) bool {
	vol := filepath.VolumeName(p)
	rest := p[len(vol):]
	switch {
	case vol == "":
		up := false
		for rest == ".." || strings.HasPrefix(rest, `..\`) {
			rest, up = strings.TrimPrefix(rest[2:], `\`), true
		}
		return up && rest == "" || names(strings.TrimSuffix(rest, `\`))
	case isDrive(vol):
		if rest == "" {
			return false // the current folder of that drive
		}
	case !strings.HasPrefix(vol, `\\`) || !names(vol[2:]):
		return false
	}
	rest, ok := strings.CutPrefix(rest, `\`)
	return rest == "" || ok && names(strings.TrimSuffix(rest, `\`))
}

// names reports whether p is names with one backslash between them. A name that ends
// in a dot or a space is none: Windows drops those at the end of a path, but not
// before the end.
func names(p string) bool {
	for name := range strings.SplitSeq(p, `\`) {
		if name == "" || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
			strings.ContainsFunc(name, func(r rune) bool { return r < ' ' || strings.ContainsRune(`<>:"/|?*`, r) }) {
			return false
		}
	}
	return true
}

func isDrive(vol string) bool { return len(vol) == 2 && vol[1] == ':' }

// sameShare compares two volumes. Only the case of ASCII letters is left out.
func sameShare(a, b string) bool {
	lower := func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}
	return strings.Map(lower, a) == strings.Map(lower, b)
}

// The kinds of an entry that linkTarget tells apart.
const (
	notALink = iota
	symbolicLink
	junctionLink
)

// linkTarget returns where the entry at path leads when it is a symbolic link or a
// junction, "" when its target can't be read. Anything else isn't a link: also a file
// or folder that a sync client keeps in the cloud, and a volume mounted in a folder.
func linkTarget(path string, info fs.FileInfo) (target string, kind int) {
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return "", notALink
	}
	target, err := os.Readlink(path) // fails for every other kind
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return target, symbolicLink
	case err != nil:
		if ok, ferr := isMountPoint(path); ferr == nil && !ok {
			return "", notALink
		}
		return "", junctionLink
	}
	if strings.HasPrefix(target, volumePrefix) && strings.Count(target[len(volumePrefix):], `\`) == 1 && strings.HasSuffix(target, `}\`) {
		return "", notALink
	}
	return target, junctionLink
}

// isMountPoint reports whether the entry at path is marked as a junction.
func isMountPoint(path string) (bool, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	var data syscall.Win32finddata
	h, err := syscall.FindFirstFile(p, &data)
	if err != nil {
		return false, err
	}
	_ = syscall.FindClose(h)
	return data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 && data.Reserved0 == tagMountPoint, nil
}
