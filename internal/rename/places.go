package rename

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// place is a path the change gives a file for the first time, and the file's
// path before, "" when it is new. Both are from the top of the repository.
type place struct{ from, to string }

// maxInTheWay is how many files in the way an error lists.
const maxInTheWay = 20

// inTheWay fails when the main checkout, or one of the landing branch, has a
// file that git doesn't track where the change puts one. It is checked before
// landing because git replaces an ignored file without a word whenever such a
// checkout is brought up to date, also much later and by another command.
func (c *Change) inTheWay(ctx context.Context, root, landingBranch string) error {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil {
		return err
	}
	for i := range list {
		w := &list[i]
		if w.Bare || w.Misread || w.Prunable || i > 0 && w.Branch != landingBranch {
			continue
		}
		var found []string
		for _, p := range c.places {
			if e := occupant(w.Path, p); e != "" {
				found = append(found, e)
			}
		}
		if len(found) == 0 {
			continue
		}
		out, err := gitx.RunCleanRaw(ctx, w.Path, "ls-files", "-z")
		if err != nil {
			return fmt.Errorf("git can't list the files it tracks in %s, so nothing was changed", session.QuotePath(w.Path))
		}
		tracked := map[string]bool{}
		for _, p := range strings.Split(string(out), "\x00") {
			tracked[p] = true
		}
		var b strings.Builder
		n := 0
		seen := map[string]bool{}
		for _, p := range found {
			if tracked[p] || seen[p] {
				continue
			}
			seen[p] = true
			n++
			if n <= maxInTheWay {
				b.WriteString("\n  " + session.QuotePath(p))
			}
		}
		if n == 0 {
			continue
		}
		if n > maxInTheWay {
			fmt.Fprintf(&b, "\n  and %d more", n-maxInTheWay)
		}
		return cgerr.New(cgerr.ExitLandingBlocked, "files that git doesn't track are where the rename puts its own, so nothing was changed. "+
			"Move them away, or choose another name with --name, and run the command again. "+DataNotice+"\n  in %s:%s", session.QuotePath(w.Path), b.String())
	}
	return nil
}

// occupant returns what is on disk at p.to in the checkout at dir, or in place
// of a folder on its way, and "" when nothing is or it is p's own file under
// another spelling. No link is followed.
func occupant(dir string, p place) string {
	at := func(rel string) (os.FileInfo, error) { return os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))) }
	for i := range len(p.to) {
		if p.to[i] != '/' {
			continue
		}
		info, err := at(p.to[:i])
		if err != nil {
			return "" // not there
		}
		if !info.IsDir() {
			return p.to[:i]
		}
	}
	info, err := at(p.to)
	if err != nil {
		return ""
	}
	if p.from != "" {
		if own, err := at(p.from); err == nil && os.SameFile(own, info) {
			return ""
		}
	}
	return p.to
}
