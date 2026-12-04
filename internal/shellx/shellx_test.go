package shellx

import (
	"regexp"
	"slices"
	"testing"
)

func TestMaskQuoted(t *testing.T) {
	cases := map[string]string{
		`git commit -m "a; b"`: `git commit -m "____"`,
		`echo 'x && y' z`:      `echo '______' z`,
		`echo "a \" b" c`:      `echo "______" c`,
		`echo it\'s; ls`:       `echo it\'s; ls`,
		`echo "open`:           `echo "____`,
		`echo 'a\' b`:          `echo '__' b`,
		`plain && words`:       `plain && words`,
	}
	for in, want := range cases {
		if got := MaskQuoted(in); got != want {
			t.Errorf("MaskQuoted(%q) = %q, want %q", in, got, want)
		}
		if len(MaskQuoted(in)) != len(in) {
			t.Errorf("MaskQuoted(%q) changed the length", in)
		}
	}
}

func TestSplit(t *testing.T) {
	sep := regexp.MustCompile(`\s*(&&|;)\s*`)
	got := Split(`git commit -m "a; b" && git push; ls`, sep)
	want := []string{`git commit -m "a; b"`, "git push", "ls"}
	if !slices.Equal(got, want) {
		t.Errorf("Split = %q, want %q", got, want)
	}
}
