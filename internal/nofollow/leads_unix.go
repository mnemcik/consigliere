//go:build !windows

package nofollow

// Leads is for Windows. No path here names another machine.
func Leads(_, _ string) error { return nil }
