//go:build windows

package notification

import "golang.org/x/sys/windows/registry"

// appID is the AppUserModelID notifications are sent as; displayName is what Windows shows for it.
const (
	appID       = "tuimessenger"
	displayName = "tuimessenger"
)

// aumidKey is where appID is registered; tests use their own.
var aumidKey = `Software\Classes\AppUserModelId\` + appID

// NotifiersUpToDate reports whether appID is registered for this user.
func NotifiersUpToDate() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, aumidKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	name, _, err := k.GetStringValue("DisplayName")
	return err == nil && name == displayName
}

// InstallNotifiers registers appID for this user (no admin needed): Windows shows notifications from an unpackaged app
// only for an AppUserModelID it knows, under the name given here.
func InstallNotifiers() error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, aumidKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue("DisplayName", displayName)
}
