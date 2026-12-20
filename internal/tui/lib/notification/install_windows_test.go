//go:build windows

package notification

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// Registers under a test-only key, removed afterwards: running the tests mustn't touch the real registration.
func TestInstallNotifiers(t *testing.T) {
	old := aumidKey
	aumidKey = old + "-test"
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, aumidKey)
		aumidKey = old
	})
	if NotifiersUpToDate() {
		t.Fatal("up to date before registering")
	}
	if err := InstallNotifiers(); err != nil {
		t.Fatal(err)
	}
	if !NotifiersUpToDate() {
		t.Error("registered, but NotifiersUpToDate says no")
	}
}
