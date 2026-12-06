package session

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// maxNameLen is the longest name ValidName accepts, in bytes (the rule is
// ASCII, so bytes and characters agree). It applies per name, so an area list
// of several names can be longer.
const maxNameLen = 64

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// NameRule describes ValidName in words, for error messages and help text.
const NameRule = "a name is lower-case letters, digits, '.', '_' and '-', starts with a letter or digit, " +
	"doesn't end in '.', is at most 64 bytes long and isn't a Windows device name (con, nul, com1, …)"

// ValidName reports whether s is a name a session may claim as its project or
// as one of its areas: it matches ^[a-z0-9][a-z0-9._-]*$, doesn't end in ".",
// is at most 64 bytes long and isn't a Windows device name on any platform
// (isDeviceName, so "nul.txt" counts too), so the same claim works on Linux,
// macOS and Windows.
func ValidName(s string) bool {
	return len(s) <= maxNameLen && nameRe.MatchString(s) && !strings.HasSuffix(s, ".") && !isDeviceName(s)
}

// ValidAreaList reports whether s is one or more names joined by "," with
// nothing else between them ("platform", "platform,billing"). Spaces around an
// element are refused here: set-context trims them before it joins the list.
func ValidAreaList(s string) bool {
	for _, a := range strings.Split(s, ",") {
		if !ValidName(a) {
			return false
		}
	}
	return true
}

// AreaNames splits an area list into its names.
func AreaNames(s string) []string { return strings.Split(s, ",") }

// CheckClaim returns an error naming the field, the offending value
// (neutralised) and the rule when c's project isn't a name or its area isn't
// an area list; nil otherwise.
func CheckClaim(c Claim) error {
	if !ValidName(c.Project) {
		return fmt.Errorf("invalid project %q: %s", Neutralise(c.Project), NameRule)
	}
	if !ValidAreaList(c.Area) {
		return fmt.Errorf("invalid area %q: an area is one or more names joined by ',' (no spaces), and %s",
			Neutralise(c.Area), NameRule)
	}
	return nil
}

// MissingNames returns the claim's names that exist in no checkout of the
// workspace (Checkouts(wsRoot)): the project when no checkout has a directory
// entry spelled exactly <project> in projects/ that is a directory, and each
// area (once, however often it is repeated) with no entry spelled exactly
// <area>.md in areas/ that is a regular
// file (links followed). Entries are listed and compared byte for byte rather
// than stat'ed by name, so a differently cased entry doesn't count on a
// case-insensitive file system. A missing or unreadable projects/ or areas/
// counts as no entry. When the worktrees can't be listed (the 400 ms timeout,
// or git failing), only wsRoot is checked, so a name that exists only in
// another worktree can be reported.
// The values must already pass CheckClaim, so each is one path component.
func MissingNames(wsRoot string, c Claim) (project bool, areas []string) {
	checkouts := Checkouts(wsRoot)
	project = !anyCheckoutHas(checkouts, "projects", c.Project, true)
	seen := map[string]bool{}
	for _, a := range AreaNames(c.Area) {
		if seen[a] { // a repeated area is reported once
			continue
		}
		seen[a] = true
		if !anyCheckoutHas(checkouts, "areas", a+".md", false) {
			areas = append(areas, a)
		}
	}
	return project, areas
}

func anyCheckoutHas(checkouts []Checkout, dir, name string, wantDir bool) bool {
	for _, co := range checkouts {
		if hasEntry(filepath.Join(co.Dir, dir), name, wantDir) {
			return true
		}
	}
	return false
}

// hasEntry reports whether dir holds an entry spelled exactly name that is a
// directory (wantDir) or a regular file, following a link.
func hasEntry(dir, name string, wantDir bool) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Name() != name {
			continue
		}
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			return false
		}
		if wantDir {
			return fi.IsDir()
		}
		return fi.Mode().IsRegular()
	}
	return false
}
