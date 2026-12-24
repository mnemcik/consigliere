package session

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisibleRanges are the invisible and formatting characters Neutralise
// replaces besides the control characters: the INVISIBLE list of the
// session-overview extension's B11 rule (session-overview/bin/cg-overview in
// mnemcik/cg-extensions at 1fe901a), so cg and the extension agree. ZWJ,
// ZWNJ and the variation selectors are kept, as there. Pairs are inclusive.
var invisibleRanges = [][2]rune{
	{0x00AD, 0x00AD}, {0x034F, 0x034F}, {0x061C, 0x061C},
	{0x115F, 0x1160}, {0x17B4, 0x17B5}, {0x180E, 0x180E},
	{0x200B, 0x200B}, {0x200E, 0x200F}, {0x2028, 0x202E},
	{0x2060, 0x206F}, {0x3164, 0x3164}, {0xFEFF, 0xFEFF},
	{0xFFA0, 0xFFA0}, {0xFFF0, 0xFFFB}, {0x13430, 0x1343F},
	{0x1BCA0, 0x1BCA3}, {0x1D173, 0x1D17A}, {0xE0000, 0xE00FF},
	{0xE01F0, 0xE0FFF},
}

// isControl reports a C0 (U+0000–U+001F), DEL (U+007F) or C1 (U+0080–U+009F)
// code point.
func isControl(r rune) bool {
	return r < 0x20 || (r >= 0x7F && r <= 0x9F)
}

// HasControl reports whether s has a control character (isControl).
func HasControl(s string) bool { return strings.ContainsFunc(s, isControl) }

func neutralised(r rune) bool {
	if isControl(r) {
		return true
	}
	for _, rg := range invisibleRanges {
		if r >= rg[0] && r <= rg[1] {
			return true
		}
	}
	return false
}

// Neutralise returns s with each control character (C0, DEL, C1), each
// invisible or formatting character of invisibleRanges and each byte that
// isn't valid UTF-8 (a lone 0x9B is the 8-bit CSI) replaced with "?", one "?"
// per character or byte. cg prints badge values and directory names through it
// wherever they reach a terminal, so a value can't move the cursor, change
// colours, split a line or hide text; JSON output doesn't need it. A string
// with none of them is returned unchanged.
func Neutralise(s string) string {
	clean := true
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || neutralised(r) {
			clean = false
			break
		}
		i += size
	}
	if clean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || neutralised(r) {
			b.WriteByte('?')
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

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
