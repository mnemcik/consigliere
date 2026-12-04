package shellx

import (
	"slices"
	"testing"
)

func TestWords(t *testing.T) {
	got := Words("a 'b c' \"d\"e  f\ng my\\ dir C:\\x")
	if want := []string{"a", "b c", "de", "f", "g", "my dir", `C:\x`}; !slices.Equal(got, want) {
		t.Errorf("Words = %q, want %q", got, want)
	}
}

func TestWordsMask(t *testing.T) {
	words, masks := WordsMask(`a "b>c" x'y' '' d>e 2>"e.log" "2">x u\>v w\\>z R\&D "a\"b\\" x\}`)
	want := []string{"a", "b>c", "xy", "", "d>e", "2>e.log", "2>x", "u>v", `w\\>z`, "R&D", `a"b\`, "x}"}
	wantMask := []string{".", "qqq", ".q", "", "...", "..qqqqq", "q..", ".q.", ".....", ".q.", "qqqq", ".q"}
	if !slices.Equal(words, want) || len(masks) != len(wantMask) {
		t.Fatalf("words = %q (%d masks), want %q (%d masks)", words, len(masks), want, len(wantMask))
	}
	for k, m := range masks {
		got := ""
		for _, q := range m {
			got += map[bool]string{true: "q", false: "."}[q]
		}
		if k < len(wantMask) && got != wantMask[k] {
			t.Errorf("mask of %q = %s, want %s", words[k], got, wantMask[k])
		}
	}
}

func TestJoinContinuations(t *testing.T) {
	if got := JoinContinuations("cg worktree land \\\n  --strategy x \\\r\n y\nz"); got != "cg worktree land    --strategy x   y\nz" {
		t.Errorf("JoinContinuations = %q", got)
	}
}
