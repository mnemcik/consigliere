package session

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mnemcik/consigliere/internal/jsonx"
)

// RenamesFile is the record of the projects and areas cg renamed, relative to
// the workspace. It is committed with the workspace, so every machine and
// branch can tell what became of an old name.
const RenamesFile = ".cg/renames.json"

// The limits of the record. A larger one isn't read: it can come with a cloned
// workspace.
const (
	MaxRenamesBytes = 1 << 20
	MaxRenames      = 1000
)

// The kinds of item a Rename can have.
const (
	RenameProject = "project"
	RenameArea    = "area"
)

// Rename is one entry of the record.
type Rename struct {
	Kind string // RenameProject or RenameArea
	Old  string
	New  string
}

// Renames is the record.
type Renames struct {
	Entries []Rename
	// Ignored are the entries that don't count, as JSON. They are kept when
	// the record is written: a newer cg may know what they mean.
	Ignored []json.RawMessage
}

type renameJSON struct {
	Kind string `json:"kind"`
	Old  string `json:"old,omitempty"`
	// OldHex is the old name when it isn't valid UTF-8, which JSON can't hold.
	OldHex string `json:"oldHex,omitempty"`
	New    string `json:"new"`
}

type renamesJSON struct {
	Renames []json.RawMessage `json:"renames"`
}

// ParseRenames reads the record. An entry counts only when its kind is known,
// its old name is one part of a path that isn't a name (ValidName) and its new
// name is a name; so the most a crafted record can do is to rename within
// projects/ and areas/. An error means that the record as a whole can't be
// used.
func ParseRenames(data []byte) (Renames, error) {
	if len(data) > MaxRenamesBytes {
		return Renames{}, errors.New("it is larger than 1 MiB")
	}
	var doc renamesJSON
	if err := jsonx.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), &doc); err != nil {
		return Renames{}, errors.New("it isn't valid JSON of the expected form") // json's error can quote the file
	}
	if len(doc.Renames) > MaxRenames {
		return Renames{}, fmt.Errorf("it has more than %d entries", MaxRenames)
	}
	var r Renames
	for _, raw := range doc.Renames {
		e, ok := parseRename(raw)
		if !ok {
			r.Ignored = append(r.Ignored, raw)
			continue
		}
		r.Add(e)
	}
	return r, nil
}

func parseRename(raw json.RawMessage) (Rename, bool) {
	var j renameJSON
	if jsonx.Unmarshal(raw, &j) != nil {
		return Rename{}, false
	}
	if j.OldHex != "" {
		b, err := hex.DecodeString(j.OldHex)
		if err != nil || j.Old != "" || utf8.Valid(b) {
			return Rename{}, false
		}
		j.Old = string(b)
	}
	e := Rename{Kind: j.Kind, Old: j.Old, New: j.New}
	return e, e.valid()
}

func (e Rename) valid() bool {
	return (e.Kind == RenameProject || e.Kind == RenameArea) &&
		e.Old != "" && e.Old != "." && e.Old != ".." && !strings.ContainsAny(e.Old, "/\x00") &&
		!ValidName(e.Old) && ValidName(e.New)
}

// Lookup returns the new name recorded for an old one, or "".
func (r *Renames) Lookup(kind, old string) string {
	for _, e := range r.Entries {
		if e.Kind == kind && e.Old == old {
			return e.New
		}
	}
	return ""
}

// Add records a rename. An old name that is in the record already keeps its
// first new name: branches from before that rename still mean that item.
func (r *Renames) Add(e Rename) {
	if r.Lookup(e.Kind, e.Old) == "" {
		r.Entries = append(r.Entries, e)
	}
}

// Marshal returns the record as it is written: the same renames always give
// the same bytes.
func (r *Renames) Marshal() ([]byte, error) {
	entries := append([]Rename(nil), r.Entries...)
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Kind != b.Kind {
			return a.Kind == RenameProject
		}
		return a.Old < b.Old
	})
	lines := make([]string, 0, len(entries)+len(r.Ignored))
	for _, e := range entries {
		j := renameJSON{Kind: e.Kind, Old: e.Old, New: e.New}
		if !utf8.ValidString(e.Old) {
			j.Old, j.OldHex = "", hex.EncodeToString([]byte(e.Old))
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(j); err != nil {
			return nil, err
		}
		lines = append(lines, strings.TrimSpace(b.String()))
	}
	ignored := make([]string, 0, len(r.Ignored))
	for _, raw := range r.Ignored {
		var b bytes.Buffer
		if err := jsonx.Compact(&b, raw); err != nil {
			return nil, err
		}
		ignored = append(ignored, b.String())
	}
	sort.Strings(ignored)
	lines = append(lines, ignored...)
	if len(lines) > MaxRenames {
		return nil, fmt.Errorf("the record of renames would have more than %d entries", MaxRenames)
	}
	out := "{\n  \"renames\": [\n    " + strings.Join(lines, ",\n    ") + "\n  ]\n}\n"
	if len(lines) == 0 {
		out = "{\n  \"renames\": []\n}\n"
	}
	if len(out) > MaxRenamesBytes {
		return nil, errors.New("the record of renames would be larger than 1 MiB")
	}
	return []byte(out), nil
}
