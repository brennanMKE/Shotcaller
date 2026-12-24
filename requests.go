package main

import "github.com/brennanMKE/Shotcaller/internal/hub"

// Waiting lists the requests that outlived their Ask, because a connection was
// lost or the app was closed: some are still running, some have an answer to
// show, and some need a person to decide. A "waiting" or "agents" event means
// that it may have changed.
func (s *Service) Waiting() []hub.Waiting {
	if s.agents == nil {
		return []hub.Waiting{}
	}
	return s.agents.hub.Waiting()
}

// Dismiss forgets one of them. Call it once a person has seen the answer: until
// then the runner keeps it.
func (s *Service) Dismiss(id string) {
	if s.agents != nil {
		s.agents.hub.Dismiss(id)
	}
}
