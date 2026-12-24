package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/setup"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// installing sets up the speech servers on this Mac.
type installing struct {
	programs []setup.Program // empty if this app came without them
	tell     func(setup.Progress)

	mu       sync.Mutex
	stop     context.CancelFunc // nil while nothing runs
	ended    chan struct{}
	progress setup.Progress
}

// bundled finds the servers' programs next to the app's own.
func bundled() []setup.Program {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil
	}
	var out []setup.Program
	for _, kind := range []string{"earshot", "mouthpiece"} {
		path := filepath.Join(filepath.Dir(self), kind)
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return nil
		}
		out = append(out, setup.Program{Kind: kind, Path: path})
	}
	return out
}

// InstallPlan says whether the speech servers can be installed on this
// computer, and how much that downloads.
type InstallPlan struct {
	Available bool   `json:"available"`
	Bytes     int64  `json:"bytes"`
	Installed bool   `json:"installed"` // by this app, on this computer
	Problem   string `json:"problem"`   // why they can't be installed now
	Code      string `json:"code"`
}

// InstallPlan changes nothing.
func (s *Service) InstallPlan(ctx context.Context) InstallPlan {
	plan := InstallPlan{Available: len(s.installing.programs) > 0}
	if !plan.Available {
		return plan
	}
	plan.Installed = s.installedHere()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	steps, err := setup.Plan(ctx, s.installing.programs)
	if err != nil {
		plan.Code, plan.Problem = installProblem(err)
	}
	for _, server := range steps {
		for _, step := range server {
			plan.Bytes += step.Bytes
		}
	}
	return plan
}

func installProblem(err error) (code, message string) {
	var e *setup.Error
	if errors.As(err, &e) {
		return cmp.Or(e.Code, "failed"), e.Message
	}
	return "failed", err.Error()
}

// Install starts to install the servers. "install" events tell how far it is.
func (s *Service) Install() error {
	i := &s.installing
	i.mu.Lock()
	defer i.mu.Unlock()
	if len(i.programs) == 0 {
		return errors.New("this app can't install the speech servers on this computer")
	}
	if i.stop != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	i.stop, i.ended = cancel, make(chan struct{})
	i.progress = setup.Progress{State: "running", Seconds: -1, Servers: []setup.Server{}}
	go func(ended chan struct{}) {
		defer close(ended)
		defer cancel()
		s.install(ctx)
	}(i.ended)
	return nil
}

func (s *Service) install(ctx context.Context) {
	i := &s.installing
	tell := func(p setup.Progress) {
		i.mu.Lock()
		i.progress = p
		i.mu.Unlock()
		i.tell(p)
	}
	// Another settings file is another app to the servers, with its own tokens.
	sum := sha256.Sum256([]byte(s.settings.path))
	name := fmt.Sprintf("Shotcaller on this Mac (%x)", sum[:4])
	accepts := func(kind string, r setup.Result) bool {
		label := map[string]string{"earshot": "Earshot", "mouthpiece": "Mouthpiece"}[kind]
		token := func() (string, error) {
			data, err := os.ReadFile(r.TokenFile)
			return strings.TrimSpace(string(data)), err
		}
		return speech.NewClient(label, speech.Target{URLs: []string{r.URL}, Token: token}).Check(ctx) == nil
	}
	results, err := setup.Install(ctx, i.programs, s.settings.dir(), name, accepts, tell)
	changes := map[string]any{}
	for kind, r := range results {
		changes[kind] = map[string]any{"urls": []string{r.URL}, "token_file": r.TokenFile}
	}
	if len(changes) > 0 {
		data, wrong := json.Marshal(changes)
		if wrong == nil {
			_, wrong = s.SaveSettings(data)
		}
		err = errors.Join(err, wrong)
	}
	i.mu.Lock()
	last := i.progress
	i.stop = nil
	i.mu.Unlock()
	last.State, last.Seconds = "done", 0
	switch {
	case ctx.Err() != nil:
		last.State, last.Seconds = "stopped", -1
	case err != nil:
		last.State, last.Seconds = "failed", -1
		last.Code, last.Problem = installProblem(err)
	}
	tell(last)
}

// InstallProgress is how far the last installation is. The state is empty if
// there was none since the app started.
func (s *Service) InstallProgress() setup.Progress {
	s.installing.mu.Lock()
	defer s.installing.mu.Unlock()
	return s.installing.progress
}

// StopInstall stops it. What is downloaded stays, and the next try goes on there.
func (s *Service) StopInstall() {
	i := &s.installing
	i.mu.Lock()
	stop, ended := i.stop, i.ended
	i.mu.Unlock()
	if stop != nil {
		stop()
		<-ended
	}
}

// tokenFile is where this app keeps the token for a server that it installed.
func (s *Service) tokenFile(kind string) string {
	return setup.TokenFile(s.settings.dir(), kind)
}

func (s *Service) installedHere() bool {
	for _, p := range s.installing.programs {
		if _, err := os.Stat(s.tokenFile(p.Kind)); err == nil {
			return true
		}
	}
	return false
}

// RemoveServers takes the servers that this app installed off this computer,
// with their models. Every app on this computer that uses them loses them.
func (s *Service) RemoveServers(ctx context.Context) error {
	if !s.installedHere() {
		return errors.New("this app has not installed the speech servers here")
	}
	s.StopInstall()
	if err := setup.Remove(ctx, s.installing.programs); err != nil {
		return err
	}
	changes := map[string]any{}
	now := s.settings.view()
	for kind, server := range map[string]ServerView{"earshot": now.Earshot, "mouthpiece": now.Mouthpiece} {
		if server.TokenFile == s.tokenFile(kind) {
			changes[kind] = map[string]any{"token_file": ""}
		}
	}
	data, err := json.Marshal(changes)
	if err == nil {
		_, err = s.SaveSettings(data)
	}
	for _, p := range s.installing.programs {
		if wrong := os.Remove(s.tokenFile(p.Kind)); !errors.Is(wrong, os.ErrNotExist) {
			err = errors.Join(err, wrong)
		}
	}
	return err
}
