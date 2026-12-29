package autoupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// newCgEnv makes this test binary, started again by the start check, behave as
// a newly downloaded cg; newCgLog names the file it notes its run in, and
// newCgStop the one that ends the program it leaves running.
const (
	newCgEnv  = "CG_TEST_NEW_CG"
	newCgLog  = "CG_TEST_NEW_CG_LOG"
	newCgStop = "CG_TEST_NEW_CG_STOP"
)

func TestMain(m *testing.M) {
	role := os.Getenv(newCgEnv)
	if role == "" {
		os.Exit(m.Run())
	}
	switch role {
	case "starts", "leaves a program":
		// As cmd.Execute and the root command do.
		if IsWorkerInvocation() {
			note("worker")
			os.Exit(0)
		}
		PrintUpdatedNoticeIfAny(os.Stderr, "v1.0.0")
		note(strings.Join(os.Args[1:], " "))
		if role == "leaves a program" {
			startSleeper()
		}
	case "fails":
		fmt.Fprintln(os.Stderr, "dyld: Symbol not found:\x1b[31m _new\nmore")
		os.Exit(3)
	case "hangs":
		time.Sleep(time.Minute)
	case "hangs with a program":
		startSleeper()
		time.Sleep(time.Minute)
	case "sleeper":
		for range 400 { // 20 seconds
			if _, err := os.Stat(os.Getenv(newCgStop)); err == nil { //nolint:gosec // the test says where
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	os.Exit(0)
}

func note(s string) {
	_ = os.WriteFile(os.Getenv(newCgLog), []byte(s), 0o600) //nolint:gosec // the test says where
}

// startSleeper starts a program that holds this one's error output open.
func startSleeper() {
	exe, _ := os.Executable()
	cmd := exec.CommandContext(context.Background(), exe) //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), newCgEnv+"=sleeper")
	cmd.Stderr = os.Stderr
	_ = cmd.Start()
}

// shortStart shortens the limits of the start check. A cg that is meant to
// start gets its time in full.
func shortStart(t *testing.T, limit time.Duration) {
	t.Helper()
	oldLimit, oldDelay := startLimit, startWaitDelay
	t.Cleanup(func() { startLimit, startWaitDelay = oldLimit, oldDelay })
	startLimit, startWaitDelay = limit, 200*time.Millisecond
}

// serveRelease serves bin as the release v1.1.0 of this platform, as the latest
// one, and returns an installed cg to update.
func serveRelease(t *testing.T, bin []byte) (target string) {
	t.Helper()
	name := fmt.Sprintf("consigliere_1.1.0_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	archive := []byte(nil)
	if runtime.GOOS == goosWindows {
		name = strings.TrimSuffix(name, ".tar.gz") + ".zip"
		archive = makeZip(t, exeName(), bin)
	} else {
		archive = makeTarGz(t, exeName(), bin)
	}
	sums := fmt.Sprintf("%s  %s\n", sha256hex(archive), name)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch filepath.Base(r.URL.Path) {
		case name:
			_, _ = w.Write(archive)
		case "checksums.txt":
			_, _ = w.Write([]byte(sums))
		case "latest":
			_, _ = w.Write([]byte(`{"tag_name":"v1.1.0"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("CONSIGLIERE_GITHUB_DOWNLOAD_BASE", srv.URL)
	t.Setenv("CONSIGLIERE_GITHUB_API_BASE", srv.URL)

	target = filepath.Join(t.TempDir(), exeName())
	if err := os.WriteFile(target, []byte("OLD"), 0o755); err != nil {
		t.Fatal(err)
	}
	stop := filepath.Join(t.TempDir(), "stop")
	t.Setenv(newCgStop, stop)
	// Windows can't remove the install folder while a program from it runs, so
	// end that one before t.TempDir's own cleanup.
	t.Cleanup(func() {
		_ = os.WriteFile(stop, nil, 0o600)
		for range 200 {
			if os.RemoveAll(filepath.Dir(target)) == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
	return target
}

func testBinary(t *testing.T) []byte {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// files lists the names in the folder of path.
func files(t *testing.T, path string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestInstallReleaseKeepsCgWhenTheNewOneDoesNotStart(t *testing.T) {
	bin := testBinary(t)
	for _, c := range []struct {
		role  string
		bin   []byte
		limit time.Duration
		want  string // in the error
	}{
		{"fails", bin, time.Minute, "(exit status 3: dyld: Symbol not found:?[31m _new)"},
		{"not a program", []byte("\x00\x01 no program"), time.Minute, "("},
		{"hangs", bin, time.Second, "(it didn't finish within 1s)"},
		{"hangs with a program", bin, 2 * time.Second, "(it didn't finish within 2s)"},
	} {
		t.Run(c.role, func(t *testing.T) {
			isolatedState(t)
			shortStart(t, c.limit)
			target := serveRelease(t, c.bin)
			t.Setenv(newCgEnv, c.role)

			start := time.Now()
			err := InstallRelease(context.Background(), "o/r", "v1.1.0", target)
			if err == nil {
				t.Fatal("a cg that doesn't start was installed")
			}
			for _, want := range []string{"cg v1.1.0 doesn't start on this computer", c.want, "the installed cg stays", "newer operating system"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q doesn't say %q", err, want)
				}
			}
			// main exits with the status of an error that has one.
			var coded interface{ ExitCode() int }
			if errors.As(err, &coded) {
				t.Errorf("the error carries the new cg's exit status %d", coded.ExitCode())
			}
			if strings.ContainsAny(err.Error(), "\n\x1b") || strings.Contains(err.Error(), ".cg-update-") {
				t.Errorf("error isn't one clean line, or names the temporary folder: %q", err)
			}
			// The program that the hanging one started runs for 20 seconds.
			if d := time.Since(start); c.limit < time.Minute && d > 15*time.Second {
				t.Errorf("took %s with a limit of %s", d, c.limit)
			}
			if got := read(t, target); got != "OLD" {
				t.Errorf("the installed cg was changed: %d bytes", len(got))
			}
			if c.role == "hangs with a program" && runtime.GOOS == goosWindows {
				return // that program still runs from the temporary folder
			}
			if got := files(t, target); !slices.Equal(got, []string{exeName()}) {
				t.Errorf("left in the install folder: %q", got)
			}
		})
	}
}

func TestStartCheckOfARelativeTarget(t *testing.T) {
	isolatedState(t)
	shortStart(t, time.Minute)
	target := serveRelease(t, testBinary(t))
	t.Setenv(newCgEnv, "starts")
	t.Setenv(newCgLog, filepath.Join(t.TempDir(), "log"))
	t.Chdir(filepath.Dir(filepath.Dir(target)))
	rel := filepath.Join(filepath.Base(filepath.Dir(target)), exeName())
	if err := InstallRelease(context.Background(), "o/r", "v1.1.0", rel); err != nil {
		t.Fatal(err)
	}
	if got := read(t, target); got == "OLD" {
		t.Error("the new cg wasn't installed")
	}
}

func TestInstallReleaseInstallsACgThatStarts(t *testing.T) {
	bin := testBinary(t)
	for _, role := range []string{"starts", "leaves a program"} {
		t.Run(role, func(t *testing.T) {
			isolatedState(t)
			shortStart(t, time.Minute)
			target := serveRelease(t, bin)
			log := filepath.Join(t.TempDir(), "log")
			t.Setenv(newCgEnv, role)
			t.Setenv(newCgLog, log)
			// As in the background worker, with a notice nobody has seen yet.
			t.Setenv(workerEnvFlag, "1")
			writeUpdatedMarker("v0.9.0", "v1.0.0")

			if err := InstallRelease(context.Background(), "o/r", "v1.1.0", target); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal([]byte(read(t, target)), bin) {
				t.Error("the new cg wasn't installed")
			}
			if got := read(t, log); got != "version" {
				t.Errorf("the new cg ran %q, want version", got)
			}
			if _, err := os.Stat(shownCommandPath()); !os.IsNotExist(err) {
				t.Errorf("the start check used up the notice: %v", err)
			}
		})
	}
}

// The caller's own time limit isn't blamed on the new cg.
func TestStartCheckEndsWithItsCaller(t *testing.T) {
	shortStart(t, time.Minute)
	t.Setenv(newCgEnv, "hangs")
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	err := checkStarts(ctx, testBinary(t), filepath.Join(t.TempDir(), exeName()), "v1.1.0")
	if err == nil || strings.Contains(err.Error(), "doesn't start") {
		t.Errorf("err = %v", err)
	}
}

// An interrupt stops the update and removes the check's folder, also when the
// new cg has already exited with 0 and only a program it started still runs.
func TestStartCheckStopsWhenInterrupted(t *testing.T) {
	if runtime.GOOS == goosWindows {
		t.Skip("a process can't send itself an interrupt on Windows")
	}
	bin := testBinary(t)
	for _, role := range []string{"hangs", "leaves a program"} {
		t.Run(role, func(t *testing.T) {
			shortStart(t, time.Minute)
			startWaitDelay = 3 * time.Second
			target := serveRelease(t, bin)
			log := filepath.Join(t.TempDir(), "log")
			t.Setenv(newCgEnv, role)
			t.Setenv(newCgLog, log)
			// Keeps the test itself alive if the check no longer listens.
			caught := make(chan os.Signal, 1)
			signal.Notify(caught, os.Interrupt)
			defer signal.Stop(caught)

			done := make(chan error, 1)
			go func() { done <- InstallRelease(context.Background(), "o/r", "v1.1.0", target) }()
			ready := func() bool { return len(files(t, target)) > 1 } // the check's folder is there
			if role == "leaves a program" {
				ready = func() bool { _, err := os.Stat(log); return err == nil }
			}
			for deadline := time.Now().Add(time.Minute); !ready(); time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the new cg never ran")
				}
			}
			if role == "leaves a program" {
				time.Sleep(500 * time.Millisecond) // until the new cg has exited, well within startWaitDelay
			}
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			if err := self.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err == nil || !strings.Contains(err.Error(), "was stopped") {
				t.Errorf("err = %v", err)
			}
			if got := read(t, target); got != "OLD" {
				t.Errorf("the installed cg was changed: %d bytes", len(got))
			}
			if got := files(t, target); !slices.Equal(got, []string{exeName()}) {
				t.Errorf("left in the install folder: %q", got)
			}
		})
	}
}

func TestLogErrorWritesOneLine(t *testing.T) {
	isolatedState(t)
	logError("install", errors.New("mkdir /a\nb\x1b[31m: no"))
	if got := read(t, ErrorLogPath()); strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "install: mkdir /a?b?[31m: no\n") {
		t.Errorf("log = %q", got)
	}
}

func TestWorkerLogsACgThatDoesNotStart(t *testing.T) {
	writeInstalledState(t, methodInstallSh)
	state := read(t, InstalledStatePath())
	serveRelease(t, []byte("\x00\x01 no program"))
	// The worker replaces the running program, this test binary, so a broken
	// check would show there.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}

	doCheckAndInstall("v1.0.0")

	after, err := os.Stat(exe)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("the running cg was replaced (%v)", err)
	}
	if log := read(t, ErrorLogPath()); !strings.Contains(log, "install v1.1.0: cg v1.1.0 doesn't start on this computer") {
		t.Errorf("log = %q", log)
	}
	if got := read(t, InstalledStatePath()); got != state {
		t.Errorf("installed.json changed: %s", got)
	}
	if _, err := os.Stat(UpdatedMarkerPath()); err == nil {
		t.Error("an update was announced")
	}
}

func TestHeadBuffer(t *testing.T) {
	var h headBuffer
	for range 3 {
		if n, err := h.Write(bytes.Repeat([]byte("é"), maxStartOutput/2-1)); n != maxStartOutput-2 || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	if len(h.b) != maxStartOutput {
		t.Errorf("kept %d bytes", len(h.b))
	}
	if got := h.firstLine(); got != strings.Repeat("é", maxStartReason)+"…" {
		t.Errorf("firstLine = %q", got)
	}
}
