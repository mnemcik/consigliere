package gitx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
)

// A Repo prints, formats and marshals with its credentials hidden, and gives
// its raw value only through Raw and ForStorage.
func TestRepoNeverPrintsCredentials(t *testing.T) {
	for _, raw := range []string{
		"https://user:s3cr3t@example.com/r.git",
		"x::user:s3cr3t@host/r",
		"https:///user:s3cr3t@host/r",
	} {
		r := NewRepo(raw)
		type holder struct {
			Repo Repo `json:"repo"`
			Ptr  *Repo
		}
		h := holder{Repo: r, Ptr: &r}
		js, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		for _, out := range []string{
			r.String(), fmt.Sprint(r, "|", &r), fmt.Sprintf("%s|%v|%+v|%q|%x|%X|%#v|%10s|%-10v", r, r, r, r, r, r, r, r, r),
			fmt.Sprintf("%v %+v %#v", h, h, h), fmt.Sprintln(r, &r), fmt.Errorf("fetching %v: %w", r, errors.New("x")).Error(),
			string(js),
		} {
			if strings.Contains(out, "s3cr3t") || strings.Contains(out, fmt.Sprintf("%x", "s3cr3t")) {
				t.Errorf("%q printed as %q", raw, out)
			}
		}
		if r.Raw() != raw {
			t.Errorf("Raw() = %q, want %q", r.Raw(), raw)
		}
		stored, err := json.Marshal(r.ForStorage())
		if err != nil || string(stored) != fmt.Sprintf("%q", raw) {
			t.Errorf("ForStorage marshals %s (%v), want the raw value", stored, err)
		}
		// ForStorage doesn't change r itself.
		if again, _ := json.Marshal(r); strings.Contains(string(again), "s3cr3t") {
			t.Errorf("%q marshals raw after ForStorage", raw)
		}
	}
}

func TestRepoUnmarshalKeepsRaw(t *testing.T) {
	var v struct {
		Repo Repo `json:"repo"`
	}
	if err := json.Unmarshal([]byte(`{"repo":"https://u:s3cr3t@h/r"}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.Repo.Raw() != "https://u:s3cr3t@h/r" || v.Repo.String() != "https://***@h/r" {
		t.Errorf("got raw %q, string %q", v.Repo.Raw(), v.Repo.String())
	}
	if NewRepo("").IsZero() != true || v.Repo.IsZero() {
		t.Error("IsZero")
	}
}

// git and HTTP errors quote the value as given; RedactErr hides it and keeps
// the error chain.
func TestRepoRedactErr(t *testing.T) {
	r := NewRepo("x::user:s3cr3t@host/r")
	base := fmt.Errorf("git clone --quiet -- x::user:s3cr3t@host/r /tmp/d: %w; also https://a:s3cr3t@b/c", fs.ErrNotExist)
	err := r.RedactErr(base)
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("RedactErr = %q", err)
	}
	if !strings.Contains(err.Error(), "x::***") || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("RedactErr = %q, Is(ErrNotExist) = %v", err, errors.Is(err, fs.ErrNotExist))
	}
	if r.RedactErr(nil) != nil {
		t.Error("RedactErr(nil) != nil")
	}
	// A value with surrounding whitespace that git saw trimmed.
	if got := NewRepo(" https://u:s3cr3t@h/r ").RedactIn("fatal: https://u:s3cr3t@h/r"); strings.Contains(got, "s3cr3t") {
		t.Errorf("RedactIn = %q", got)
	}
}

// A remote helper quotes its address without the transport.
func TestRepoRedactInHelperAddress(t *testing.T) {
	err := NewRepo("foo::user:s3cr3t@host/r").RedactErr(errors.New("helper: cannot reach user:s3cr3t@host/r"))
	if strings.Contains(err.Error(), "s3cr3t") {
		t.Errorf("RedactErr = %q", err)
	}
}

// Where fmt can't call Format (an unexported field, a bad verb), it prints an
// address, never the value.
func TestRepoHiddenWhereFmtCantFormat(t *testing.T) {
	r := NewRepo("https://u:s3cr3t@h/r")
	type inner struct{ r Repo }
	for _, out := range []string{
		fmt.Sprintf("%v", inner{r}), fmt.Sprintf("%+v", inner{r}), fmt.Sprintf("%#v", inner{r}),
		fmt.Sprintf("%p", r), fmt.Sprintf("%d", r), fmt.Sprintf("%v", []any{inner{r}}),
		fmt.Sprintf("%v", &inner{r}),
	} {
		if strings.Contains(out, "s3cr3t") {
			t.Errorf("printed as %q", out)
		}
	}
	// Every verb on an unexported field, including the ones fmt treats as bad
	// for a struct: there fmt prints the field's value by reflection.
	for _, verb := range "svqxXdtpbcoeEfgGU" {
		format := "%" + string(verb)
		for _, v := range []any{inner{r}, inner{r.ForStorage()}, &inner{r}} {
			if out := fmt.Sprintf(format, v); strings.Contains(out, "s3cr3t") {
				t.Errorf("%s printed as %q", format, out)
			}
		}
	}
	type holder struct{ Repos []Repo }
	if !reflect.DeepEqual(holder{[]Repo{NewRepo("a")}}, holder{[]Repo{NewRepo("a")}}) ||
		reflect.DeepEqual(NewRepo("a"), NewRepo("b")) {
		t.Error("reflect.DeepEqual doesn't compare Repo values")
	}
	var zero Repo
	if zero.Raw() != "" || !zero.IsZero() || zero.String() != "" {
		t.Error("zero Repo")
	}
	if js, _ := json.Marshal(zero); string(js) != `""` {
		t.Errorf("zero Repo marshals %s", js)
	}
}

// A short helper address is hidden where it stands alone, not inside words.
func TestRepoRedactInShortHelperAddress(t *testing.T) {
	r := NewRepo("x::h")
	for in, want := range map[string]string{
		"fatal: cannot reach h": "fatal: cannot reach ***",
		"fatal: 'h' not found":  "fatal: '***' not found",
		"fatal: where is h?":    "fatal: where is ***?",
		"h: the hosts":          "***: the hosts",
		"fatal: ahh hh h":       "fatal: ahh hh ***",
	} {
		if got := r.RedactIn(in); got != want {
			t.Errorf("RedactIn(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NewRepo("foo::user:s3cr3t@host/r").RedactIn("x user:s3cr3t@host/r y"); strings.Contains(got, "s3cr3t") {
		t.Errorf("RedactIn = %q", got)
	}
}

func TestReplaceStandalone(t *testing.T) {
	for _, c := range []struct{ s, w, want string }{
		{"ahh", "h", "ahh"},
		{"xaaa", "aa", "xaaa"},
		{"xéé", "é", "xéé"},
		{"hhh", "hh", "hhh"},
		{"éhé h", "h", "éhé ***"},
		{"x.a.y", ".a.", "x***y"},
		{"h h-h", "h", "*** ***-***"},
		{"", "h", ""},
	} {
		if got := replaceStandalone(c.s, c.w, "***"); got != c.want {
			t.Errorf("replaceStandalone(%q, %q) = %q, want %q", c.s, c.w, got, c.want)
		}
	}
}

// A longer helper address is hidden wherever it occurs, glued to other text
// included.
func TestRepoRedactInLongHelperAddressAnywhere(t *testing.T) {
	r := NewRepo("x::tok123secret")
	for _, in := range []string{
		"errtok123secret", "\x1b[1mtok123secret\x1b[0m", "%20tok123secret", "tok123secrettok123secret", "étok123secret",
	} {
		if got := r.RedactIn(in); strings.Contains(got, "tok123secret") {
			t.Errorf("RedactIn(%q) = %q", in, got)
		}
	}
}

// A short address with userinfo is hidden wherever it occurs, glued to a
// colour code, a %-escape or a word included.
func TestRepoRedactInShortAddressWithUserinfo(t *testing.T) {
	r := NewRepo("x::u:p@h")
	for _, in := range []string{
		"\x1b[31mu:p@h\x1b[0m", "%20u:p@h", "fatalu:p@hx", "cannot reach u:p@h",
	} {
		if got := r.RedactIn(in); strings.Contains(got, "u:p@h") {
			t.Errorf("RedactIn(%q) = %q", in, got)
		}
	}
}
