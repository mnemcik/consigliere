//go:build !windows

package session

import (
	"errors"
	"os"
	"syscall"
)

// openBadge opens a badge state file for reading without following it when
// it is a link (the open fails), without blocking when it is a FIFO, and
// without a terminal device becoming the controlling terminal, so the caller
// can check the opened file's type before reading.
func openBadge(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_NOCTTY, 0) //nolint:gosec // a badge in the session-context folder
}

// badgeIsFile reports whether the opened badge is a file cg reads: a regular
// file.
func badgeIsFile(_ *os.File, fi os.FileInfo) (bool, error) {
	return fi.Mode().IsRegular(), nil
}

// isNotFileOpenErr reports whether openBadge failed because the entry isn't a
// file cg reads: a link (ELOOP from O_NOFOLLOW), or a socket (ENXIO on Linux,
// EOPNOTSUPP on macOS).
func isNotFileOpenErr(err error) bool {
	return errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENXIO) || errors.Is(err, syscall.EOPNOTSUPP)
}

// openStateAppend opens a session state file in the session-context folder
// for appending, creating it when absent, as openBadge opens a badge: a link
// isn't followed (the open fails), a FIFO doesn't block it, and a terminal
// device doesn't become the controlling terminal, so the caller can check the
// opened file's type before writing.
func openStateAppend(path string) (*os.File, error) {
	return os.OpenFile(path, //nolint:gosec // a state file in the session-context folder
		os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_NOCTTY, 0o644)
}
