package main

import (
	"context"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/brennanMKE/Shotcaller/internal/agent"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// Service is what the frontend can call. Tokens stay on this side.
type Service struct {
	agent      *agent.Agent
	earshot    *speech.Client
	mouthpiece *speech.Client
	reportPath string
}

// Startup tells the page where it is running, and whether to check audio and quit.
type Startup struct {
	OS        string `json:"os"`
	AutoCheck bool   `json:"autoCheck"`
}

func (s *Service) Startup() Startup {
	return Startup{OS: runtime.GOOS + "/" + runtime.GOARCH, AutoCheck: s.reportPath != ""}
}

func (s *Service) CheckEarshot(ctx context.Context) error    { return s.earshot.Check(ctx) }
func (s *Service) CheckMouthpiece(ctx context.Context) error { return s.mouthpiece.Check(ctx) }

func (s *Service) Transcribe(ctx context.Context, wav []byte, language string) (speech.Transcript, error) {
	return s.earshot.Transcribe(ctx, wav, language)
}

func (s *Service) Speak(ctx context.Context, text, language string) ([]byte, error) {
	return s.mouthpiece.Speak(ctx, text, language)
}

// Ask sends a request to the agent and waits for its answer. Progress arrives
// as "step" events.
func (s *Service) Ask(ctx context.Context, text string) (agent.Answer, error) {
	return s.agent.Ask(ctx, text)
}

// StopAgent stops the current request and keeps the conversation.
func (s *Service) StopAgent() { s.agent.Interrupt() }

// ServiceShutdown is called by Wails when the app quits.
func (s *Service) ServiceShutdown() error {
	s.agent.Close()
	return nil
}

// FinishCheck writes the report to the path given with --check, then quits.
func (s *Service) FinishCheck(report string) error {
	if s.reportPath == "" {
		return nil
	}
	if err := os.WriteFile(s.reportPath, []byte(report+"\n"), 0o600); err != nil {
		return err
	}
	application.Get().Quit()
	return nil
}
