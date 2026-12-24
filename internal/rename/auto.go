package rename

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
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

// Auto is what the renames at session start remember between two starts.
type Auto struct {
	// Run is set from just before a run lands its commit until its end. One that
	// is still there when no run holds the lock was cut off or lost origin.
	Run *AutoRun `json:"run,omitempty"`
	// Done are results that no session start has reported.
	Done []AutoDone `json:"done,omitempty"`
	// Said is the reason reported last for why nothing was renamed, and Fixed
	// the items reported last that have to be renamed by hand.
	Said  string `json:"said,omitempty"`
	Fixed string `json:"fixed,omitempty"`
}

// AutoRun is a run that can have landed its commit without knowing.
type AutoRun struct {
	Commit string `json:"commit"`
}

// AutoDone is what a run did.
type AutoDone struct {
	Projects   int  `json:"projects,omitempty"`
	Areas      int  `json:"areas,omitempty"`
	References bool `json:"references,omitempty"` // it only rewrote references to earlier renames
	Moved      int  `json:"moved,omitempty"`
	Unignored  int  `json:"unignored,omitempty"` // of Moved
	Stays      int  `json:"stays,omitempty"`
	Unfinished bool `json:"unfinished,omitempty"` // the time ran out, so more files can have stayed
	Indexes    int  `json:"indexes,omitempty"`    // paths in .cg.json that aren't right any more
	Pending    bool `json:"pending,omitempty"`    // the main checkout doesn't have the rename yet
	Unverified bool `json:"unverified,omitempty"`
	CutOff     bool `json:"cutOff,omitempty"`  // found out later, so not all it left to correct is known
	Unknown    bool `json:"unknown,omitempty"` // whether it landed can't be found out any more
	// Failure is why it did nothing: a FailureKind and, after a colon, a hash
	// that tells two failures of a kind apart.
	Failure string `json:"failure,omitempty"`
}

// autoFile is in the repository's git folder.
const autoFile = "cg-rename.json"

// maxAutoBytes is far more than Write writes.
const maxAutoBytes = 4 << 20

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
	if err != nil || len(data) > maxAutoBytes || json.Unmarshal(data, a) != nil || a.Run != nil && !fullID.MatchString(a.Run.Commit) {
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

// fullID keeps a damaged file from giving git something else than an ID.
var fullID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

var objectID = regexp.MustCompile(`[0-9a-f]{7,}`)

// Failure gives err the form of AutoDone.Failure. Two errors that differ only in
// commits are the same.
func Failure(ctx context.Context, err error) string {
	kind := FailedOther
	var coded *cgerr.CodedError
	switch {
	case errors.As(err, &coded) && coded.Code == cgerr.ExitAssertFail: // also when the time is over: the push came first
		return string(FailedUnsure)
	case ctx.Err() != nil:
		return string(FailedTimeout)
	case !errors.As(err, &coded):
	case coded.Code == cgerr.ExitPushFail:
		return string(FailedBusy)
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

// unread returns err when git couldn't read the record. One that isn't valid is
// no error here: it has no entries, so none is known to be new.
func unread(err error) error {
	var git gitError
	if errors.As(err, &git) {
		return git
	}
	return nil
}

// NewRenames returns the renames that the record has at the commit to and not at
// from. The old name was an item at from, and the new one is an item at to while
// the old one isn't: a record can come from someone else, and must not lead to
// folders that nobody renamed. After an error it isn't known whether there are any.
func NewRenames(ctx context.Context, root, from, to string) ([]session.Rename, error) {
	if from == "" || to == "" || from == to {
		return nil, nil
	}
	t, err := ReadTree(ctx, root, to)
	if err != nil {
		return nil, err
	}
	now, err := t.Record(ctx)
	if err != nil || len(now.Entries) == 0 {
		return nil, unread(err)
	}
	before, err := ReadTree(ctx, root, from)
	if err != nil {
		return nil, err
	}
	had, err := before.Record(ctx)
	if err != nil {
		return nil, unread(err)
	}
	var out []session.Rename
	for _, r := range now.Entries {
		if k := kindOf(r); !slices.Contains(had.Entries, r) && before.has(k, r.Old) && t.has(k, r.New) && !t.has(k, r.Old) {
			out = append(out, r)
		}
	}
	return out, nil
}

// TidyMain does what Tidy does in the main checkout, right after a pull to the
// commit to that brought renames. An old folder with a README.md that git doesn't
// track is a new project and stays. Until late, it finds out whether there is
// anything to do; files move only until ctx ends.
func TidyMain(ctx, late context.Context, root, to string, renames []session.Rename) (d AutoDone) {
	if len(renames) == 0 {
		return d
	}
	dir, behind, err := mainCheckout(late, root, to)
	switch {
	case late.Err() != nil:
		d.Unfinished = slices.ContainsFunc(renames, func(r session.Rename) bool { return kindOf(r) == namecheck.Project })
	case err != nil:
		d.Stays = 1
	case dir != "" && !behind:
		t := tidy(ctx, dir, renames, true)
		d.Moved, d.Unignored = len(t.Moved), len(t.Unignored)
		d.Stays, d.Unfinished = CountStays(t.Stays)
	}
	return d
}
