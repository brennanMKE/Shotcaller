//go:build !darwin && !windows

package keychain

import (
	"slices"

	"github.com/godbus/dbus/v5"
)

// available reports whether a program such as GNOME Keyring or KWallet answers,
// or would start to answer.
func available() bool {
	bus, err := dbus.SessionBusPrivateNoAutoStartup()
	if err != nil {
		return false
	}
	defer bus.Close()
	if bus.Auth(nil) != nil || bus.Hello() != nil {
		return false
	}
	for _, list := range []string{"ListNames", "ListActivatableNames"} {
		var names []string
		if bus.BusObject().Call("org.freedesktop.DBus."+list, 0).Store(&names) == nil &&
			slices.Contains(names, "org.freedesktop.secrets") {
			return true
		}
	}
	return false
}
