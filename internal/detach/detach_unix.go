//go:build !windows

package detach

import "syscall"

// sysProcAttr starts the process in its own session (Setsid) so it fully
// detaches from the parent's controlling terminal and process group.
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
