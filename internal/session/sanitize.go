package session

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mnemcik/consigliere/internal/neutral"
)

func isControl(r rune) bool { return neutral.IsControl(r) }

// HasControl reports whether s has a control character (isControl).
func HasControl(s string) bool { return strings.ContainsFunc(s, isControl) }

func neutralised(r rune) bool { return neutral.Replaced(r) }

// Neutralise returns s with each control or invisible character and each byte
// that isn't valid UTF-8 replaced with "?" (neutral.String). cg prints badge
// values and directory names through it wherever they reach a terminal.
func Neutralise(s string) string { return neutral.String(s) }

// Printable reports whether Neutralise leaves s unchanged, so s can go into a
// printed command as it is. A value it changed must not: the "?" in it would
// name something else, or nothing.
func Printable(s string) bool { return Neutralise(s) == s }

// CommandArg reports whether s can go into a printed command as one argument:
// Printable, and not starting with "-", which the command would read as an
// option.
func CommandArg(s string) bool { return Printable(s) && !strings.HasPrefix(s, "-") }

// NeutraliseLines neutralises each line of s and keeps the line breaks and
// tabs between them, which can't start a line or hide text. A CR before a
// line break counts as part of it; any other CR shows as "?".
func NeutraliseLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if i < len(lines)-1 {
			l = strings.TrimSuffix(l, "\r")
		}
		cells := strings.Split(l, "\t")
		for j, c := range cells {
			cells[j] = Neutralise(c)
		}
		lines[i] = strings.Join(cells, "\t")
	}
	return strings.Join(lines, "\n")
}

// deviceNames are the Windows reserved names, lower case
// (https://learn.microsoft.com/en-us/windows/win32/fileio/naming-a-file).
var deviceNames = map[string]bool{
	"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true,
	"com6": true, "com7": true, "com8": true, "com9": true,
	"com¹": true, "com²": true, "com³": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true,
	"lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
	"lpt¹": true, "lpt²": true, "lpt³": true,
}

// isDeviceName reports whether v names a Windows device: the part before its
// first ".", trailing spaces removed, is a reserved name in any case, so
// "nul.txt", "con " and "con .md" count. Stricter than the cited page, which
// doesn't describe the trailing-space normalisation; safe for a guard.
func isDeviceName(v string) bool {
	stem, _, _ := strings.Cut(v, ".")
	stem = strings.TrimRight(stem, " ")
	return deviceNames[strings.ToLower(stem)]
}

// IsDeviceName is isDeviceName for other packages that check a file or folder name.
func IsDeviceName(v string) bool { return isDeviceName(v) }

// PathSafe reports whether a badge value can be used as one path component
// on the running platform (pathSafe).
func PathSafe(v string) bool { return pathSafe(v, isWindows) }

// pathSafe reports whether v is one path component: non-empty, no "/", not
// "." or "..", no control character (C0, DEL, C1); with windows also no "\"
// or ":", not a device name and not made only of dots and spaces. Upper case,
// spaces and other characters a folder name can hold pass, so a real folder
// of any spelling keeps working. On Windows any other value ending in "." or
// a space resolves to the folder without it, which only ever names another
// folder in the same directory.
func pathSafe(v string, windows bool) bool {
	if v == "" || v == "." || v == ".." || strings.Contains(v, "/") {
		return false
	}
	for _, r := range v {
		if isControl(r) {
			return false
		}
	}
	// Windows drops trailing dots and spaces from a path component, so ".. "
	// or "..." would name the parent or the directory itself.
	if windows && (strings.ContainsAny(v, `\:`) || isDeviceName(v) || strings.TrimRight(v, ". ") == "") {
		return false
	}
	return true
}

// Quote returns s neutralised and in double quotes, with each quote and
// backslash in it escaped, so a name from a file or folder can't end the
// quotes and go on as cg's own text.
func Quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(Neutralise(s)) + `"`
}

// QuotePath returns a path as it is when it holds only letters, digits and
// the punctuation common in paths, and otherwise like Quote; a backslash that
// separates folders isn't escaped.
func QuotePath(p string) string {
	special := func(r rune) bool {
		return r == utf8.RuneError || neutralised(r) || !unicode.IsLetter(r) && !unicode.IsDigit(r) &&
			!strings.ContainsRune("/._-+~@:", r) && r != filepath.Separator
	}
	switch {
	case p != "" && !strings.ContainsFunc(p, special):
		return p
	case filepath.Separator == '\\':
		return `"` + strings.ReplaceAll(Neutralise(p), `"`, `\"`) + `"`
	}
	return Quote(p)
}
