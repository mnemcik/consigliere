package session

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// MaxNameLen is the longest name ValidName accepts, in bytes (the rule is
// ASCII, so bytes and characters agree). It applies per name, so an area list
// of several names can be longer.
const MaxNameLen = 64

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
	return len(s) <= MaxNameLen && nameRe.MatchString(s) && !strings.HasSuffix(s, ".") && !isDeviceName(s)
}

// RenameDocs is the address of the procedure for renaming a project or area
// whose name isn't a name.
const RenameDocs = "https://github.com/mnemcik/consigliere/blob/main/docs/renaming-projects-and-areas.md"

// NameProblems returns why s isn't a name, one reason in words for each part
// of the rule it breaks, and nothing exactly when ValidName accepts it.
func NameProblems(s string) []string {
	if s == "" {
		return []string{"it is empty"}
	}
	var out []string
	if strings.ContainsFunc(s, func(r rune) bool { return !nameRune(r) }) {
		out = append(out, "it has a character other than lower-case letters, digits, '.', '_' and '-'")
	}
	if r, _ := utf8.DecodeRuneInString(s); !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		out = append(out, "it doesn't start with a letter or digit")
	}
	if strings.HasSuffix(s, ".") {
		out = append(out, "it ends in '.'")
	}
	if len(s) > MaxNameLen {
		out = append(out, fmt.Sprintf("it is longer than %d bytes", MaxNameLen))
	}
	if isDeviceName(s) {
		out = append(out, "it is a Windows device name")
	}
	return out
}

// nameRune reports whether a name can hold r.
func nameRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'
}

// ClaimWarnings returns one warning line for each value of a claim that isn't
// a name: the project, and each element of the comma-separated area list with
// the spaces around it removed (a repeated element once). The next major
// version of cg refuses such a claim. The values are quoted (Quote), and whether
// a folder or file has the name isn't looked up. For an old name in the record of
// renames of any of the workspace's checkouts, the line gives the new one.
func ClaimWarnings(c Claim, wsRoot string) []string {
	var out []string
	names := sync.OnceValue(func() *aliases { return aliasesOf(Checkouts(wsRoot)) })
	warn := func(flag, kind, v string) {
		if is := names().recorded.Lookup(kind, v); is != "" {
			out = append(out, fmt.Sprintf("warning: %s %s isn't a valid name: this %s was renamed to %s, so use that name; "+
				"the next major version of cg refuses the old one", flag, Quote(v), kind, is))
			return
		}
		out = append(out, fmt.Sprintf("warning: %s %s isn't a valid name (%s); the next major version of cg refuses it. "+
			"If a folder or file has this name, cg migrate names --apply renames it and lands that commit, by a push or pull request where the workspace does (without --apply it lists what would change): %s",
			flag, Quote(v), strings.Join(NameProblems(v), "; "), RenameDocs))
	}
	if !ValidName(c.Project) {
		warn("--project", RenameProject, c.Project)
	}
	seen := map[string]bool{}
	for _, a := range strings.Split(c.Area, ",") {
		a = strings.TrimSpace(a)
		if seen[a] || ValidName(a) {
			continue
		}
		seen[a] = true
		if a == "" {
			out = append(out, "warning: --area "+Quote(c.Area)+" has an empty element; the next major version of cg refuses it")
			continue
		}
		warn("--area", RenameArea, a)
	}
	return out
}
