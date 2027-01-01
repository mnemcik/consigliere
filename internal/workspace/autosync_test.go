package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutoSync(t *testing.T) {
	if !(*Config)(nil).AutoSync() {
		t.Error("off without a config")
	}
	for block, want := range map[string]bool{
		``:                                   true,
		`,"sync":{}`:                         true,
		`,"sync":{"auto":true}`:              true,
		`,"sync":{"auto":null}`:              false,
		`,"sync":{"auto":false}`:             false,
		`,"sync":{"auto":"false"}`:           false,
		`,"sync":"off"`:                      false,
		`,"sync":{"auto":false,"later":[1]}`: false,
	} {
		dir := t.TempDir()
		at := filepath.Join(dir, ConfigFile)
		if err := os.WriteFile(at, []byte(`{"type":"consigliere","version":"1.0.0"`+block+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := Detect(dir)
		if err != nil || cfg == nil {
			t.Fatalf("%s: %v", block, err)
		}
		if got := cfg.AutoSync(); got != want {
			t.Errorf("%s: %v", block, got)
		}
		// Kept as it is when cg writes the file.
		if err := cfg.Save(dir); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(at)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(strings.Fields(string(data)), ""); !strings.Contains(got, strings.TrimPrefix(block, ",")) {
			t.Errorf("%s: saved as %s", block, got)
		}
	}
}
