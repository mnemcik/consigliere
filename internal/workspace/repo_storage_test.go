package workspace

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// .cg.json keeps repo and registry values as written, credentials included,
// through Detect and Save; marshalled any other way (--json output) they are
// hidden, and Save doesn't change the config it writes.
func TestSaveKeepsRepoValuesAndOutputHidesThem(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{
		Type: TypeConsigliere, Version: "1.4.0",
		Extensions: []ExtensionRef{{Name: "p", Repo: gitx.NewRepo("https://u:s3cr3t-ext@h/p.git")}},
		Registries: map[string]gitx.Repo{"priv": gitx.NewRepo("https://u:s3cr3t-reg@h/index.json")},
		Share: &ShareConfig{Audiences: map[string]ShareAudience{
			"team": {Repo: gitx.NewRepo("https://u:s3cr3t-share@h/s.git"), Projects: map[string]ShareProject{"p": {}}},
		}},
	}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ConfigFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"s3cr3t-ext", "s3cr3t-reg", "s3cr3t-share"} {
		if !strings.Contains(string(data), s) {
			t.Errorf(".cg.json lost %s:\n%s", s, data)
		}
	}
	got, err := Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Extensions[0].Repo.Raw() != "https://u:s3cr3t-ext@h/p.git" ||
		got.Registries["priv"].Raw() != "https://u:s3cr3t-reg@h/index.json" ||
		got.Share.Audiences["team"].Repo.Raw() != "https://u:s3cr3t-share@h/s.git" {
		t.Errorf("Detect read back %+v", got)
	}
	for _, c := range []*Config{cfg, got} {
		out, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "s3cr3t") {
			t.Errorf("marshalled config carries a credential: %s", out)
		}
	}
	// A second Save writes the same bytes.
	if err := got.Save(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, ConfigFile)); !bytes.Equal(again, data) {
		t.Errorf("round trip changed .cg.json:\n%s\nwant\n%s", again, data)
	}
}
