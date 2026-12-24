package session

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

func TestValidNameAndProblems(t *testing.T) {
	for s, want := range map[string][]string{
		"platform": nil, "a": nil, "0": nil, "a.b_c-d": nil, "console": nil, "x-": nil,
		strings.Repeat("a", 64): nil,
		"":                      {"empty"},
		"Ops":                   {"character"},
		"My Project":            {"character"},
		"a/b":                   {"character"},
		"é":                     {"character"},
		"a\n":                   {"character"},
		"a\xff":                 {"character"},
		"_x":                    {"start"},
		".x":                    {"start"},
		"-x":                    {"start"},
		" x":                    {"character", "start"},
		"x.":                    {"ends"},
		"..":                    {"start", "ends"},
		strings.Repeat("a", 65): {"64"},
		"con":                   {"device"},
		"nul.txt":               {"device"},
		"COM1":                  {"character", "device"},
	} {
		got := NameProblems(s)
		if ValidName(s) != (len(got) == 0) || ValidName(s) != (want == nil) {
			t.Errorf("%q: ValidName %v, problems %q", s, ValidName(s), got)
		}
		if len(got) != len(want) {
			t.Errorf("%q: problems %q, want %q", s, got, want)
			continue
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Errorf("%q: problem %q, want %q", s, got[i], want[i])
			}
		}
	}
}

// Every string of up to two characters, and each in a longer one: the
// problems are empty exactly when the name is valid.
func TestNameProblemsMatchValidName(t *testing.T) {
	for a := rune(0); a < 0x180; a++ {
		for b := rune(0); b < 0x180; b++ {
			for _, s := range []string{string(a), string([]rune{a, b}), string([]rune{a, 'x', b})} {
				if ValidName(s) != (len(NameProblems(s)) == 0) {
					t.Fatalf("%q: ValidName %v, problems %q", s, ValidName(s), NameProblems(s))
				}
			}
		}
	}
}

func TestClaimWarnings(t *testing.T) {
	if got := ClaimWarnings(Claim{Project: "api", Area: "platform, billing"}, lookUp("")); len(got) != 0 {
		t.Errorf("names warned about: %q", got)
	}
	got := ClaimWarnings(Claim{Project: "My\x1b Project", Area: "Ops, ok,Ops,,"}, lookUp(""))
	if len(got) != 3 {
		t.Fatalf("warnings = %q", got)
	}
	for i, want := range [][]string{
		{`--project "My? Project"`, "character", "next major version", "cg migrate names", RenameDocs},
		{`--area "Ops"`, "cg migrate names", RenameDocs},
		{"empty element", "next major version"},
	} {
		for _, w := range want {
			if !strings.Contains(got[i], w) {
				t.Errorf("warning %q lacks %q", got[i], w)
			}
		}
	}
	if strings.Contains(got[2], "migrate") {
		t.Errorf("empty element points at a rename: %q", got[2])
	}
}

func TestQuote(t *testing.T) {
	for in, want := range map[string]string{
		"My Project": `"My Project"`,
		`a": b\`:     `"a\": b\\"`,
		"e\x1b\n":    `"e??"`,
	} {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"/a/b-1/c_d.md": "/a/b-1/c_d.md",
		"notes/Café.md": "notes/Café.md",
		"a b/c.md":      `"a b/c.md"`,
		`a": b`:         `"a\": b"`,
		"a\x1b":         `"a?"`,
		"a\u3164":       `"a?"`, // a letter to Unicode, but invisible
		"":              `""`,
	} {
		if got := QuotePath(in); got != want {
			t.Errorf("QuotePath(%q) = %s, want %s", in, got, want)
		}
	}
	if p := filepath.Join("a", "b"); QuotePath(p) != p {
		t.Errorf("QuotePath(%q) = %s", p, QuotePath(p))
	}
}

// A git that doesn't answer in time leaves the caller's own checkout and an
// error.
func TestCheckoutsWithinTimeout(t *testing.T) {
	ws := t.TempDir()
	if _, err := gitx.Run(context.Background(), ws, "init", "--quiet"); err != nil {
		t.Skipf("git: %v", err)
	}
	if got, err := CheckoutsWithin(context.Background(), ws, time.Minute); err != nil || len(got) != 1 {
		t.Fatalf("with time enough: checkouts %+v, err %v", got, err)
	}
	got, err := CheckoutsWithin(context.Background(), ws, time.Nanosecond)
	if err == nil || len(got) != 1 || got[0].Dir != ws || !got[0].Own {
		t.Errorf("checkouts %+v, err %v", got, err)
	}
}
