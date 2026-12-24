package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// shortcut works in every app while it is on. Systems report only that it was
// pressed, not released, so it can't be held to talk: press it twice instead.
const shortcut = "Ctrl+Alt+Space"

// PageState is what the tray shows. The page sends it when it changes.
type PageState struct {
	Phase    string `json:"phase"` // as in frontend/conversation.mjs
	MicOn    bool   `json:"micOn"`
	Speaking bool   `json:"speaking"`
	Working  bool   `json:"working"`
	Needs    bool   `json:"needs"` // something waits for the person
}

// desktop is the app outside its window: the tray, the shortcut and
// notifications.
type desktop struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray

	status, mic, quiet, stop *application.MenuItem
	menu                     *application.Menu

	mu         sync.Mutex
	state      PageState
	keys       sync.Mutex // one change of the shortcut at a time; never mu, which the main thread needs
	shortcutOn bool
	asking     sync.Mutex                         // one question about notifications at a time
	notifier   *notifications.NotificationService // nil until it is turned on
}

func newDesktop(app *application.App, window *application.WebviewWindow) *desktop {
	d := &desktop{app: app, window: window, tray: app.SystemTray.New(), menu: app.NewMenu()}
	action := func(name string) func(*application.Context) {
		return func(*application.Context) { app.Event.Emit("action", name) }
	}
	d.status = d.menu.Add("").SetEnabled(false)
	d.menu.AddSeparator()
	d.mic = d.menu.Add("").OnClick(action("microphone"))
	d.quiet = d.menu.Add("Stop speaking").OnClick(action("quiet"))
	d.stop = d.menu.Add("Stop agent").OnClick(action("stop"))
	d.menu.AddSeparator()
	d.menu.Add("Show Shotcaller").OnClick(func(*application.Context) { d.show() })
	d.menu.Add("Developer window").OnClick(func(*application.Context) { openDeveloper() })
	d.menu.Add("Quit Shotcaller").OnClick(func(*application.Context) { app.Quit() })
	d.tray.SetMenu(d.menu)
	d.draw()

	// Closing the window leaves the app in the tray, where there is one.
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if hasTray() {
			e.Cancel()
			window.Hide()
		} else {
			app.Quit()
		}
	})
	return d
}

func (d *desktop) show() {
	d.window.Show()
	d.window.UnMinimise()
	d.window.Focus()
}

func (d *desktop) setState(s PageState) {
	d.mu.Lock()
	same := d.state == s
	d.state = s
	d.mu.Unlock()
	if !same {
		application.InvokeAsync(d.draw)
	}
}

func (d *desktop) draw() {
	d.mu.Lock()
	s := d.state
	d.mu.Unlock()
	status := trayStatus(s)
	d.status.SetLabel(status)
	d.mic.SetLabel(map[bool]string{true: "Turn microphone off", false: "Turn microphone on"}[s.MicOn])
	d.quiet.SetEnabled(s.Speaking)
	d.stop.SetEnabled(s.Working)
	d.menu.Update()
	d.tray.SetTooltip("Shotcaller: " + status)
	if runtime.GOOS == "darwin" {
		d.tray.SetTemplateIcon(trayIcon(s, color.Black))
	} else {
		d.tray.SetIcon(trayIcon(s, color.Black))
		d.tray.SetDarkModeIcon(trayIcon(s, color.White))
	}
}

func trayStatus(s PageState) string {
	doing := map[string]string{"hearing": "Hearing you", "finishing turn": "Transcribing", "working": "Working", "speaking": "Speaking"}[s.Phase]
	mic := "microphone off"
	if s.MicOn {
		mic = "microphone on"
	}
	if doing == "" {
		doing = "Ready"
	}
	if s.Needs {
		doing = "Needs you"
	}
	return doing + ", " + mic
}

// trayIcon draws a ring. A filled middle means that the microphone is on, and
// a gap in the ring that an agent works or the app speaks. A dot at the top
// right means that something waits for the person.
func trayIcon(s PageState, c color.Color) []byte {
	const size, center = 44, 21.5
	r, g, b, _ := c.RGBA()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	// near is 1 inside the edge, 0 outside, and smooth between.
	near := func(d float64) float64 { return math.Max(0, math.Min(1, d+0.5)) }
	for y := range size {
		for x := range size {
			dx, dy := float64(x)-center, float64(y)-center
			d := math.Hypot(dx, dy)
			a := math.Min(near(18-d), near(d-13.5))
			if (s.Working || s.Speaking) && dx > 0 && dy < 0 {
				a = 0
			}
			if s.Needs { // the dot, with some room around it
				dot := math.Hypot(float64(x)-35.5, float64(y)-7.5)
				a = math.Max(math.Min(a, near(dot-10)), near(6.5-dot))
			}
			if s.MicOn {
				a = math.Max(a, near(8.5-d))
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a * 255)})
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, img) // a buffer can't fail
	return out.Bytes()
}

func (d *desktop) setShortcut(on bool) error {
	d.keys.Lock()
	defer d.keys.Unlock()
	if on == d.shortcutOn {
		return nil
	}
	var err error
	if on {
		err = d.app.GlobalShortcut.Register(shortcut, func() { d.app.Event.Emit("action", "talk") })
	} else {
		err = d.app.GlobalShortcut.Unregister(shortcut)
	}
	if err == nil {
		d.shortcutOn = on
	}
	return err
}

// setNotifications asks the person for permission when it turns them on.
func (d *desktop) setNotifications(on bool) error {
	d.asking.Lock()
	defer d.asking.Unlock()
	d.mu.Lock()
	had := d.notifier != nil
	if !on {
		d.notifier = nil
	}
	d.mu.Unlock()
	if !on || had {
		return nil
	}
	// Without d.mu, because the person may take a while.
	n := notifications.New()
	if err := n.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		return err
	}
	allowed, err := n.RequestNotificationAuthorization()
	if err != nil {
		return err
	}
	if !allowed {
		return errors.New("notifications are turned off for Shotcaller in the system settings")
	}
	n.OnNotificationResponse(func(notifications.NotificationResult) { d.show() })
	d.mu.Lock()
	d.notifier = n
	d.mu.Unlock()
	return nil
}

// notify tells that long work has ended, unless the person can see it.
func (d *desktop) notify(title string) error {
	d.mu.Lock()
	n := d.notifier
	d.mu.Unlock()
	if n == nil || (d.window.IsVisible() && d.window.IsFocused()) {
		return nil
	}
	return n.SendNotification(notifications.NotificationOptions{
		ID: time.Now().Format(time.RFC3339Nano), Title: title, Body: "Open Shotcaller to see it."})
}

// SetState shows in the tray what the page is doing.
func (s *Service) SetState(state PageState) {
	if s.desktop != nil {
		s.desktop.setState(state)
	}
}

// Shortcut names the system-wide shortcut.
func (s *Service) Shortcut() string {
	if runtime.GOOS == "darwin" {
		return "Control+Option+Space"
	}
	return shortcut
}

// SetShortcut turns the system-wide shortcut on or off.
func (s *Service) SetShortcut(on bool) error {
	if s.desktop == nil {
		return nil
	}
	return s.desktop.setShortcut(on)
}

// SetNotifications turns notifications on or off.
func (s *Service) SetNotifications(on bool) error {
	if s.desktop == nil {
		return nil
	}
	return s.desktop.setNotifications(on)
}

// Notify says that long work has ended. It names the agent and nothing else.
func (s *Service) Notify(agent string, ok bool) error {
	if s.desktop == nil {
		return nil
	}
	if ok {
		return s.desktop.notify(agent + " has finished")
	}
	return s.desktop.notify(agent + " could not finish")
}

// NotifyApproval says that an agent waits for a click. The site is not named,
// because a notification can be seen on a locked screen.
func (s *Service) NotifyApproval(agent string) error {
	if s.desktop == nil {
		return nil
	}
	return s.desktop.notify(agent + " needs your permission")
}
