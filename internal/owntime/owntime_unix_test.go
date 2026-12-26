//go:build unix

package owntime

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestUsed(t *testing.T) {
	u := unix.Rusage{Utime: unix.NsecToTimeval(1_500_000_000), Stime: unix.NsecToTimeval(250_000_000)}
	if d := used(&u); d != 1750*time.Millisecond {
		t.Errorf("1.5 s and 0.25 s read as %v", d)
	}
}
