package detach

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	roleEnv = "CG_TEST_DETACH_ROLE"
	fileEnv = "CG_TEST_DETACH_FILE"
)

// The test binary is the program that Start runs again.
func TestMain(m *testing.M) {
	switch os.Getenv(roleEnv) {
	case "starter":
		if _, err := Start("", []string{roleEnv + "=child"}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "child":
		for range 600 { // until the test has seen the starter end
			if _, err := os.Stat(os.Getenv(fileEnv) + ".go"); err == nil { //nolint:gosec // the test says where
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		dir, _ := os.Getwd()
		tmp := os.Getenv(fileEnv) + ".tmp"
		if os.WriteFile(tmp, []byte(dir), 0o600) == nil { //nolint:gosec // the test says where
			_ = os.Rename(tmp, os.Getenv(fileEnv)) //nolint:gosec // as above
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// The started process goes on after the one that started it has ended, in the
// folder it was given.
func TestStartOutlivesTheStarter(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(t.TempDir(), "done")
	done, err := Start(dir, []string{roleEnv + "=starter", fileEnv + "=" + file})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if _, err := os.Stat(file); err == nil {
		t.Error("the starter waited for what it started")
	}
	if err := os.WriteFile(file+".go", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if got, err := os.ReadFile(file); err == nil {
			a, aerr := os.Stat(string(got)) //nolint:gosec // written by this test
			b, berr := os.Stat(dir)
			if aerr != nil || berr != nil || !os.SameFile(a, b) {
				t.Errorf("it ran in %q, want %q", got, dir)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the started process didn't finish")
		}
	}
}
