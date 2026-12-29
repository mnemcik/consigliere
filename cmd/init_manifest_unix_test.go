//go:build !windows

package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/mnemcik/consigliere/internal/manifest"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// TestInitRefusesAManifestThatIsNoFile: what is in the manifest's place and
// can't be read as a file neither blocks cg init nor counts as one to repair.
func TestInitRefusesAManifestThatIsNoFile(t *testing.T) {
	base := versionedWorkspace(t)
	for name, plant := range map[string]func(t *testing.T, path string) error{
		"FIFO":             func(_ *testing.T, path string) error { return syscall.Mkfifo(path, 0o600) },
		"link to a device": func(_ *testing.T, path string) error { return os.Symlink(os.DevNull, path) },
		"link to itself":   func(_ *testing.T, path string) error { return os.Symlink(filepath.Base(path), path) },
		"unreadable file": func(_ *testing.T, path string) error {
			if os.Geteuid() == 0 {
				return errors.New("root reads everything")
			}
			return os.WriteFile(path, []byte("{}"), 0o200)
		},
		"folder": func(_ *testing.T, path string) error { return os.Mkdir(path, 0o755) },
		"socket": func(t *testing.T, path string) error {
			t.Helper()
			// A socket's path has a limit that a test's folder can be over.
			t.Chdir(filepath.Dir(path))
			fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
			if err != nil {
				return err
			}
			defer func() { _ = syscall.Close(fd) }()
			return syscall.Bind(fd, &syscall.SockaddrUnix{Name: filepath.Base(path)})
		},
	} {
		for _, args := range [][]string{{"init"}, {"init", "--force"}} {
			t.Run(name+" "+args[len(args)-1], func(t *testing.T) {
				ws := copyWorkspace(t, base)
				if err := os.Remove(manifest.Path(ws)); err != nil {
					t.Fatal(err)
				}
				config := filepath.Join(ws, workspace.ConfigFile)
				if len(args) == 1 { // else it stops at the config
					if err := os.Remove(config); err != nil {
						t.Fatal(err)
					}
				}
				before := readFile(t, filepath.Join(ws, wrapSkill))
				if err := plant(t, manifest.Path(ws)); err != nil {
					t.Skipf("can't create it here: %v", err)
				}
				t.Setenv(envTestVersion, newerCg)
				p := startCg(t, ws, args...)
				if !p.says("error reading .cg/manifest.json: ") {
					t.Fatalf("it doesn't say why it stops:\n%s", p.out.String())
				}
				if _, err := p.end(); err == nil {
					t.Error("it ended without an error")
				}
				if readFile(t, filepath.Join(ws, wrapSkill)) != before {
					t.Error("it changed a file")
				}
				if len(args) == 1 {
					if _, err := os.Lstat(config); !os.IsNotExist(err) {
						t.Errorf("it wrote %s", workspace.ConfigFile)
					}
				}
			})
		}
	}
}
