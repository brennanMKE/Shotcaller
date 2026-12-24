package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/listener"
	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// remote is the app's side of runners on other computers.
type remote struct {
	hub      *hub.Hub
	paired   *pairing.Store
	listener *listener.Listener
}

func newRemote(dir string, h *hub.Hub, paired *pairing.Store, emit func(event string, data any)) (*remote, error) {
	r := &remote{hub: h, paired: paired}
	paired.Reserved = r.names
	mux := http.NewServeMux()
	mux.Handle(protocol.Path, h.Paired())
	mux.Handle(pairing.Path, paired.Handler(
		func(p pairing.Runner) { emit("pairing", PairingEvent{State: "paired", Runner: &p}) },
		func() { emit("pairing", PairingEvent{State: "blocked"}) }))
	var err error
	if r.listener, err = listener.Open(dir, mux, func() { emit("listener", nil) }); err != nil {
		return nil, err
	}
	return r, nil
}

// names are the names a paired runner can't have.
func (r *remote) names() []string {
	names := []string{"This computer", hub.Local} // the page finds runners by id or name
	for _, other := range r.hub.Runners() {
		names = append(names, other.Name)
	}
	return names
}

func noteHello(paired *pairing.Store) func(string, protocol.Message) {
	return func(id string, m protocol.Message) {
		err := paired.Connected(id, pairing.About{Computer: m.Computer, OS: m.OS, Build: m.Build})
		if err != nil {
			log.Print("could not note a runner's connection: ", err)
		}
	}
}

var errNoRemote = errors.New("other computers can't be used")

func (s *Service) remote() (*remote, error) {
	switch {
	case s.agents == nil:
		return nil, errNoRemote
	case s.agents.remote == nil:
		return nil, fmt.Errorf("%w: %w", errNoRemote, s.agents.remoteErr)
	}
	return s.agents.remote, nil
}

// PairedRunner is a runner on another computer, as the page shows it.
type PairedRunner struct {
	pairing.Runner
	Online  bool   `json:"online"`
	Problem string `json:"problem"` // such as a version that does not match
}

// PairedRunners lists the paired runners. An "agents" event means that one has
// changed.
func (s *Service) PairedRunners() []PairedRunner {
	out := []PairedRunner{}
	r, err := s.remote()
	if err != nil {
		return out
	}
	online := map[string]bool{}
	for _, seen := range r.hub.Runners() {
		online[seen.ID] = seen.Online
	}
	for _, p := range r.paired.List() {
		out = append(out, PairedRunner{Runner: p, Online: online[p.ID], Problem: r.hub.Problem(p.ID)})
	}
	return out
}

// RemoveRunner ends a runner's connection and its key.
func (s *Service) RemoveRunner(id string) error {
	r, err := s.remote()
	if err != nil {
		return err
	}
	if err := r.paired.Remove(id); err != nil { // first, so it can't connect again
		return err
	}
	r.hub.Remove(id)
	return nil
}

// RunnerListener says where runners on other computers can connect. A
// "listener" event means that it has changed.
func (s *Service) RunnerListener() listener.Status {
	r, err := s.remote()
	if err != nil {
		return listener.Status{Settings: listener.Settings{Port: listener.DefaultPort}, Problem: err.Error(), Addresses: []listener.Address{}}
	}
	return r.listener.Status()
}

// SetRunnerListener chooses one address of this computer, or every interface.
// An empty address turns the listener off, and port 0 means the usual one.
func (s *Service) SetRunnerListener(address string, port int, every bool) error {
	r, err := s.remote()
	if err != nil {
		return err
	}
	return r.listener.Set(listener.Settings{Address: address, Port: port, Every: every})
}

// PairingCode is what the owner copies to another computer.
type PairingCode struct {
	Text    string    `json:"text"`
	Expires time.Time `json:"expires"`
}

// PairingEvent is the data of a "pairing" event: the open code was used, or
// wrong codes have closed it.
type PairingEvent struct {
	State  string          `json:"state"` // paired or blocked
	Runner *pairing.Runner `json:"runner,omitempty"`
}

// NewPairingCode makes the text for pairing one runner. It replaces the one
// before.
func (s *Service) NewPairingCode() (PairingCode, error) {
	r, err := s.remote()
	if err != nil {
		return PairingCode{}, err
	}
	code, expires := r.paired.NewCode()
	invite, err := r.listener.Invite(code)
	if err != nil {
		r.paired.CancelCode()
		return PairingCode{}, err
	}
	return PairingCode{Text: invite.String(), Expires: expires}, nil
}

// CancelPairingCode makes the open code useless.
func (s *Service) CancelPairingCode() {
	if r, err := s.remote(); err == nil {
		r.paired.CancelCode()
	}
}
