package owntime

import (
	"testing"
	"time"
)

func TestOfCountsWaitsOnTimers(t *testing.T) {
	d := Of(t, func() { time.Sleep(time.Hour) })
	if d < time.Hour || d > time.Hour+time.Minute {
		t.Errorf("waiting for an hour counted as %v", d)
	}
}

func TestOfCountsComputing(t *testing.T) {
	const work = 100 * time.Millisecond
	d := Of(t, func() {
		for start := processorTime(t); processorTime(t)-start < work; {
			continue
		}
	})
	if d < work {
		t.Errorf("computing for %v counted as %v", work, d)
	}
}

// While the process doesn't run, its processor time stands still.
func TestProcessorTimeIsNotTheClock(t *testing.T) {
	const pause = 300 * time.Millisecond
	before := processorTime(t)
	time.Sleep(pause)
	if d := processorTime(t) - before; d >= pause {
		t.Errorf("sleeping for %v used %v of processor time", pause, d)
	}
}
