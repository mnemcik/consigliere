package known

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// lookups are the functions of this package and of workspace.go that may look up a
// path in a way that follows a link. Before you add one, let it ask nofollow.Leads
// first, or say in specs/gh-586-link-targets why it needn't.
var lookups = []string{
	// They ask first.
	"known.LookAt", "known.Checkout.In", "known.isGitDir", "known.readPointer", "workspace.readConfig", "workspace.markers",
	// They get a path that was asked about, or the folder that the caller is in.
	"known.PlaceOf", "known.sameFolder", "known.SamePath", "known.Place.Same", "known.resolve", "known.readSmall", "known.openFollowNoBlock",
	// The entries in the user's config folder.
	"known.Is",
	// It writes a config that was read before.
	"workspace.Config.Save",
	// Its callers at session start ask nofollow.Leads first; cg sync follows links.
	"workspace.ReadManaged",
}

// watched are the calls that follow a link, and what wraps them here.
var watched = []string{
	"os.Stat", "os.Open", "os.OpenFile", "os.ReadFile", "os.ReadDir", "filepath.EvalSymlinks",
	"openFollowNoBlock", "evalSymlinks", "resolve", "readSmall", "SamePath", "sameFolder",
}

// resolvers are the functions that may resolve links themselves. All others use
// resolve, which looks at the result too.
var resolvers = []string{
	"known.resolve",
	"known.PlaceOf",         // the folder that the caller is in
	"known.SamePath",        // it only compares the results
	"workspace.Config.Save", // it writes a config that was read before
}

// resolving are the calls that resolve links.
var resolving = []string{"filepath.EvalSymlinks", "evalSymlinks"}

// callers returns the functions in the Go source src that use one of calls.
func callers(t *testing.T, name string, src any, calls []string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, d := range f.Decls {
		in := "" // outside a function
		var node ast.Node = d
		if fn, ok := d.(*ast.FuncDecl); ok {
			in = fn.Name.Name
			if fn.Recv != nil {
				typ := fn.Recv.List[0].Type
				if p, ok := typ.(*ast.StarExpr); ok {
					typ = p.X
				}
				in = typ.(*ast.Ident).Name + "." + in
			}
			if fn.Body == nil {
				continue
			}
			node = fn.Body
		}
		ast.Inspect(node, func(n ast.Node) bool {
			use := ""
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if x, ok := n.X.(*ast.Ident); ok {
					use = x.Name + "." + n.Sel.Name
				}
			case *ast.ValueSpec: // evalSymlinks itself
				return n.Names[0].Name != "evalSymlinks"
			case *ast.Ident:
				use = n.Name
			}
			if slices.Contains(calls, use) {
				found[f.Name.Name+"."+in] = true
			}
			return true
		})
	}
	return slices.Sorted(maps.Keys(found))
}

// A9: a new place that follows a link is noticed.
func TestLookupsAreListed(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, file := range append(files, filepath.Join("..", "workspace", "workspace.go")) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file) //nolint:gosec // this repository's own source
		if err != nil {
			t.Fatal(err)
		}
		for _, fn := range callers(t, file, src, resolving) {
			if !slices.Contains(resolvers, fn) {
				t.Errorf("%s: %q resolves links without resolve", file, fn)
			}
		}
		for _, fn := range callers(t, file, src, watched) {
			seen[fn] = true
			if !slices.Contains(lookups, fn) {
				t.Errorf("%s: %q looks up a path and isn't in the list", file, fn)
			}
		}
	}
	for _, fn := range lookups {
		if !seen[fn] {
			t.Errorf("%s is in the list and looks up nothing", fn)
		}
	}
	for _, call := range watched {
		if got := callers(t, "new.go", "package p\nfunc (c *T) added() { _ = "+call+"(p) }", watched); !slices.Equal(got, []string{"p.T.added"}) {
			t.Errorf("a new caller of %s isn't noticed: %v", call, got)
		}
	}
}
