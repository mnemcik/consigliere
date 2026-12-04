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

func TestWordsOps(t *testing.T) {
	words, ops := WordsOps(`a "b>c" '' d>e 2>"e.log" "x">y "p>q"r>s u\>v a>b>c`)
	if want := []string{"a", "b>c", "", "d>e", "2>e.log", "x>y", "p>qr>s", "u>v", "a>b>c"}; !slices.Equal(words, want) {
		t.Errorf("words = %q, want %q", words, want)
	}
	if want := []int{-1, -1, -1, 1, 1, 1, 4, -1, 1}; !slices.Equal(ops, want) {
		t.Errorf("ops = %v, want %v", ops, want)
	}
}

func TestJoinContinuations(t *testing.T) {
	if got := JoinContinuations("cg worktree land \\\n  --strategy x \\\r\n y\nz"); got != "cg worktree land    --strategy x   y\nz" {
		t.Errorf("JoinContinuations = %q", got)
	}
}
