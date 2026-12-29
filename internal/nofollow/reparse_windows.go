//go:build windows

package nofollow

import (
	"encoding/binary"
	"io/fs"
	"slices"
	"strings"
	"syscall"
)

// The kinds of an entry that linkTarget tells apart.
const (
	notALink = iota
	symbolicLink
	junctionLink
	mountedVolume // not a link, but ".." doesn't lead out of it
)

// The tags of a symbolic link, and of a junction or a volume mounted in a folder.
const (
	tagSymlink    = 0xA000000C
	tagMountPoint = 0xA0000003
)

// relativeFlag marks a symbolic link whose target counts from its folder.
const relativeFlag = 1

// volumePrefix starts the target of a volume that is mounted in a folder.
const volumePrefix = `\\?\Volume{`

// linkTarget returns where the entry at path leads when it is a symbolic link or a
// junction, "" when that can't be read. Anything else isn't a link: also a file or
// folder that a sync client keeps in the cloud, and a volume mounted in a folder.
//
// It isn't os.Readlink, which cuts a target at its first zero character and doesn't
// say what kind of link it read.
func linkTarget(path string, info fs.FileInfo) (target string, kind int) {
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) == 0 {
		return "", notALink
	}
	data, err := reparseData(path)
	if err != nil {
		return "", symbolicLink
	}
	return parseReparse(data)
}

// reparseData reads the data of the reparse point at path without following it.
func reparseData(path string) ([]byte, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE, nil,
		syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	buf := make([]byte, syscall.MAXIMUM_REPARSE_DATA_BUFFER_SIZE)
	var n uint32
	if err := syscall.DeviceIoControl(h, syscall.FSCTL_GET_REPARSE_POINT, nil, 0, &buf[0], syscall.MAXIMUM_REPARSE_DATA_BUFFER_SIZE, &n, nil); err != nil {
		return nil, err
	}
	return buf[:min(int(n), len(buf))], nil
}

// parseReparse is linkTarget for the data of a reparse point. The data can come from
// anyone: a link whose data doesn't add up has no target. The layout is Windows'
// REPARSE_DATA_BUFFER: the tag (4 bytes), the length of what comes after the header
// (2), 2 unused; then the offset and the length in bytes of the target and of the name
// that is shown (2 each), for a symbolic link its flags (4), and the names.
func parseReparse(data []byte) (target string, kind int) {
	const header, lengths, flags = 8, 8, 4
	le := binary.LittleEndian
	if len(data) < header {
		return "", symbolicLink
	}
	names := lengths
	switch le.Uint32(data) {
	case tagSymlink:
		kind, names = symbolicLink, lengths+flags
	case tagMountPoint:
		kind = junctionLink
	default:
		return "", notALink
	}
	size := int(le.Uint16(data[4:]))
	data = data[header:]
	if size > len(data) || size < names {
		return "", kind
	}
	from, length := int(le.Uint16(data)), int(le.Uint16(data[2:]))
	relative := kind == symbolicLink && le.Uint32(data[lengths:])&relativeFlag != 0
	data = data[names:size]
	if from+length > len(data) || from%2 != 0 || length%2 != 0 {
		return "", kind
	}
	name := make([]uint16, length/2)
	for i := range name {
		name[i] = le.Uint16(data[from+2*i:])
	}
	if slices.Contains(name, 0) {
		return "", kind
	}
	target = syscall.UTF16ToString(name)
	if relative {
		return target, kind
	}
	// Any other target is a name in Windows' object tree. This is how Go writes it.
	target, ok := strings.CutPrefix(target, `\??\`)
	if !ok {
		return "", kind
	}
	if len(target) >= 2 && target[1] == ':' {
		return target, kind
	}
	if share, ok := strings.CutPrefix(target, `UNC\`); ok {
		return `\\` + share, kind
	}
	target = `\\?\` + target
	if kind == junctionLink && strings.HasPrefix(target, volumePrefix) && strings.HasSuffix(target, `}\`) && strings.Count(target[len(volumePrefix):], `\`) == 1 {
		return "", mountedVolume
	}
	return target, kind
}
