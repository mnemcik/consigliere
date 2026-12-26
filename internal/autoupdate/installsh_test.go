package autoupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeCurl stands in for curl: it copies the file that the URL names from
// $CG_TEST_RELEASE to the path after -o.
const fakeCurl = `#!/bin/sh
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out=$2; shift 2 ;;
    -*) shift ;;
    *) url=$1; shift ;;
  esac
done
exec cp "$CG_TEST_RELEASE/${url##*/}" "$out"
`

// runInstallSh runs install.sh for a release whose cg is the script newCg, with
// an old cg installed, and returns its output, its error and the install folder.
func runInstallSh(t *testing.T, newCg string, args ...string) (out, dir string, err error) {
	t.Helper()
	if runtime.GOOS == goosWindows {
		t.Skip("install.sh doesn't support Windows: it stops there and points to the zip")
	}
	home, bin, release := t.TempDir(), t.TempDir(), t.TempDir()
	dir = filepath.Join(home, "bin")
	name := fmt.Sprintf("consigliere_1.1.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	archive := makeTarGz(t, "cg", []byte(newCg))
	for path, content := range map[string][]byte{
		filepath.Join(bin, "curl"):              []byte(fakeCurl),
		filepath.Join(release, name):            archive,
		filepath.Join(release, "checksums.txt"): []byte(sha256hex(archive) + "  " + name + "\n"),
		filepath.Join(dir, "cg"):                []byte("#!/bin/sh\necho cg version 1.0.0\n"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.Open(filepath.Join("..", "..", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = script.Close() }()
	// From stdin, as under curl … | bash.
	cmd := exec.CommandContext(context.Background(), "bash", append([]string{"-s", "--", "--tag", "v1.1.0", "--dir", dir}, args...)...) //nolint:gosec // the test's own arguments
	cmd.Stdin = script
	cmd.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+filepath.Join(home, ".config"), "TMPDIR="+t.TempDir(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "CG_TEST_RELEASE="+release, workerEnvFlag+"=1")
	b, err := cmd.CombinedOutput()
	return string(b), dir, err
}

func TestInstallShKeepsCgWhenTheNewOneDoesNotStart(t *testing.T) {
	for _, args := range [][]string{nil, {"--force"}} {
		t.Run(strings.Join(args, ""), func(t *testing.T) {
			out, dir, err := runInstallSh(t, "#!/bin/sh\nprintf '\\n  \\ndyld: no \\033[31m\\377symbol\\n' >&2\nexit 3\n", args...)
			if err == nil {
				t.Fatalf("install.sh succeeded:\n%s", out)
			}
			if want := "cg v1.1.0 doesn't start on this computer (exit status 3: dyld: no [31msymbol), so it was not installed."; !strings.Contains(out, want) {
				t.Errorf("output doesn't say %q:\n%s", want, out)
			}
			if got := read(t, filepath.Join(dir, "cg")); !strings.Contains(got, "1.0.0") {
				t.Errorf("the installed cg was changed: %q", got)
			}
			if got := files(t, filepath.Join(dir, "cg")); !slices.Equal(got, []string{"cg"}) {
				t.Errorf("left in the install folder: %q", got)
			}
		})
	}
}

func TestInstallShInstallsACgThatStarts(t *testing.T) {
	// It reads its stdin, which must not be the rest of the script, and refuses
	// to run as the background worker or where it would use up the notice.
	const cg = `#!/bin/sh
cat >/dev/null
[ -z "${CONSIGLIERE_AUTO_UPDATE_WORKER+set}" ] && [ "$CONSIGLIERE_NO_UPDATE_NOTICE" = 1 ] || exit 4
echo cg version 1.1.0
`
	out, dir, err := runInstallSh(t, cg, "--force")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if got := read(t, filepath.Join(dir, "cg")); got != cg {
		t.Errorf("installed cg = %q", got)
	}
	if got := files(t, filepath.Join(dir, "cg")); !slices.Equal(got, []string{"cg"}) {
		t.Errorf("left in the install folder: %q", got)
	}
	if !strings.Contains(out, "cg 1.1.0 is ready") {
		t.Errorf("output:\n%s", out)
	}

	// Without --force and a terminal it still stops at the question.
	out, dir, err = runInstallSh(t, cg)
	if err == nil || !strings.Contains(out, "Aborted by user") {
		t.Errorf("err = %v, output:\n%s", err, out)
	}
	if got := files(t, filepath.Join(dir, "cg")); !slices.Equal(got, []string{"cg"}) {
		t.Errorf("left in the install folder: %q", got)
	}
}

// What a cg prints as its version can't change the terminal or installed.json.
func TestInstallShVersion(t *testing.T) {
	for name, c := range map[string]struct{ cg, want string }{
		"unclean":       {`printf 'cg version 1.1.0\033[31m\377", "tag": "x\\\n'`, "1.1.0[31m, tag: x"},
		"none":          {`:`, "v1.1.0"},
		"then it fails": {`echo cg version 1.1.0; case $0 in */.cg-install.*) ;; *) exit 3 ;; esac`, "1.1.0"},
		"many lines":    {`i=0; while [ $i -lt 20000 ]; do echo cg version 1.1.0; i=$((i+1)); done; exit 0`, "1.1.0"},
	} {
		t.Run(name, func(t *testing.T) {
			out, dir, err := runInstallSh(t, "#!/bin/sh\n"+c.cg+"\n", "--force")
			if err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			if !strings.Contains(out, "cg "+c.want+" is ready\n") {
				t.Errorf("output:\n%q", out)
			}
			state := read(t, filepath.Join(filepath.Dir(dir), ".config", "consigliere", "installed.json"))
			var got struct{ Version, Tag string }
			if err := json.Unmarshal([]byte(state), &got); err != nil || got.Version != c.want || got.Tag != "v1.1.0" {
				t.Errorf("%v: %+v from\n%s", err, got, state)
			}
		})
	}
}
