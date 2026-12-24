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
// goes nowhere. Nothing waits for it.
func Start(dir string, env []string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return err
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
		return err
	}
	// Release so we don't keep a zombie/handle; the child runs on its own.
	return cmd.Process.Release()
}
