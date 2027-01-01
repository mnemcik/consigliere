// Package autosync updates a workspace's framework content by itself, as one
// commit on the landing branch that is made without a checkout. What the content
// is and how it is compared stays with cg sync, whose work the caller passes in.
package autosync

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/statefile"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// Reason is why an update wasn't made. It has nothing from the workspace in it.
type Reason string

// The reasons a message tells apart. A new one needs a text in reasonTexts.
const (
	Ahead       Reason = "ahead"       // commits here that origin doesn't have
	Unconfirmed Reason = "unconfirmed" // not known where the main checkout is
	Changes     Reason = "changes"     // uncommitted changes in a file it changes
	Untracked   Reason = "untracked"   // a file of the user's where it puts one
	Linked      Reason = "linked"      // a file it changes is, or is below, a link
	Encoded     Reason = "encoded"     // git stores a file in another form
	Commit      Reason = "commit"      // git couldn't make the commit
	Blocked     Reason = "blocked"     // the landing branch's checkout
	Busy        Reason = "busy"        // the push or the move failed
	Remote      Reason = "remote"      // origin can't be reached, or refused
	Timeout     Reason = "timeout"
	Unsure      Reason = "unsure" // the update may have landed
	Other       Reason = "other"
)

// Error is a Reason as an error.
type Error struct{ Reason Reason }

func (e Error) Error() string { return "the update wasn't made: " + string(e.Reason) }

// ReasonOf returns the reason for err, the error of a run with ctx.
func ReasonOf(ctx context.Context, err error) Reason {
	var own Error
	if errors.As(err, &own) && (ctx.Err() == nil || own.Reason == Unsure) {
		return own.Reason
	}
	switch rename.KindOf(rename.Failure(ctx, err)) {
	case rename.FailedTimeout:
		return Timeout
	case rename.FailedBusy:
		return Busy
	case rename.FailedUnsure:
		return Unsure
	case rename.FailedBlocked:
		return Blocked
	case rename.FailedRemote:
		return Remote
	case rename.FailedOther:
	}
	return Other
}

// Failure is an update that wasn't made, by the cg of that version.
type Failure struct {
	Reason  Reason `json:"reason"`
	Version string `json:"version"`
}

// State is what is remembered between two session starts.
type State struct {
	Open []Failure `json:"open,omitempty"` // not said yet, the oldest first
	Said *Failure  `json:"said,omitempty"` // the last one said
}

// stateFile is in the git folder that all worktrees of the repository share.
const stateFile = "cg-auto-sync.json"

const maxStateBytes = 64 << 10

// maxOpen is how many failures wait to be said. A later one says the most.
const maxOpen = 5

// Remembered reports whether anything is remembered for the repository of root.
func Remembered(ctx context.Context, root string) bool {
	common, err := gitx.OwnCommonDir(ctx, root)
	if err != nil {
		return false
	}
	_, err = os.Lstat(filepath.Join(common, stateFile))
	return err == nil
}

// Change reads what is remembered, lets change it and keeps it, while no other
// process does.
func Change(ctx context.Context, root string, change func(*State)) error {
	common, err := gitx.OwnCommonDir(ctx, root)
	if err != nil {
		return err
	}
	release, err := worktree.AcquireAutoSyncStateLock(ctx, root)
	if err != nil {
		return err
	}
	defer release()
	s := readState(common)
	change(s)
	if len(s.Open) == 0 && s.Said == nil {
		if err := os.Remove(filepath.Join(common, stateFile)); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return statefile.Write(common, stateFile, data)
}

// readState returns an empty state for a file that isn't valid.
func readState(common string) *State {
	s := &State{}
	known := func(f Failure) bool { _, ok := reasonTexts[f.Reason]; return ok }
	if data := statefile.Read(common, stateFile, maxStateBytes); data == nil || jsonx.Unmarshal(data, s) != nil ||
		s.Said != nil && !known(*s.Said) || slices.ContainsFunc(s.Open, func(f Failure) bool { return !known(f) }) {
		return &State{}
	}
	return s
}

// Failed adds a failure that waits to be said.
func (s *State) Failed(f Failure) {
	if n := len(s.Open); n > 0 && s.Open[n-1] == f {
		return
	}
	s.Open = append(s.Open, f)
	s.Open = s.Open[max(0, len(s.Open)-maxOpen):]
}

// Done forgets the failures, because the workspace has the content. Only that an
// update may have landed is still to be said.
func (s *State) Done() {
	s.Open = slices.DeleteFunc(s.Open, func(f Failure) bool { return f.Reason != Unsure })
	s.Said = nil
}

// Say returns the texts of the failures that wait. One that is the same as the
// last one said isn't said again.
func (s *State) Say() []string {
	var out []string
	for _, f := range s.Open {
		if s.Said == nil || *s.Said != f {
			out = append(out, f.text())
			s.Said = &f
		}
	}
	s.Open = nil
	return out
}
