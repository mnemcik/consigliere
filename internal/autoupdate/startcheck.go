package autoupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mnemcik/consigliere/internal/session"
)

// Limits of the start check. Variables so tests can shorten them.
var (
	// startLimit is how long the new cg may take to print its version.
	startLimit = 30 * time.Second
	// startWaitDelay bounds the wait for its error output once it is gone: a
	// program it started can hold that open.
	startWaitDelay = 2 * time.Second
)

const (
	// maxStartOutput is how much of the new cg's error output is kept.
	maxStartOutput = 4 << 10
	// maxStartReason is how many characters of it the error quotes.
	maxStartReason = 200
)

// checkStarts runs the new cg, bin, once with "version" and returns an error
// when it doesn't exit with 0 in time: the release may need a newer operating
// system, for example, and replacing the installed cg with it would leave none
// that works. What it prints doesn't count, because the installed cg checks
// every later release and that text may change.
//
// It runs from a temporary folder beside target, the installed cg, not from the
// system's temporary folder, where some systems let no program run.
//
// An interrupt ends it with an error, once the folder is removed.
func checkStarts(ctx context.Context, bin []byte, target, tag string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := startOnce(ctx, bin, target, tag)
	if err != nil {
		// Ctrl-C reaches the new cg too, which can end before cg notices its own.
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
	// Interrupted, or the caller's own limit: no update, whatever the new cg did.
	if ctx.Err() != nil {
		return fmt.Errorf("the start check of cg %s was stopped: %w", tag, context.Cause(ctx))
	}
	return err
}

// startOnce is checkStarts without the interrupt.
func startOnce(ctx context.Context, bin []byte, target, tag string) error {
	// Absolute, because the new cg runs in that folder.
	installDir, err := filepath.Abs(filepath.Dir(target))
	if err != nil {
		return fmt.Errorf("prepare the start check: %w", err)
	}
	dir, err := os.MkdirTemp(installDir, ".cg-update-*")
	if err != nil {
		return fmt.Errorf("prepare the start check: %w", err)
	}
	defer removeStaged(dir)
	exe := filepath.Join(dir, exeName())
	if err := os.WriteFile(exe, bin, 0o700); err != nil { //nolint:gosec // a program, for this user only
		return fmt.Errorf("prepare the start check: %w", err)
	}

	limited, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	reason, err := runVersion(limited, exe, installDir)
	switch {
	case err == nil:
		return nil
	case limited.Err() != nil:
		err = fmt.Errorf("it didn't finish within %s", startLimit)
	default:
		var pathErr *fs.PathError // it couldn't be run at all
		if errors.As(err, &pathErr) {
			err = pathErr.Err // without the path, which is gone by now
		}
	}
	if reason != "" {
		reason = ": " + reason
	}
	// Only err's text: main would exit with the exit status that err carries.
	return fmt.Errorf("cg %s doesn't start on this computer (%s%s), so the installed cg stays; the new version may need a newer operating system", tag, err.Error(), reason)
}

// runVersion runs `<exe> version` and returns the first line of its error
// output, fit for printing.
func runVersion(ctx context.Context, exe, dir string) (string, error) {
	for try := 0; ; try++ {
		var out headBuffer
		// #nosec G204 -- exe is the file checkStarts has just written.
		cmd := exec.CommandContext(ctx, exe, cmdVersion)
		cmd.Dir = dir
		cmd.Env = startEnv(os.Environ())
		cmd.Stderr = &out
		cmd.WaitDelay = startWaitDelay
		err := cmd.Run()
		// It exited with 0, and only a program it started still ran.
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		// A process started at the same moment can hold the file just written
		// open for a moment longer (https://go.dev/issue/22315).
		if errors.Is(err, syscall.ETXTBSY) && try < 20 && ctx.Err() == nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		return out.firstLine(), err
	}
}

// cmdVersion is the command the start check runs. Every later release must keep
// it, and exit with 0 (docs/auto-update.md).
const cmdVersion = "version"

// startEnv is env for the start check: the new cg must not take itself for the
// background worker, start another one, or use up the "cg updated" notice.
func startEnv(env []string) []string {
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if key, _, _ := strings.Cut(kv, "="); !strings.EqualFold(key, workerEnvFlag) {
			out = append(out, kv)
		}
	}
	return append(out, "CONSIGLIERE_AUTO_UPDATE=0", "CONSIGLIERE_NO_UPDATE_NOTICE=1")
}

// removeStaged removes the folder of the start check. Windows can hold a
// program's file for a moment after it ended. A folder that stays does no harm.
func removeStaged(dir string) {
	for range 10 {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// headBuffer keeps the first maxStartOutput bytes written to it.
type headBuffer struct{ b []byte }

func (h *headBuffer) Write(p []byte) (int, error) {
	h.b = append(h.b, p[:min(len(p), maxStartOutput-len(h.b))]...)
	return len(p), nil
}

func (h *headBuffer) firstLine() string {
	line, _, _ := strings.Cut(strings.TrimSpace(string(h.b)), "\n")
	r := []rune(session.Neutralise(strings.TrimSpace(line)))
	if len(r) > maxStartReason {
		return string(r[:maxStartReason]) + "…"
	}
	return string(r)
}
