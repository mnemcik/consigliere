package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mnemcik/consigliere/internal/jsonx"
)

// What a session on hold waits for (Hold.For).
const (
	HoldSession = "session" // another session's result
	HoldPerson  = "person"  // a person
	HoldSleep   = "sleep"   // nothing: set aside on purpose
)

// maxHoldNote is the longest note cg hold takes, in characters, and
// shownHoldNote how much of it the status line shows.
const (
	maxHoldNote   = 200
	shownHoldNote = 40
)

// holdMarks are the status line's marks.
var holdMarks = map[string]string{HoldSession: "⏳", HoldPerson: "👤", HoldSleep: "💤"}

// Hold says that an open session isn't being worked in: it waits for someone or
// was set aside. The badge file's "hold" key is its only record.
type Hold struct {
	For   string    // HoldSession, HoldPerson or HoldSleep
	Note  string    // free text, "" for none
	Since time.Time // UTC
}

// holdRecord is a Hold as the badge file and cg active --json hold it.
type holdRecord struct {
	For   string `json:"for"`
	Note  string `json:"note"`
	Since string `json:"since"`
}

// MarshalJSON writes the hold's three keys, the time as RFC 3339 in UTC.
func (h *Hold) MarshalJSON() ([]byte, error) {
	return json.Marshal(holdRecord{h.For, h.Note, h.Since.UTC().Format(time.RFC3339)})
}

// String is the hold as cg prints it: neutralised, the time in local time.
func (h *Hold) String() string {
	s := h.For
	if h.Note != "" {
		s += ": " + h.shortNote(maxHoldNote)
	}
	return s + " (since " + h.Since.Local().Format("2006-01-02 15:04") + ")"
}

// mark is the hold as the status line shows it.
func (h *Hold) mark() string {
	if h.Note == "" {
		return holdMarks[h.For]
	}
	return holdMarks[h.For] + " " + h.shortNote(shownHoldNote)
}

// shortNote is the note, neutralised and cut to limit characters: a badge file
// that cg hold didn't write can hold a longer one.
func (h *Hold) shortNote(limit int) string {
	note := []rune(Neutralise(h.Note))
	if len(note) > limit {
		note = append(note[:limit:limit], '…')
	}
	return string(note)
}

// parseHold reads the "hold" key of a state file. A value of another shape, or
// one that names something else to wait for, is no hold. The key is read by its
// exact name, as ClearHold removes it.
func parseHold(data []byte) *Hold {
	var f map[string]json.RawMessage
	if jsonx.Unmarshal(data, &f) != nil || len(f[keyHold]) == 0 {
		return nil
	}
	var r holdRecord
	if jsonx.Unmarshal(f[keyHold], &r) != nil || holdMarks[r.For] == "" {
		return nil
	}
	since, err := time.Parse(time.RFC3339, r.Since)
	if err != nil {
		return nil
	}
	return &Hold{For: r.For, Note: r.Note, Since: since.UTC()}
}

// ErrNoProject is SetHold's error for a session that has recorded no project.
var ErrNoProject = errors.New("this session has recorded no project")

// badgeError is an error from reading the badge at path, with the path named once
// and neutralised: a folder's name can hold a line break.
func badgeError(path string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s %s: %w", pe.Op, Neutralise(pe.Path), pe.Err)
	}
	return fmt.Errorf("%s: %w", Neutralise(path), err)
}

// SetHold puts a session on hold, in place of an earlier hold. note is trimmed.
func SetHold(root, sessionID, what, note string, now time.Time) (*Hold, error) {
	if !ValidSessionID(sessionID) {
		return nil, fmt.Errorf("invalid session id %q", sessionID)
	}
	if holdMarks[what] == "" {
		return nil, fmt.Errorf("a session can't be on hold for %s", Quote(what))
	}
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n > maxHoldNote {
		return nil, fmt.Errorf("the note has %d characters; at most %d are kept", n, maxHoldNote)
	}
	h := &Hold{For: what, Note: note, Since: now.UTC().Truncate(time.Second)}
	path := ContextFile(root, sessionID)
	read := func() (map[string]any, error) {
		m, err := readContextMap(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNoProject
		}
		if err != nil {
			return nil, badgeError(path, err)
		}
		if p, _ := m[keyProject].(string); strings.TrimSpace(p) == "" {
			return nil, ErrNoProject
		}
		return m, nil
	}
	// Looked at before the lock too, so that a refusal leaves no lock file. A badge
	// that cg active and the status line can't read would show no hold.
	if _, err := ReadContext(root, sessionID); err != nil {
		return nil, badgeError(path, err)
	}
	if _, err := read(); err != nil {
		return nil, err
	}
	return h, withBadgeLock(root, sessionID, func() error {
		m, err := read()
		if err != nil {
			return err
		}
		m[keyHold] = h
		return writeJSONAtomic(path, m)
	})
}

// ClearHold ends a session's hold, a damaged one too, and reports whether there
// was one. Without one it writes nothing.
func ClearHold(root, sessionID string) (bool, error) {
	if !ValidSessionID(sessionID) {
		return false, fmt.Errorf("invalid session id %q", sessionID)
	}
	path := ContextFile(root, sessionID)
	read := func() (map[string]any, bool, error) {
		m, err := readContextMap(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil { // cg hold clear reads two badges: say which
			return nil, false, badgeError(path, err)
		}
		_, held := m[keyHold]
		return m, held, nil
	}
	// The gate asks on every prompt: most sessions need no lock.
	if _, held, err := read(); err != nil || !held {
		return false, err
	}
	cleared := false
	err := withBadgeLock(root, sessionID, func() error {
		m, held, err := read()
		if err != nil || !held {
			return err
		}
		delete(m, keyHold)
		cleared = true
		return writeJSONAtomic(path, m)
	})
	return cleared && err == nil, err
}

// dropHold removes the hold from the badge of a session that ended, which keeps
// its modification time, so the badge ages as it did. The caller holds the lock.
func dropHold(root, sessionID string) error {
	path := ContextFile(root, sessionID)
	m, mtime, err := readContextMapAt(path)
	if err != nil {
		return err
	}
	if _, held := m[keyHold]; !held {
		return nil
	}
	delete(m, keyHold)
	return writeJSONAtomicAt(path, m, mtime)
}

// holdPrompt is what a prompt starts with that the gate answers itself.
const holdPrompt = "cg hold"

// HoldPrompt reports whether a prompt is a cg hold command, which the gate runs
// in the model's place, and returns its word and its note. The text isn't a
// shell's: only one pair of quotes around the whole note is dropped.
func HoldPrompt(prompt string) (word, note string, ok bool) {
	prompt = strings.TrimSpace(prompt)
	rest, found := strings.CutPrefix(prompt, holdPrompt)
	if !found || rest != "" && rest[0] != ' ' || strings.ContainsAny(prompt, "\r\n") {
		return "", "", false
	}
	word, note, _ = strings.Cut(strings.TrimSpace(rest), " ")
	note = strings.TrimSpace(note)
	if n := len(note); n >= 2 && (note[0] == '"' || note[0] == '\'') && strings.IndexByte(note[1:], note[0]) == n-2 {
		note = note[1 : n-1]
	}
	return word, note, true
}
