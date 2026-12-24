package main

import (
	"errors"
	"log"

	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// PairedRunner is a runner on another computer, as the page shows it.
type PairedRunner struct {
	pairing.Runner
	Online  bool   `json:"online"`
	Problem string `json:"problem"` // such as a version that does not match
}

var errNoAgents = errors.New("agents could not start")

// PairedRunners lists the paired runners. An "agents" event means that one has
// changed.
func (s *Service) PairedRunners() []PairedRunner {
	if s.agents == nil {
		return []PairedRunner{}
	}
	return s.agents.pairedRunners()
}

// RemoveRunner ends a runner's connection and its key.
func (s *Service) RemoveRunner(id string) error {
	if s.agents == nil {
		return errNoAgents
	}
	if err := s.agents.paired.Remove(id); err != nil { // first, so it can't connect again
		return err
	}
	s.agents.hub.Remove(id)
	return nil
}

func (a *agents) pairedRunners() []PairedRunner {
	online := map[string]bool{}
	for _, r := range a.hub.Runners() {
		online[r.ID] = r.Online
	}
	out := []PairedRunner{}
	for _, r := range a.paired.List() {
		out = append(out, PairedRunner{Runner: r, Online: online[r.ID], Problem: a.hub.Problem(r.ID)})
	}
	return out
}

// names are the names a paired runner can't have.
func (a *agents) names() []string {
	names := []string{"This computer"}
	for _, r := range a.hub.Runners() {
		names = append(names, r.Name)
	}
	return names
}

func (a *agents) noteHello(id string, m protocol.Message) {
	err := a.paired.Connected(id, pairing.About{Computer: m.Computer, OS: m.OS, Build: m.Build})
	if err != nil {
		log.Print("could not note a runner's connection: ", err)
	}
}
