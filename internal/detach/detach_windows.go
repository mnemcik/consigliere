//go:build windows

package detach

import "syscall"

// Windows process-creation flags (from winbase.h) — avoids depending on
// golang.org/x/sys/windows just for two constants.
const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
)

// sysProcAttr starts the process in its own group and with a console of its own
// that has no window, so that it survives the parent exiting. Without any
// console (DETACHED_PROCESS), Windows would open a window for each git command
// that it starts.
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: createNoWindow | createNewProcessGroup}
}
