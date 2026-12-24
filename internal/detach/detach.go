// Package detach starts a copy of cg that goes on after the process that
// started it has ended.
package detach

import (
	"context"
	"os"
	"os/exec"
)

// Start runs this program with args in dir ("" for the current folder) and with
// env added to the environment. It has no terminal, reads nothing and its output
// goes nowhere. The channel is closed when it has ended, if this process is still
// there then.
func Start(dir string, env []string, args ...string) (<-chan struct{}, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = devNull.Close() }() // child keeps its own fd post-exec

	// Background context (no cancellation): it must outlive this process.
	// #nosec G204 -- exe is our own path from os.Executable(), not user input.
	cmd := exec.CommandContext(context.Background(), exe, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = devNull, devNull, devNull
	cmd.SysProcAttr = sysProcAttr()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() { // it runs on its own; this only collects it
		_ = cmd.Wait()
		close(done)
	}()
	return done, nil
}
