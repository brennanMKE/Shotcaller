// Shotcaller is a desktop app for talking to agents.
package main

import (
	"embed"
	"flag"
	"io/fs"
	"log"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/keychain"
	"github.com/brennanMKE/Shotcaller/internal/local"
	"github.com/brennanMKE/Shotcaller/internal/setup"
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
	settings, err := openSettings(*configPath, keychain.System())
	if err != nil {
		return err
	}
	assets, err := fs.Sub(frontend, "frontend")
	if err != nil {
		return err
	}

	dir, now := settings.dir(), settings.config
	service := &Service{}
	start := func() (*agents, error) {
		bin, err := local.Find()
		if err != nil {
			return nil, err
		}
		if err := local.MoveAgent(now.Agent, settings.runnerFile()); err != nil {
			return nil, err
		}
		events := application.Get().Event
		return startAgents(bin, dir, hide(dir, now),
			func() { events.Emit("agents") },
			func(id, delivery string) { events.Emit("accept", map[string]string{"id": id, "delivery": delivery}) },
			func(id, step string) { events.Emit("step", map[string]string{"id": id, "text": step}) },
			func(event string, data any) {
				switch data := data.(type) {
				case []hub.Waiting:
					service.history.late(data)
				case gone: // only for the history
					service.history.gone(data.id, data.why)
					return
				}
				events.Emit(event, data)
			})
	}
	if *reportPath != "" {
		start = nil // the audio check needs no agents
	}
	service.start = start
	service.earshot = speech.NewClient("Earshot", settings.target("earshot", now.Earshot, ""))
	service.mouthpiece = speech.NewClient("Mouthpiece", settings.target("mouthpiece", now.Mouthpiece, now.Voice))
	service.settings = settings
	service.installing.programs = bundled()
	service.installing.tell = func(p setup.Progress) { application.Get().Event.Emit("install", p) }
	service.reportPath = *reportPath
	if *reportPath == "" {
		service.history.path = filepath.Join(dir, "history.db")
		service.history.onProblem = func(problem string) {
			application.Get().Event.Emit("history", map[string]string{"problem": problem})
		}
	}
	if err := settings.check(); err != nil {
		service.problem = err.Error()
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
		Description:    "Talk to your agents",
		Services:       []application.Service{application.NewServiceWithOptions(service, application.ServiceOptions{MarshalError: marshalError})},
		SingleInstance: single,
		Assets:         application.AssetOptions{Handler: themed(assets, func() config.Options { return settings.view().Options }, application.BundledAssetFileServer(assets))},
		// Answers are spoken without a click.
		Windows: application.WindowsOptions{AdditionalBrowserArgs: []string{"--autoplay-policy=no-user-gesture-required"}},
	})
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Shotcaller",
		Width:     440,
		Height:    700,
		MinWidth:  360,
		MinHeight: 480,
		URL:       "/",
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
