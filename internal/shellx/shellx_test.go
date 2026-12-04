package shellx

import (
	"slices"
	"testing"
)

func TestWords(t *testing.T) {
	got := Words(`a 'b c' "d"e  f`)
	if want := []string{"a", "b c", "de", "f"}; !slices.Equal(got, want) {
		t.Errorf("Words = %q, want %q", got, want)
	}
}
