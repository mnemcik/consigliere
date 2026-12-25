// Package owntime is for tests that check that code isn't slow. It measures the
// time code takes by its own doing, so that such a test doesn't fail because
// other programs keep the machine busy.
//
// It counts the processor time of the test's process and the time the code
// waits on timers. It doesn't count waits inside the operating system: for a
// slow disk, for a file lock that another program holds, or for another program
// to finish. Nor does it count a wait for a goroutine that the measured code
// didn't start.
//
// The processor time is that of the whole process, so a test that uses this
// package must not run in parallel with others of its package.
package owntime

import (
	"testing"
	"testing/synctest"
	"time"
)

// Of runs fn and returns the time it took by its own doing. fn runs in a
// synctest bubble, whose rules apply to it: in there the clock moves only when
// all of fn's goroutines wait, so a wait takes no real time, and no more than
// it waits for is counted. Waiting for a mutex doesn't let the clock move: fn
// must not sleep while it holds one that another of its goroutines wants.
func Of(t *testing.T, fn func()) time.Duration {
	t.Helper()
	var waited time.Duration
	before := processorTime(t)
	synctest.Test(t, func(*testing.T) {
		start := time.Now()
		fn()
		waited = time.Since(start)
	})
	return processorTime(t) - before + waited
}
