package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const developerWindow = "developer"

// OpenDeveloper opens the window with checks, times and events, or brings it to
// the front. The page of the main window sends it events only while it is open.
func (s *Service) OpenDeveloper() { openDeveloper() }

func openDeveloper() {
	app := application.Get()
	if window, ok := app.Window.GetByName(developerWindow); ok {
		window.Show()
		window.Focus()
		return
	}
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      developerWindow,
		Title:     "Shotcaller Developer",
		Width:     560,
		Height:    680,
		MinWidth:  360,
		MinHeight: 400,
		URL:       "/developer.html",
		Permissions: map[application.PermissionType]application.Permission{ // the main window hears and measures
			application.PermissionMicrophone: application.PermissionDeny,
			application.PermissionCamera:     application.PermissionDeny,
		},
	})
	window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) {
		app.Event.Emit("developer", false)
	})
}
