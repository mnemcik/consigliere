package owntime

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// processorTime is the processor time this process has used so far.
func processorTime(t *testing.T) time.Duration {
	t.Helper()
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kernel, &user); err != nil {
		t.Fatal(err)
	}
	return duration(kernel) + duration(user)
}

// duration reads a time that is counted in units of 100 ns.
func duration(f windows.Filetime) time.Duration {
	return time.Duration(int64(f.HighDateTime)<<32|int64(f.LowDateTime)) * 100
}
