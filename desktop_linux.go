package main

import "github.com/godbus/dbus/v5"

// hasTray reports whether the desktop shows tray icons. Without one, such as in
// GNOME, a hidden window could not be found again.
func hasTray() bool {
	bus, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var owned bool
	err = bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&owned)
	return err == nil && owned
}
