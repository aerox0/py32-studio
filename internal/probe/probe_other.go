//go:build !windows

package probe

// Discover is only implemented on Windows.
func Discover() []Probe { return nil }
