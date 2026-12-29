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
// hook for about 20 seconds. The parts of path that are base itself aren't checked.
// It returns nil for a path that doesn't exist. A link swapped in after the look
// isn't noticed.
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
		return w.from(base, rest)
	}
	return w.whole(path)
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

// walk is one run of Leads.
type walk struct {
	base  string
	links int
}

// whole walks the absolute path p.
func (w *walk) whole(p string) error {
	vol := filepath.VolumeName(p)
	if w.elsewhere(vol) {
		return ErrElsewhere
	}
	return w.from(vol+`\`, p[len(vol):])
}

// elsewhere reports whether the volume vol is neither a drive letter nor the share
// that base is on, as it is written or as it resolves.
func (w *walk) elsewhere(vol string) bool {
	if len(vol) == 2 && vol[1] == ':' || strings.EqualFold(vol, filepath.VolumeName(w.base)) {
		return false
	}
	r, err := filepath.EvalSymlinks(w.base)
	return err != nil || !strings.EqualFold(vol, filepath.VolumeName(r))
}

// from walks rest from at, a folder that was walked already.
func (w *walk) from(at, rest string) error {
	parts := strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' || r == '/' })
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
			return nil
		}
		target, link := "", false
		if err == nil {
			if target, link, err = linkTarget(next, info); err != nil {
				return ErrLinks
			}
		}
		if !link {
			at = next
			continue
		}
		w.links++
		if w.links > maxLinks {
			return ErrLinks
		}
		left := `\` + strings.Join(parts[i+1:], `\`)
		vol := filepath.VolumeName(target)
		switch {
		case vol != "":
			return w.whole(target + left)
		case target != "" && os.IsPathSeparator(target[0]):
			if isObjectPath(target) {
				return ErrElsewhere
			}
			return w.from(filepath.VolumeName(at)+`\`, target+left)
		}
		return w.from(at, target+left)
	}
	return nil
}

// isObjectPath reports whether a link's target is a name of Windows' own object
// tree, which only looks like a path on the current drive: a share or a device can
// be written that way too.
func isObjectPath(target string) bool {
	first, _, _ := strings.Cut(target[1:], `\`)
	for _, n := range []string{"Device", "DosDevices", "GLOBAL??", "??"} {
		if strings.EqualFold(first, n) {
			return true
		}
	}
	return false
}

// linkTarget returns where the entry at path leads when it is a symbolic link or a
// junction. Anything else isn't a link: also a file or folder that a sync client
// keeps in the cloud, and a volume mounted in a folder. The error says that it is a
// link whose target can't be read.
func linkTarget(path string, info fs.FileInfo) (target string, link bool, err error) {
	symlink := info.Mode()&fs.ModeSymlink != 0
	if !symlink && info.Mode()&fs.ModeIrregular == 0 {
		return "", false, nil
	}
	target, err = os.Readlink(path)
	if err != nil {
		if symlink || isMountPoint(path) {
			return "", true, err
		}
		return "", false, nil
	}
	if len(target) >= len(volumePrefix) && strings.EqualFold(target[:len(volumePrefix)], volumePrefix) {
		return "", false, nil
	}
	return target, true, nil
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
