//go:build windows

package nofollow

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	if base, err = absolute(base); err != nil {
		return err
	}
	w := walk{base: base}
	if rest, ok := below(path, base); ok {
		_, err = w.from(base, rest)
	} else {
		_, err = w.whole(path)
	}
	return err
}

// absolute returns p clean, from the current folder when it names no volume.
func absolute(p string) (string, error) {
	if filepath.VolumeName(p) != "" {
		return filepath.Clean(p), nil
	}
	return filepath.Abs(p)
}

// below returns the part of path below the folder base, both clean.
func below(path, base string) (string, bool) {
	if !strings.HasSuffix(base, `\`) {
		base += `\`
	}
	if len(path) <= len(base) || !strings.EqualFold(path[:len(base)], base) {
		return "", false
	}
	return path[len(base):], true
}

// walk goes along a path as Windows does: a symbolic link is replaced by its target,
// and a junction stays in the path, so that ".." after it leads out of the folder it
// is in.
type walk struct {
	// base is the folder that looks, "" on a walk along base itself, where nothing
	// is refused for where it leads.
	base string
	// real is base with its symbolic links resolved, "" until it is needed.
	real  string
	links int
}

// whole walks the absolute path p and returns where it leads.
func (w *walk) whole(p string) (string, error) {
	vol := filepath.VolumeName(p)
	if elsewhere, err := w.elsewhere(vol); err != nil {
		return "", err
	} else if elsewhere {
		return "", ErrElsewhere
	}
	return w.from(vol+`\`, p[len(vol):])
}

// elsewhere reports whether the volume vol is neither a drive letter nor the share
// that base is on, as it is written or as it resolves.
func (w *walk) elsewhere(vol string) (bool, error) {
	if w.base == "" || len(vol) == 2 && vol[1] == ':' || strings.EqualFold(vol, filepath.VolumeName(w.base)) {
		return false, nil
	}
	r, err := w.resolved()
	return !strings.EqualFold(vol, filepath.VolumeName(r)), err
}

// resolved returns base with its symbolic links resolved.
func (w *walk) resolved() (string, error) {
	if w.real == "" {
		r, err := (&walk{}).whole(w.base)
		if err != nil {
			return "", err
		}
		w.real = r
	}
	return w.real, nil
}

// from walks rest from at, a folder that was walked already.
func (w *walk) from(at, rest string) (string, error) {
	parts := split(rest)
	for i, part := range parts {
		switch part {
		case ".":
			continue
		case "..":
			at = filepath.Dir(at)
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
		if w.links > maxLinks || !plain(target) {
			return "", ErrLinks
		}
		if kind == junctionLink {
			// Whether its target leads elsewhere, and then on from the junction.
			if w.base != "" {
				if _, err := w.whole(target); err != nil {
					return "", err
				}
			}
			at = next
			continue
		}
		left := `\` + strings.Join(parts[i+1:], `\`)
		if filepath.VolumeName(target) != "" {
			return w.whole(target + left)
		}
		if w.base != "" && slices.Contains(split(target), "..") {
			// It may lead out of base, which wasn't resolved.
			if in, ok := below(at, w.base); ok || strings.EqualFold(at, w.base) {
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

// split returns the parts of p.
func split(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '\\' || r == '/' })
}

// plain reports whether a link's target is one that Windows and Leads read the same
// way. It isn't when it is empty, when it begins with a separator and not with a
// volume (such a name can be a path on the current drive, or one in Windows' own
// object tree, where shares and devices are too), when ".." comes after a name
// (Windows takes both away without a look at the name), or when a name ends in a dot
// or a space (Windows drops it only in some places).
func plain(target string) bool {
	vol := filepath.VolumeName(target)
	if target == "" || vol == "" && os.IsPathSeparator(target[0]) {
		return false
	}
	names := vol != ""
	for _, part := range split(target[len(vol):]) {
		switch {
		case part == ".":
		case part == "..":
			if names {
				return false
			}
		case strings.HasSuffix(part, ".") || strings.HasSuffix(part, " "):
			return false
		default:
			names = true
		}
	}
	return true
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
	case err != nil && !isMountPoint(path):
		return "", notALink
	}
	if strings.HasPrefix(target, volumePrefix) && len(split(target[len(volumePrefix):])) == 1 {
		return "", notALink
	}
	return target, junctionLink
}

// isMountPoint reports whether the entry at path is marked as a junction.
func isMountPoint(path string) bool {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	var data syscall.Win32finddata
	h, err := syscall.FindFirstFile(p, &data)
	if err != nil {
		return false
	}
	_ = syscall.FindClose(h)
	return data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 && data.Reserved0 == tagMountPoint
}
