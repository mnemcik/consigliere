package worktree

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// TestLandRenameRandom makes a history without renames, and the same one with
// renames at random places on the landing branch: each commit then has the new
// names of the renames it knows of. The branch with the renames must land without
// a conflict where the other one does, and give the same files under the new names.
//
// CG_REDO_SEEDS=<from>-<to> runs other histories than the usual few.
func TestLandRenameRandom(t *testing.T) {
	t.Parallel()
	from, to := uint64(1), uint64(8)
	if v := os.Getenv("CG_REDO_SEEDS"); v != "" {
		if _, err := fmt.Sscanf(v, "%d-%d", &from, &to); err != nil {
			t.Fatal(err)
		}
	}
	for seed := from; seed <= to; seed++ {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			(&renameHistory{renamed: newRenamed(t, workspace.StrategyLocal), rnd: rand.New(rand.NewPCG(seed, 0))}).run() //nolint:gosec // a test's
		})
	}
}

type renameHistory struct {
	*renamed
	rnd   *rand.Rand
	steps []string
}

var randomRenames = []session.Rename{oldProject, oldArea, {Kind: session.RenameProject, Old: "Second_P", New: "second-p"}}

func (h *renameHistory) run() {
	h.commit(h.root, "more", map[string]string{"projects/Second_P/README.md": "# S\n\n[a](../../areas/Home%20Lab.md)\nx\ny\nz\n"})
	h.git(h.wt, "merge", "--quiet", "--ff-only", "main")

	known := map[string]int{h.git(h.root, "rev-parse", "main"): 0} // how many of the renames a commit has
	names := slices.Clone(randomRenames)
	h.rnd.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	done, onBranch := 0, 0
	for n := range 14 {
		msg := fmt.Sprintf("step %d", n)
		switch k := h.rnd.IntN(10); {
		case k < 3:
			h.step("main: " + h.edit(h.root, msg))
			known[h.git(h.root, "rev-parse", "HEAD")] = done
		case k < 6:
			h.step("branch: " + h.edit(h.wt, msg))
			known[h.git(h.wt, "rev-parse", "HEAD")] = onBranch
		case k == 6:
			if _, err := gitx.Run(h.ctx, h.wt, "merge", "--quiet", "--no-edit", "main"); err != nil {
				h.git(h.wt, "merge", "--abort")
				continue
			}
			onBranch = done
			known[h.git(h.wt, "rev-parse", "HEAD")] = onBranch
			h.step("merge")
		case k == 7:
			// Between two renames it would show both names, and isn't recognised.
			if done != 0 && done != len(names) {
				continue
			}
			if _, err := gitx.Run(h.ctx, h.root, "cherry-pick", "session/s"); err != nil {
				_, _ = gitx.Run(h.ctx, h.root, "cherry-pick", "--abort")
				h.git(h.root, "reset", "--quiet", "--hard")
				continue
			}
			known[h.git(h.root, "rev-parse", "HEAD")] = done
			h.step("pick")
		case k == 8:
			if h.git(h.wt, "rev-list", "--count", "--no-merges", "main..session/s") == "0" || strings.Contains(h.git(h.wt, "log", "-1", "--format=%P"), " ") {
				continue
			}
			h.git(h.wt, "revert", "--no-edit", "HEAD")
			known[h.git(h.wt, "rev-parse", "HEAD")] = onBranch
			h.step("revert")
		case done < len(names):
			done++
			// The rename is in the same commit as another change, as after a squash merge.
			h.commit(h.root, msg, map[string]string{"notes/log.md": h.read(h.root, "notes/log.md") + "line\n"})
			known[h.git(h.root, "rev-parse", "HEAD")] = done
			h.step("rename " + names[done-1].Old)
		}
	}
	main, branch := h.transform(names, known)
	h.git(h.root, "update-ref", "refs/heads/main2", main)
	other := h.root + "--r"
	h.git(h.root, "worktree", "add", "--quiet", "-b", "session/r", other, branch)

	plain := h.land1(h.wt, "main", nil)
	redone := h.land1(other, "main2", &NamesOptions{Root: other})
	if redone != nil {
		var coded *cgerr.CodedError
		if plain == nil || !errors.As(redone, &coded) || coded.ExitCode() != cgerr.ExitConflict {
			h.fail("with the renames: %v\nwithout: %v", redone, plain)
		}
		h.git(other, "rebase", "--abort")
		if h.git(other, "rev-parse", "HEAD") != branch {
			h.fail("the abort didn't bring the branch back")
		}
		return
	}
	if plain != nil {
		return // the renames can only take a conflict away when a commit is left out
	}
	want := h.stepped(h.git(h.root, "rev-parse", "main"), names[:done])
	if got := h.git(h.root, "rev-parse", "main2^{tree}"); got != want {
		h.fail("the landed files differ:\n%s", h.git(h.root, "diff", want, got))
	}
}

func (h *renameHistory) step(s string) { h.steps = append(h.steps, s) }

func (h *renameHistory) fail(format string, a ...any) {
	h.t.Helper()
	h.t.Fatalf(format+"\nhistory:\n  %s\n%s", append(a, strings.Join(h.steps, "\n  "), h.log.String())...)
}

func (h *renameHistory) land1(dir, landing string, names *NamesOptions) error {
	opt := localLandOpts(dir)
	opt.LandingBranch, opt.Names = landing, names
	_, err := Land(h.ctx, opt, &h.log)
	return err
}

// edit makes a random change in the checkout and commits it.
func (h *renameHistory) edit(dir, msg string) string {
	list := strings.Split(h.git(dir, "-c", "core.quotePath=false", "ls-files", "projects", "areas", "notes"), "\n")
	p := list[h.rnd.IntN(len(list))]
	lines := strings.SplitAfter(h.read(dir, p), "\n")
	first := 0
	if lines[0] == "---\n" {
		first = 3 // a line that isn't YAML there would leave areas: unread, with its old name
	}
	i := first + h.rnd.IntN(len(lines)-first)
	uses := []string{"see projects/Old One/plan.md\n", "[l](/projects/Second_P/README.md)\n", "[[areas/Home Lab]]\n", "text " + msg + "\n"}
	what := ""
	switch h.rnd.IntN(5) {
	case 0:
		folders := []string{"projects/Old One", "projects/Second_P", "projects/other", "notes"}
		p = folders[h.rnd.IntN(len(folders))] + "/" + strings.ReplaceAll(msg, " ", "") + ".md"
		h.commit(dir, msg, map[string]string{p: uses[h.rnd.IntN(len(uses))]})
		what = "adds "
	case 1:
		if len(list) > 6 && !strings.Contains(p, "README") && !strings.HasPrefix(p, "areas/") {
			h.commit(dir, msg, map[string]string{p: "-"})
			what = "deletes "
			break
		}
		fallthrough
	default:
		if h.rnd.IntN(2) == 0 && lines[i] != "" {
			lines[i] = strings.TrimSuffix(lines[i], "\n") + " " + strings.ReplaceAll(msg, " ", "") + "\n"
		} else {
			lines[i] = uses[h.rnd.IntN(len(uses))] + lines[i]
		}
		h.commit(dir, msg, map[string]string{p: strings.Join(lines, "")})
		what = "changes "
	}
	return what + p
}

// stepped is the tree of commit with the renames made.
func (h *renameHistory) stepped(commit string, names []session.Rename) string {
	if len(names) == 0 {
		return h.git(h.root, "rev-parse", commit+"^{tree}")
	}
	tree, err := rename.ReadTree(h.ctx, h.root, commit)
	if err != nil {
		h.t.Fatal(err)
	}
	var record session.Renames
	for _, one := range names {
		record.Add(one)
	}
	data, err := record.Marshal()
	if err != nil {
		h.t.Fatal(err)
	}
	c, err := rename.Step(h.ctx, tree, names, rename.Options{Indexes: namecheck.IndexPaths(nil), Record: data})
	if err != nil {
		h.t.Fatal(err)
	}
	return c.ID
}

// transform copies the history with the renames, and returns the last commits of
// the landing branch and of the branch.
func (h *renameHistory) transform(names []session.Rename, known map[string]int) (main, branch string) {
	copies := map[string]string{}
	index := filepath.Join(h.t.TempDir(), "message")
	for _, id := range strings.Fields(h.git(h.root, "rev-list", "--topo-order", "--reverse", "main", "session/s")) {
		args := []string{"commit-tree", "-F", index}
		for _, p := range strings.Fields(h.git(h.root, "log", "-1", "--format=%P", id)) {
			args = append(args, "-p", copies[p])
		}
		if err := os.WriteFile(index, []byte(h.git(h.root, "log", "-1", "--format=%B", id)), 0o600); err != nil {
			h.t.Fatal(err)
		}
		copies[id] = h.git(h.root, append(args, h.stepped(id, names[:known[id]]))...)
	}
	return copies[h.git(h.root, "rev-parse", "main")], copies[h.git(h.root, "rev-parse", "session/s")]
}
