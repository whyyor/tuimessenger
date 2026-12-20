//go:build !darwin && !windows

package notification

// NotifiersUpToDate is always true on Linux and other Unixes: there are no notifier apps to build.
func NotifiersUpToDate() bool { return true }

// InstallNotifiers does nothing on Linux and other Unixes.
func InstallNotifiers() error { return nil }
