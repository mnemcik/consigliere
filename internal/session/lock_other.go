//go:build !unix && !windows

package session

import (
	"os"
	"time"
)

// tryLockFile has no advisory lock on this platform; callers proceed unlocked.
func tryLockFile(string, bool) (*os.File, bool, error) { return nil, false, nil }

func touchLock(*os.File, time.Time) error { return nil }

func unlockFile(*os.File) {}
