//go:build !windows

package nofollow

// Leads is for Windows. No path here names another machine.
func Leads(_, _ string) error { return nil }

// Written is for Windows, too. Here a path has one reading.
func Written(string) bool { return true }
