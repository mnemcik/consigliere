//go:build windows

package keptfiles

import (
	"errors"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// accessListsDiffer reports whether the folders have different access rules.
// Rules that are inherited count: a folder that was moved keeps those of the
// folder it was in before.
func accessListsDiffer(from, to *os.File) (bool, error) {
	a, err := accessRules(from)
	if err != nil {
		return false, err
	}
	b, err := accessRules(to)
	return a != b, err
}

// accessRules is the folder's access rules as text, in their order.
func accessRules(dir *os.File) (string, error) {
	sd, err := windows.GetSecurityInfo(windows.Handle(dir.Fd()), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION) {
		return "", nil // the disk has none
	}
	if err != nil {
		return "", err
	}
	s := sd.String()
	if s == "" {
		return "", errors.New("its folder's access rules can't be read")
	}
	// What is before the first rule only says how they came about. Without a
	// rule, it says whether everyone has access or nobody.
	if i := strings.IndexByte(s, '('); i >= 0 {
		s = s[i:]
	}
	return s, nil
}
