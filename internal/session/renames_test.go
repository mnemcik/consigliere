package session

import (
	"strings"
	"testing"
)

// A24: the same renames give the same bytes, whatever their order.
func TestRenamesMarshal(t *testing.T) {
	const want = "{\n  \"renames\": [\n" +
		"    {\"kind\":\"project\",\"old\":\"A <b> & c\",\"new\":\"a\"},\n" +
		"    {\"kind\":\"project\",\"old\":\"B\",\"new\":\"b\"},\n" +
		"    {\"kind\":\"project\",\"oldHex\":\"ff\",\"new\":\"x\"},\n" +
		"    {\"kind\":\"area\",\"old\":\"A\",\"new\":\"a\"},\n" +
		"    {\"kind\":\"later\",\"x\":1}\n  ]\n}\n"
	r, err := ParseRenames([]byte(`{"renames":[{"kind":"area","old":"A","new":"a"},{ "kind":"later", "x":1 },{"kind":"project","oldHex":"ff","new":"x"},` +
		`{"kind":"project","old":"B","new":"b"},{"kind":"project","old":"B","new":"second"},{"new":"a","old":"A <b> & c","kind":"project"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := r.Marshal()
		if err != nil || string(got) != want {
			t.Fatalf("%v\n%s", err, got)
		}
		if r, err = ParseRenames(got); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenamesLimits(t *testing.T) {
	var r Renames
	for range MaxRenames + 1 {
		r.Entries = append(r.Entries, Rename{Kind: RenameArea, Old: "A", New: "a"})
	}
	if _, err := r.Marshal(); err == nil {
		t.Error("too many entries were written")
	}
	r = Renames{Entries: []Rename{{Kind: RenameArea, Old: strings.Repeat("A", MaxRenamesBytes), New: "a"}}}
	if _, err := r.Marshal(); err == nil {
		t.Error("too large a record was written")
	}
	for _, bad := range []string{`{"kind":"area","old":"A","oldHex":"ff","new":"a"}`, `{"kind":"area","oldHex":"41","new":"a"}`, `{"kind":"area","oldHex":"zz","new":"a"}`} {
		if got, err := ParseRenames([]byte(`{"renames":[` + bad + `]}`)); err != nil || len(got.Entries) != 0 || len(got.Ignored) != 1 {
			t.Errorf("%s: %+v, %v", bad, got, err)
		}
	}
}
