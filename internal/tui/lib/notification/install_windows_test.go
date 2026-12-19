//go:build windows

package notification

import "testing"

func TestInstallNotifiers(t *testing.T) {
	if err := InstallNotifiers(); err != nil {
		t.Fatal(err)
	}
	if !NotifiersUpToDate() {
		t.Error("registered, but NotifiersUpToDate says no")
	}
}
