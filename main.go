// Shotcaller is a desktop app for talking to coding agents.
package main

import (
	"embed"
	"errors"
	"flag"
	"io/fs"
	"log"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/local"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

//go:embed frontend
var frontend embed.FS

// checkLimit is longer than all the limits in frontend/check.js together.
const checkLimit = 3 * time.Minute

func main() {
	log.SetFlags(0)
	if err := run(); err != nil {
		log.Fatal("shotcaller: ", err)
	}
}

func run() error {
	defaultConfig, err := config.Path()
	if err != nil {
		return err
	}
	configPath := flag.String("config", defaultConfig, "settings file")
	reportPath := flag.String("check", "", "check audio, write a JSON report to this file, then quit")
	flag.Parse()

	// An app opened from the Finder has nowhere to print, so the page shows
	// what is wrong with the settings.
	settings, settingsErr := config.Load(*configPath)
	earshotToken, earshotErr := settings.Earshot.Token()
	mouthpieceToken, mouthpieceErr := settings.Mouthpiece.Token()
	assets, err := fs.Sub(frontend, "frontend")
	if err != nil {
		return err
	}

	// Agents must not read the settings or the tokens.
	dir, err := filepath.Abs(filepath.Dir(*configPath))
	if err != nil {
		return err
	}
	hide := []string{dir}
	for _, file := range []string{settings.Earshot.TokenFile, settings.Mouthpiece.TokenFile} {
		if file != "" {
			hide = append(hide, file)
		}
	}

	start := func() (*agents, error) {
		bin, err := local.Find()
		if err != nil {
			return nil, err
		}
		if err := local.MoveAgent(settings.Agent, filepath.Join(dir, "runner.json")); err != nil {
			return nil, err
		}
		events := application.Get().Event
		return startAgents(bin, dir, hide,
			func() { events.Emit("agents") },
			func(id, delivery string) { events.Emit("accept", map[string]string{"id": id, "delivery": delivery}) },
			func(id, step string) { events.Emit("step", map[string]string{"id": id, "text": step}) },
			func(event string, data any) { events.Emit(event, data) })
	}
	if *reportPath != "" {
		start = nil // the audio check needs no agents
	}
	problem := ""
	if err := errors.Join(settingsErr, earshotErr, mouthpieceErr); err != nil {
		problem = err.Error()
	}

	service := &Service{
		start:      start,
		earshot:    speech.NewClient("Earshot", settings.Earshot.URLs, earshotToken),
		mouthpiece: speech.NewClient("Mouthpiece", settings.Mouthpiece.URLs, mouthpieceToken),
		reportPath: *reportPath,
		problem:    problem,
	}
	var single *application.SingleInstanceOptions
	if *reportPath == "" {
		// Opening the app again shows the window that was closed.
		single = &application.SingleInstanceOptions{UniqueID: "co.sstools.Shotcaller", OnSecondInstanceLaunch: func(application.SecondInstanceData) {
			if service.desktop != nil {
				service.desktop.show()
			}
		}}
	}
	app := application.New(application.Options{
		Name:           "Shotcaller",
		Description:    "Talk to your coding agents",
		Services:       []application.Service{application.NewServiceWithOptions(service, application.ServiceOptions{MarshalError: marshalError})},
		SingleInstance: single,
		Assets:         application.AssetOptions{Handler: application.BundledAssetFileServer(assets)},
		// Answers are spoken without a click.
		Windows: application.WindowsOptions{AdditionalBrowserArgs: []string{"--autoplay-policy=no-user-gesture-required"}},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Shotcaller",
		Width:  640,
		Height: 760,
		URL:    "/",
		// The page is our own. The operating system still asks where it has a prompt.
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionMicrophone: application.PermissionAllow,
			application.PermissionCamera:     application.PermissionDeny,
		},
		Mac: application.MacWindow{WebviewPreferences: application.MacWebviewPreferences{
			EnableAutoplayWithoutUserAction: application.Enabled,
		}},
	})
	if *reportPath != "" {
		// The page's own timers can stop, for example behind a locked screen.
		time.AfterFunc(checkLimit, func() {
			log.Print("the check did not finish in ", checkLimit)
			app.Quit()
		})
	} else {
		service.desktop = newDesktop(app, window)
	}
	return app.Run()
}
