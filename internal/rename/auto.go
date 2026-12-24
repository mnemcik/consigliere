package rename

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/keptfiles"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/session"
)

// Open says what a run would do on the landing branch, and what it would leave.
type Open struct {
	Renames int      // items it would rename
	NoName  []string // IDs of those without a proposed name
	// Leftovers is how many of NoName have the old name of an item that was
	// renamed before.
	Leftovers int
	Fixed     []string // IDs of links and submodules
}

// Look finds what is open in o.Root at the commit tip of the landing branch.
// It asks for the workspace's checkouts only when there is something.
func Look(ctx context.Context, o *ApplyOptions, tip string, checkouts func() ([]session.Checkout, error)) (Open, error) {
	t, err := ReadTree(ctx, o.Root, tip)
	if err != nil {
		return Open{}, err
	}
	on, err := t.Items(ctx)
	if err != nil {
		return Open{}, err
	}
	old := func(n string) bool { return !session.ValidName(n) }
	if !slices.ContainsFunc(on.Names[namecheck.Project], old) && !slices.ContainsFunc(on.Names[namecheck.Area], old) {
		return Open{}, nil
	}
	cs, err := checkouts()
	if err != nil {
		return Open{}, err
	}
	record, _ := t.Record(ctx) // a run says when it can't be read
	var open Open
	for _, it := range namecheck.Find(&namecheck.Options{Checkouts: cs, Indexes: o.Indexes, ParseIndex: o.ParseIndex,
		Tip: on.Tip(o.Lander.Label()), NoReferences: true}).Items {
		switch {
		case !it.OnTip:
		case on.Fixed[it.Kind][it.Name] != "":
			open.Fixed = append(open.Fixed, it.ID)
		case it.Proposal != "":
			open.Renames++
		default:
			open.NoName = append(open.NoName, it.ID)
			if record.Lookup(kindName(it.Kind), it.Name) != "" {
				open.Leftovers++
			}
		}
	}
	return open, nil
}

// Auto is what the renames at session start remember between two starts. It has
// names from the workspace, so nothing in it is printed but the numbers.
type Auto struct {
	// Run is set while a run goes on. One that is still there when no run holds
	// the lock was cut off.
	Run *AutoRun `json:"run,omitempty"`
	// Done are results that no session start has reported.
	Done []AutoDone `json:"done,omitempty"`
	// Said is the reason reported last for why nothing was renamed, and Fixed
	// the items reported last that have to be renamed by hand.
	Said  string `json:"said,omitempty"`
	Fixed string `json:"fixed,omitempty"`
	// Since is the main checkout's commit before a pull whose renames a session
	// start had no time to finish there, "" when there is none.
	Since string `json:"since,omitempty"`
	// Left are the files that couldn't be moved to a new folder.
	Left []Move `json:"left,omitempty"`
}

// AutoRun is where a run began.
type AutoRun struct {
	Tip  string `json:"tip"`  // the landing branch
	Main string `json:"main"` // the main checkout, "" without one
}

// AutoDone is what a run did.
type AutoDone struct {
	Projects   int  `json:"projects,omitempty"`
	Areas      int  `json:"areas,omitempty"`
	References bool `json:"references,omitempty"` // it only rewrote references to earlier renames
	Moved      int  `json:"moved,omitempty"`
	Unignored  int  `json:"unignored,omitempty"` // of Moved
	Stays      int  `json:"stays,omitempty"`
	Indexes    int  `json:"indexes,omitempty"` // paths in .cg.json that aren't right any more
	Pending    bool `json:"pending,omitempty"` // the main checkout doesn't have the rename yet
	Unverified bool `json:"unverified,omitempty"`
	CutOff     bool `json:"cutOff,omitempty"` // found out later, so not all it left to correct is known
	// Failure is why it did nothing: a FailureKind and, after a colon, a hash
	// that tells two failures of a kind apart.
	Failure string `json:"failure,omitempty"`
}

// Move is a file, or a name in another spelling, that has to move. Both paths
// are from the workspace, with "/".
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// autoFile is in the repository's git folder.
const autoFile = "cg-rename.json"

// maxAutoBytes and maxMoves bound what is kept: a run can leave any number of
// files.
const (
	maxAutoBytes = 4 << 20
	maxMoves     = 1000
)

// ReadAuto reads what is remembered for the repository of root. A file that is
// missing or can't be read counts as empty.
func ReadAuto(ctx context.Context, root string) *Auto {
	a := &Auto{}
	dir, err := commonDir(ctx, root)
	if err != nil {
		return a
	}
	f, err := nofollow.OpenUnder(dir, autoFile)
	if err != nil {
		return a
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxAutoBytes+1))
	if err != nil || len(data) > maxAutoBytes || json.Unmarshal(data, a) != nil {
		return &Auto{}
	}
	return a
}

// Write replaces what is remembered.
func (a *Auto) Write(ctx context.Context, root string) error {
	dir, err := commonDir(ctx, root)
	if err != nil {
		return err
	}
	a.Left = a.Left[:min(len(a.Left), maxMoves)]
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, autoFile+".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, autoFile))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func commonDir(ctx context.Context, root string) (string, error) {
	out, err := gitx.Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return gitx.OSPath(out), err
}

// FailureKind is why a run failed, without anything from the workspace.
type FailureKind string

// The kinds a message tells apart.
const (
	FailedTimeout FailureKind = "timeout"
	FailedBusy    FailureKind = "busy"    // the push or the move failed, or another run took too long
	FailedUnsure  FailureKind = "unsure"  // the push may have succeeded
	FailedBlocked FailureKind = "blocked" // the landing checkout, or files in the way
	FailedRemote  FailureKind = "remote"  // origin can't be reached, or refused
	FailedOther   FailureKind = "other"
)

var objectID = regexp.MustCompile(`[0-9a-f]{7,}`)

// Failure gives err the form of AutoDone.Failure. Two errors that differ only in
// commits are the same.
func Failure(ctx context.Context, err error) string {
	kind := FailedOther
	var coded *cgerr.CodedError
	switch {
	case ctx.Err() != nil:
		return string(FailedTimeout)
	case !errors.As(err, &coded):
	case coded.Code == cgerr.ExitPushFail:
		return string(FailedBusy)
	case coded.Code == cgerr.ExitAssertFail:
		return string(FailedUnsure)
	case coded.Code == cgerr.ExitRemote:
		return string(FailedRemote)
	case coded.Code == cgerr.ExitLandingBlocked:
		kind = FailedBlocked
	}
	sum := sha256.Sum256([]byte(objectID.ReplaceAllString(err.Error(), "")))
	return string(kind) + ":" + hex.EncodeToString(sum[:8])
}

// KindOf returns the kind in an AutoDone.Failure.
func KindOf(failure string) FailureKind {
	kind, _, _ := strings.Cut(failure, ":")
	return FailureKind(kind)
}

// Head returns the main checkout's commit, "" when there is none or it can't be
// confirmed where that checkout is.
func Head(ctx context.Context, root string) string {
	dir := confirmedMainDir(ctx, root)
	if dir == "" {
		return ""
	}
	id, err := gitx.RevParse(ctx, dir, "HEAD")
	if err != nil {
		return ""
	}
	return id
}

// confirmedMainDir is the top of the main checkout, "" when there is none.
func confirmedMainDir(ctx context.Context, root string) string {
	if CheckMainCheckout(ctx, root) != nil {
		return ""
	}
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil || len(list) == 0 || list[0].Bare {
		return ""
	}
	return list[0].Path
}

// NewRenames returns the renames that the record has at the commit to and not at
// from, and whose new name is an item there while the old one isn't.
func NewRenames(ctx context.Context, root, from, to string) []session.Rename {
	if from == "" || to == "" || from == to {
		return nil
	}
	t, err := ReadTree(ctx, root, to)
	if err != nil {
		return nil
	}
	now, err := t.Record(ctx)
	if err != nil || len(now.Entries) == 0 {
		return nil
	}
	var had session.Renames
	if before, err := ReadTree(ctx, root, from); err != nil {
		return nil
	} else if had, err = before.Record(ctx); err != nil {
		return nil // not known, so none is known to be new
	}
	var out []session.Rename
	for _, r := range now.Entries {
		if k := kindOf(r); !slices.Contains(had.Entries, r) && t.has(k, r.New) && !t.has(k, r.Old) {
			out = append(out, r)
		}
	}
	return out
}

// TidyMain does what Tidy does in the main checkout, for the renames that it got
// between the commits from and to. unignored is how many of the moved files git
// ignored before and doesn't any more.
func TidyMain(ctx context.Context, root, from, to string) (moved, unignored int, stays []Stays) {
	renames := NewRenames(ctx, root, from, to)
	if len(renames) == 0 {
		return 0, 0, nil
	}
	dir, behind, err := mainCheckout(ctx, root, to)
	if err != nil {
		return 0, 0, []Stays{noPrefix}
	}
	if dir == "" || behind {
		return 0, 0, nil
	}
	moved, stays, names := Tidy(ctx, dir, renames)
	return moved, len(names), stays
}

// Again returns what can be tried again of what stays: single files, and names
// to spell in another way.
func Again(stays []Stays) []Move {
	var out []Move
	for _, s := range stays {
		if s.to != "" {
			out = append(out, Move{From: s.Path, To: s.to})
		}
	}
	return out
}

// MoveAgain tries the moves that failed before in the main checkout, each for
// its exact path. It returns how many it made, how many of those files git
// ignored before and doesn't any more, and what is still left. A move
// is dropped when its file is gone, or when git tracks it: then the old name is
// in use again. When ctx ends, those it didn't get to come first in left.
func MoveAgain(ctx context.Context, root string, moves []Move) (moved, unignored int, left []Move) {
	top := confirmedMainDir(ctx, root)
	prefix, err := topPrefix(ctx, root)
	if top == "" || err != nil {
		return 0, 0, moves
	}
	dir := filepath.Join(top, filepath.FromSlash(prefix))
	ws, err := os.OpenRoot(dir)
	if err != nil {
		return 0, 0, moves
	}
	defer func() { _ = ws.Close() }()
	for i, m := range moves {
		if ctx.Err() != nil {
			return moved, unignored, append(slices.Clone(moves[i:]), left...)
		}
		from, to := strings.SplitN(m.From, "/", 3), strings.SplitN(m.To, "/", 3)
		if !fs.ValidPath(m.From) || !fs.ValidPath(m.To) || !filepath.IsLocal(m.From) || !filepath.IsLocal(m.To) || len(from) < 2 || len(from) != len(to) ||
			from[0] != to[0] || from[0] != path.Dir(namecheck.Project.Path("x")) && from[0] != path.Dir(namecheck.Area.Path("x")) || strings.ContainsRune(from[1], filepath.Separator) {
			continue // not what a run writes
		}
		var ignored []string
		// Asked only for a file that can be moved: git takes a while for each.
		done, keep := moveAgain(ws, from, to, func() (free, keep bool) {
			tracked, err := gitx.RunRaw(ctx, dir, "ls-files", "-z", "--", ":(top,literal)"+prefix+m.From)
			if err != nil || len(tracked) > 0 {
				return false, err != nil
			}
			ignored, err = untracked(ctx, dir, prefix+m.From, "--ignored")
			return err == nil, err != nil
		})
		switch {
		case done:
			moved++
			if len(ignored) > 0 {
				if shown, err := untracked(ctx, dir, prefix+m.To); err != nil || len(shown) > 0 {
					unignored++
				}
			}
		case keep:
			left = append(left, m)
		}
	}
	return moved, unignored, left
}

// moveAgain moves one file when nothing is in the way and check, which is asked
// last, says that it is free. keep is set when it can be tried later.
func moveAgain(ws *os.Root, from, to []string, check func() (free, keep bool)) (done, keep bool) {
	folder, _, err := keptfiles.OpenFolder(ws, from[0])
	if err != nil {
		return false, true
	}
	defer func() { _ = folder.Close() }()
	if len(from) == 2 {
		return false, respell(folder, from[1], to[1]) != nil
	}
	src, _, err := keptfiles.OpenFolder(folder, from[1])
	if err != nil {
		return false, !errors.Is(err, os.ErrNotExist)
	}
	dst, _, err := keptfiles.OpenFolder(folder, to[1])
	if err != nil {
		_ = src.Close()
		return false, true
	}
	switch _, err := src.Lstat(from[2]); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil || occupied(dst, to[2]) != "":
		keep = true
	default:
		if done, keep = check(); !done {
			break
		}
		if keptfiles.Move(src, dst, from[2]) != nil {
			done, keep = false, true
			break
		}
		for p := path.Dir(from[2]); p != "." && keptfiles.RemoveDir(src, p) == nil; p = path.Dir(p) {
		}
	}
	_ = src.Close() // Windows removes no folder that is open
	_ = dst.Close()
	if done {
		_ = keptfiles.RemoveDir(folder, from[1]) // fails when something is left in it
	}
	return done, keep
}
