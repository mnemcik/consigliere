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

// ownerMayHave reports whether the owner of the folder to is the one of from, the
// user who runs this, or one who can get at every file anyway. An owner can
// change a folder's rules, whatever they are.
func ownerMayHave(from, to *os.File) (bool, error) {
	owner, err := ownerOf(to)
	if err != nil {
		return false, err
	}
	before, err := ownerOf(from)
	if err != nil {
		return false, err
	}
	if owner == nil || before == nil {
		return owner == before, nil // the disk has none, for both
	}
	if owner.Equals(before) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.IsWellKnown(windows.WinLocalSystemSid) {
		return true, nil
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false, err
	}
	return owner.Equals(user.User.Sid), nil
}

// ownerOf is nil when the disk has no owners.
func ownerOf(dir *os.File) (*windows.SID, error) {
	sd, err := windows.GetSecurityInfo(windows.Handle(dir.Fd()), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if noSecurity(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	owner, _, err := sd.Owner()
	if err == nil && owner == nil {
		err = errors.New("its folder's owner can't be read")
	}
	return owner, err
}

// noSecurity reports whether err says that the disk has no owners and rules.
func noSecurity(err error) bool {
	return errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION)
}

// accessRules is the folder's access rules as text, in their order.
func accessRules(dir *os.File) (string, error) {
	sd, err := windows.GetSecurityInfo(windows.Handle(dir.Fd()), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if noSecurity(err) {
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
