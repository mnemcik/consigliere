//go:build unix

package owntime

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// processorTime is the processor time this process has used so far.
func processorTime(t *testing.T) time.Duration {
	t.Helper()
	var u unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return used(&u)
}

func used(u *unix.Rusage) time.Duration {
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
