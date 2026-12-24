package main

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// Service is what the frontend can call. Tokens stay on this side.
type Service struct {
	start      func() (*agents, error) // nil for no agents
	agents     *agents                 // nil if they could not start; problem says why
	earshot    *speech.Client
	mouthpiece *speech.Client
	desktop    *desktop // nil for a check
	history    history
	settings   *settings
	reportPath string
	reporting  sync.Mutex // held to write the report
	reported   bool       // the complete report is written
	problem    string     // why the settings could not be used
	finding    finding
	installing installing
}

// Startup tells the page where it is running, and whether to check audio and quit.
type Startup struct {
	OS        string `json:"os"`
	AutoCheck bool   `json:"autoCheck"`
	Problem   string `json:"problem"`
}

func (s *Service) Startup() Startup {
	return Startup{OS: runtime.GOOS + "/" + runtime.GOARCH, AutoCheck: s.reportPath != "", Problem: s.problem}
}

func (s *Service) CheckEarshot(ctx context.Context) error    { return s.earshot.Check(ctx) }
func (s *Service) CheckMouthpiece(ctx context.Context) error { return s.mouthpiece.Check(ctx) }

// Languages are those that both speech servers know.
func (s *Service) Languages(ctx context.Context) ([]string, error) {
	hears, err := s.earshot.Languages(ctx)
	if err != nil {
		return nil, err
	}
	speaks, err := s.mouthpiece.Languages(ctx)
	if err != nil {
		return nil, err
	}
	both := []string{}
	for _, code := range speaks {
		if slices.Contains(hears, code) {
			both = append(both, code)
		}
	}
	slices.Sort(both)
	return both, nil
}

func (s *Service) Transcribe(ctx context.Context, wav []byte, language string) (speech.Transcript, error) {
	return s.earshot.Transcribe(ctx, wav, language)
}

func (s *Service) Speak(ctx context.Context, text, language string) ([]byte, error) {
	return s.mouthpiece.Speak(ctx, text, language)
}

// Agents says which agents there are. An "agents" event means it has changed.
func (s *Service) Agents() Status {
	if s.agents == nil {
		return Status{Runners: []hub.Runner{}, Problem: s.problem}
	}
	return s.agents.status()
}

// Ask sends a request to an agent and waits for its answer. The page makes the
// id. runner is the id of a runner; for the local one its name works too. Progress arrives as "step" events.
func (s *Service) Ask(ctx context.Context, id, runner, agent, text string) (hub.Answer, error) {
	if s.agents == nil {
		return hub.Answer{}, hub.ErrOffline
	}
	conversation, err := s.history.begin(s.runnerName(runner), agent, id, text)
	if err != nil {
		return hub.Answer{}, err
	}
	answer, err := s.agents.hub.Ask(ctx, id, runner, agent, conversation, text)
	// Without an end, the request is interrupted at the next start, and a late
	// answer can still be stored.
	if !errors.Is(err, hub.ErrClosing) && !errors.Is(err, hub.ErrAway) {
		s.history.end(id, answer, err)
	}
	return answer, err
}

// Interrupt stops a request and keeps the conversation.
func (s *Service) Interrupt(id string) {
	if s.agents != nil {
		s.agents.hub.Interrupt(id)
	}
}

// ServiceStartup is called by Wails once events can be sent, before the page
// opens.
func (s *Service) ServiceStartup(context.Context, application.ServiceOptions) error {
	if s.history.path != "" {
		// Not earlier: a second copy of the app ends before this, and must not
		// touch the requests that the first one is running.
		if err := s.history.use(s.settings.config.History); err != nil {
			s.problem = strings.TrimSpace(s.problem + "\n" + err.Error())
		}
	}
	if s.start == nil {
		return nil
	}
	var err error
	if s.agents, err = s.start(); err != nil {
		s.problem = strings.TrimSpace(s.problem + "\n" + err.Error())
	}
	return nil // the page shows the problem
}

// ServiceShutdown is called by Wails when the app quits.
func (s *Service) ServiceShutdown() error {
	s.StopInstall()
	if s.agents != nil {
		s.agents.close() // first, so that an answer that has just come is stored
	}
	s.history.close()
	return nil
}

// SaveCheck writes the report to the path given with --check, and quits when it
// is complete. The page calls it after each result, so a check that gets stuck
// still leaves what it found.
func (s *Service) SaveCheck(report string, done bool) error {
	if s.reportPath == "" {
		return nil
	}
	s.reporting.Lock()
	defer s.reporting.Unlock()
	if s.reported { // calls can overtake each other
		return nil
	}
	if err := os.WriteFile(s.reportPath, []byte(report+"\n"), 0o600); err != nil {
		return err
	}
	if s.reported = done; done {
		application.Get().Quit()
	}
	return nil
}
