package extension

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// An extension of cg's own that was installed as x becomes cg-x (#440 C). The
// caller settles that before anything is checked, and EntryLedger then gives the
// old ledger the new name. What is left is the text in shared files, which stands
// between markers that hold the name: the markers change in place, so the
// update of the text finds its block as if it had always had the new name. The
// old hook files are dropped files like any other.
//
// Each step gives the same result when it runs again, so a rename that was cut
// off is finished by the next run.

// markedBlock is one block of an extension's text, under its old and its new
// markers.
type markedBlock struct {
	oldStart, oldEnd, newStart, newEnd string
	find                               func(content, marker string) int
}

// in reports whether content has the block under start and end.
func (b *markedBlock) in(content, start, end string) bool {
	si := b.find(content, start)
	return si >= 0 && b.find(content[si+len(start):], end) >= 0
}

// rename returns content with the markers changed, and nothing else.
func (b *markedBlock) rename(content string) string {
	var done strings.Builder
	for b.in(content, b.oldStart, b.oldEnd) {
		si := b.find(content, b.oldStart)
		rest := content[si+len(b.oldStart):]
		ei := b.find(rest, b.oldEnd)
		done.WriteString(content[:si] + b.newStart + rest[:ei] + b.newEnd)
		content = rest[ei+len(b.oldEnd):]
	}
	return done.String() + content
}

// markedFile is a file of the workspace with blocks of an extension.
type markedFile struct {
	rel     string
	content string
	blocks  []markedBlock
}

// renamedBlocks returns the files that hold text l records under the
// extension's old name, as they are now. It returns none when l isn't being
// renamed.
func renamedBlocks(root string, l *Ledger) ([]markedFile, error) {
	if l == nil || l.was == "" {
		return nil, nil
	}
	var files []markedFile
	add := func(rel string, b *markedBlock) error {
		if i := slices.IndexFunc(files, func(f markedFile) bool { return f.rel == rel }); i >= 0 {
			files[i].blocks = append(files[i].blocks, *b)
			return nil
		}
		content, ok, err := loadIndex(filepath.Join(root, filepath.FromSlash(rel)))
		if err == nil && ok {
			files = append(files, markedFile{rel: rel, content: content, blocks: []markedBlock{*b}})
		}
		return err
	}
	for _, id := range l.ClaudeMDSections {
		b := markedBlock{find: strings.Index}
		b.oldStart, b.oldEnd = sectionMarkers(l.was, id)
		b.newStart, b.newEnd = sectionMarkers(l.Name, id)
		if err := add(claudeMDName, &b); err != nil {
			return nil, err
		}
	}
	for _, id := range l.Gitignore {
		b := markedBlock{find: indexLine}
		b.oldStart, b.oldEnd = gitignoreMarkers(l.was, id)
		b.newStart, b.newEnd = gitignoreMarkers(l.Name, id)
		if err := add(gitignoreName, &b); err != nil {
			return nil, err
		}
	}
	for _, r := range l.IndexRows {
		rel, err := CleanSubdir(r.File)
		if err != nil || rel == "" || r.Marker != indexMarker(l.was) {
			continue // not a row cg would have written
		}
		b := markedBlock{find: indexLine}
		b.oldStart, b.oldEnd = indexMarkers(r.Marker)
		b.newStart, b.newEnd = indexMarkers(indexMarker(l.Name))
		if err := add(filepath.ToSlash(rel), &b); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// CheckRename refuses to rename the extension l records when one file has the
// text of one block under both names: cg can't tell which of them counts.
func CheckRename(root string, l *Ledger) error {
	files, err := renamedBlocks(root, l)
	if err != nil {
		return err
	}
	for _, f := range files {
		for i := range f.blocks {
			b := &f.blocks[i]
			if b.in(f.content, b.oldStart, b.oldEnd) && b.in(f.content, b.newStart, b.newEnd) {
				return fmt.Errorf("%s has both %q and %q: one text under two names; delete one of the two blocks, markers included, then run the command again",
					session.Neutralise(f.rel), b.oldStart, b.newStart)
			}
		}
	}
	return nil
}

// renameMarkers changes the markers of the text old records to the extension's
// new name, on disk and in old. Text that already has the new markers stays as
// it is.
func renameMarkers(root string, old *Ledger) error {
	files, err := renamedBlocks(root, old)
	if err != nil {
		return err
	}
	for _, f := range files {
		next := f.content
		for i := range f.blocks {
			next = f.blocks[i].rename(next)
		}
		if next == f.content {
			continue
		}
		if err := writeFile(root, f.rel, []byte(next), 0o644); err != nil {
			return err
		}
	}
	if old == nil || old.was == "" {
		return nil
	}
	for i := range old.IndexRows {
		if old.IndexRows[i].Marker == indexMarker(old.was) {
			old.IndexRows[i].Marker = indexMarker(old.Name)
		}
	}
	return nil
}

// RemoveLeftoverLedgers deletes the ledger that a rename cut off at its very end
// left behind: the one of x, when installed, the entries of .cg.json, has cg-x
// from a source that may use the name, and no x. Otherwise an extension x that
// someone installs later would take it for its own.
//
// Anything else at that place stays, and left says why: only a ledger of x that
// cg would read is one it may delete.
func RemoveLeftoverLedgers(root string, installed []workspace.ExtensionRef) (left []string, err error) {
	for i := range installed {
		x, ok := strings.CutPrefix(installed[i].Name, ReservedPrefix)
		if !ok || !ValidName(x) || Reserved(x) || !MayKeepReserved(installed[i].Repo) ||
			slices.ContainsFunc(installed, func(e workspace.ExtensionRef) bool { return e.Name == x }) {
			continue
		}
		old, err := (*Ledger)(nil), CheckLedger(root, x)
		if err == nil {
			old, err = EntryLedger(root, &workspace.ExtensionRef{Name: x})
		}
		if err != nil {
			left = append(left, fmt.Sprintf("%s stays: extension %q had its ledger there before it was renamed, but this isn't one cg can read (%s); delete it if you don't need it",
				ledgerFile(x), installed[i].Name, session.Neutralise(err.Error())))
			continue
		}
		if old == nil {
			continue
		}
		if err := RemoveLedger(root, x); err != nil {
			return left, fmt.Errorf("deleting the ledger that %q left under its old name: %w", installed[i].Name, err)
		}
	}
	return left, nil
}
