package main

import (
	"context"
	"crypto/rand"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/local"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
	"github.com/brennanMKE/Shotcaller/internal/runner"
)

// agents is the app's side of running agents: the hub, and the runner that
// comes with the app.
type agents struct {
	hub      *hub.Hub
	settings string // the local runner's settings file
	server   *http.Server
	runner   *local.Runner

	running sync.Mutex // held while the runner starts or stops
	closed  bool
	stop    func() // stops the runner and waits

	mu      sync.Mutex
	problem string
}

// startAgents listens on this computer only, and starts the runner bin. dir
// holds the settings. onChange is called when Status has something new.
func startAgents(bin, dir string, hide []string, onChange func(), onAccept, onStep func(id, text string)) (*agents, error) {
	key := rand.Text() // for this launch
	a := &agents{settings: filepath.Join(dir, "runner.json")}
	changed := func() {
		if a.online() {
			a.setProblem("")
		}
		onChange()
	}
	var err error
	if a.hub, err = hub.New(hub.Options{Key: key, OnChange: changed, OnAccept: onAccept, OnStep: onStep}); err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle(protocol.Path, a.hub)
	a.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = a.server.Serve(listener) }()

	a.runner = &local.Runner{Bin: bin,
		Launch: runner.Launch{URL: "ws://" + listener.Addr().String() + protocol.Path, Key: key,
			Config: a.settings, State: filepath.Join(dir, "runner"), Hide: hide},
		OnProblem: func(p string) { a.setProblem(p); onChange() }}
	a.run()
	return a, nil
}

func (a *agents) run() {
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	a.stop = func() { cancel(); <-stopped }
	go func() { defer close(stopped); a.runner.Run(ctx) }()
}

// restart makes the runner read its settings again. Its requests fail.
func (a *agents) restart(hide []string) {
	a.running.Lock()
	defer a.running.Unlock()
	if a.closed || a.runner == nil {
		return
	}
	a.stop()
	a.setProblem("")
	a.runner.Launch.Hide = hide
	a.run()
}

func (a *agents) online() bool {
	for _, r := range a.hub.Runners() {
		if r.Online {
			return true
		}
	}
	return false
}

func (a *agents) setProblem(p string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.problem = p
}

// Status is what the page shows about agents.
type Status struct {
	Runners  []hub.Runner `json:"runners"`
	Problem  string       `json:"problem"`
	Settings string       `json:"settings"`
}

func (a *agents) status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Status{Runners: a.hub.Runners(), Problem: a.problem, Settings: a.settings}
}

func (a *agents) close() {
	a.running.Lock()
	defer a.running.Unlock()
	a.closed = true
	a.stop()
	a.hub.Close()
	_ = a.server.Close()
}
