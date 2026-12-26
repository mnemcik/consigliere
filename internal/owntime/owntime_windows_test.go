package owntime

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestDuration(t *testing.T) {
	for _, c := range []struct {
		in   windows.Filetime
		want time.Duration
	}{
		{windows.Filetime{LowDateTime: 10_000_000}, time.Second},
		{windows.Filetime{HighDateTime: 1}, (1 << 32) * 100},
	} {
		if d := duration(c.in); d != c.want {
			t.Errorf("%+v read as %v, want %v", c.in, d, c.want)
		}
	}
}
