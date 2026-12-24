package main

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/local"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
	"github.com/brennanMKE/Shotcaller/internal/store"
)

// history knows which conversation each agent is in, and stores what is said.
// Its zero value stores nothing.
type history struct {
	path      string       // of the file
	onProblem func(string) // storing failed; requests still work

	mu      sync.Mutex
	store   *store.Store // nil if there is no file
	on      bool
	current map[agentKey]string
	noted   map[string]bool // requests that late has stored
}

type agentKey struct{ runner, agent string }

// use applies the settings. Turning history off keeps what is stored.
func (h *history) use(c config.History) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.on = false
	if h.store == nil {
		if _, err := os.Stat(h.path); !c.On && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		s, err := store.Open(h.path)
		if err != nil {
			return errors.New("the history can't be used: " + err.Error())
		}
		h.store = s
	}
	h.on = c.On
	return h.store.Keep(time.Duration(c.Days) * 24 * time.Hour)
}

func (h *history) failed(err error) {
	if err != nil && h.onProblem != nil {
		h.onProblem("the history could not be stored: " + err.Error())
	}
}

// begin returns the conversation that a request belongs to, and stores it.
func (h *history) begin(runner, agent, id, text string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := agentKey{runner, agent}
	conversation := h.current[key]
	if conversation == "" && h.on {
		c, err := h.store.Current(runner, agent)
		if err != nil && !errors.Is(err, store.ErrMissing) {
			h.failed(err)
		}
		conversation = c.ID
	}
	if conversation == "" {
		conversation = rand.Text()
	}
	h.set(key, conversation)
	if h.on {
		err := h.store.Begin(conversation, runner, agent, id, text)
		if errors.Is(err, store.ErrDuplicate) {
			return "", hub.ErrDuplicate
		}
		h.failed(err)
	}
	return conversation, nil
}

// set makes a conversation the current one; an empty id starts a new one with
// the next request. The caller holds h.mu.
func (h *history) set(key agentKey, conversation string) {
	if h.current == nil {
		h.current = map[agentKey]string{}
	}
	h.current[key] = conversation
}

// end stores what became of a request, if begin stored it.
func (h *history) end(id string, answer hub.Answer, err error) {
	h.result(id, answer, err, (*store.Store).End)
}

func (h *history) result(id string, answer hub.Answer, err error, put func(*store.Store, store.Turn) error) {
	t := store.Turn{ID: id, Status: protocol.Completed, Spoken: answer.Spoken, Full: answer.Full, Usage: answer.Usage}
	switch {
	case errors.Is(err, hub.ErrInterrupted) || errors.Is(err, context.Canceled):
		t.Status = protocol.Interrupted
	case err != nil:
		t.Status, t.Error = protocol.Failed, err.Error()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.on { // it was turned off meanwhile
		t.Spoken, t.Full, t.Error = "", "", ""
	}
	if h.store != nil {
		h.failed(put(h.store, t))
	}
}

// late stores what became of requests that outlived their Ask.
func (h *history) late(list []hub.Waiting) {
	for _, w := range list {
		var answer hub.Answer
		var err error
		switch w.State {
		case hub.Answered:
			answer = *w.Answer
		case hub.Failed, hub.Unknown, hub.NotStarted:
			err = errors.New(w.Error)
		default:
			continue
		}
		h.mu.Lock()
		known := h.noted[w.ID]
		if h.noted == nil {
			h.noted = map[string]bool{}
		}
		h.noted[w.ID] = true
		h.mu.Unlock()
		if !known {
			h.result(w.ID, answer, err, (*store.Store).EndLate)
		}
	}
}

// gone stores that a request which outlived its Ask has no result.
func (h *history) gone(id string, why error) {
	h.result(id, hub.Answer{}, why, (*store.Store).EndLate)
}

// leave makes an agent's next request start a conversation.
func (h *history) leave(runner, agent string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.set(agentKey{runner, agent}, "")
	if h.store == nil {
		return nil
	}
	return h.store.Leave(runner, agent)
}

// close is called after the agents have stopped.
func (h *history) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store != nil {
		h.store.Close()
	}
	h.store, h.on = nil, false
}

// with calls f if there is a file.
func (h *history) with(f func(*store.Store) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.store == nil {
		return nil
	}
	return f(h.store)
}

// Transcript is a stored conversation with its turns.
type Transcript struct {
	store.Conversation
	Items []store.Turn `json:"items"` // oldest first
}

// transcript returns nil if find has no conversation.
func (h *history) transcript(find func(*store.Store) (store.Conversation, error)) (*Transcript, error) {
	var out *Transcript
	err := h.with(func(s *store.Store) error {
		c, err := find(s)
		if err != nil {
			return err
		}
		items, err := s.Turns(c.ID)
		out = &Transcript{c, items}
		return err
	})
	if errors.Is(err, store.ErrMissing) {
		return nil, nil
	}
	return out, err
}

// Conversations lists stored conversations, latest first. With a query, only
// those that contain it.
func (s *Service) Conversations(query string, offset, limit int) ([]store.Conversation, error) {
	out := []store.Conversation{}
	err := s.history.with(func(st *store.Store) (err error) {
		out, err = st.List(query, max(offset, 0), min(max(limit, 1), 200))
		return err
	})
	return out, err
}

// Conversation returns a stored conversation, or null.
func (s *Service) Conversation(id string) (*Transcript, error) {
	return s.history.transcript(func(st *store.Store) (store.Conversation, error) { return st.Get(id) })
}

// LastConversation returns the one to show when the app opens, or null.
func (s *Service) LastConversation() (*Transcript, error) {
	return s.history.transcript((*store.Store).Last)
}

// CurrentConversation returns the one that the agent's next request continues,
// or null.
func (s *Service) CurrentConversation(runner, agent string) (*Transcript, error) {
	runner = s.runnerName(runner)
	return s.history.transcript(func(st *store.Store) (store.Conversation, error) { return st.Current(runner, agent) })
}

// ContinueConversation makes a stored conversation its agent's current one.
func (s *Service) ContinueConversation(id string) error {
	return s.history.with(func(st *store.Store) error {
		c, err := st.Get(id)
		if err == nil {
			err = st.Continue(id)
		}
		if err == nil {
			s.history.set(agentKey{c.Runner, c.Agent}, id)
		}
		return err
	})
}

// NewConversation makes the agent's next request start a conversation.
func (s *Service) NewConversation(runner, agent string) error {
	return s.history.leave(s.runnerName(runner), agent)
}

// runnerName returns the name of a runner. The history has names, because a
// person reads it. The page may give an id or a name.
func (s *Service) runnerName(runner string) string {
	if s.agents == nil {
		return runner
	}
	if name := s.agents.hub.Name(runner); name != runner {
		return name
	}
	// It has not connected since the app was opened.
	if runner == hub.Local {
		if c, err := local.Settings(s.agents.settings); err == nil && c.Name != "" {
			return c.Name
		}
	}
	if s.agents.remote != nil {
		for _, r := range s.agents.remote.paired.List() {
			if r.ID == runner {
				return r.Name
			}
		}
	}
	return runner
}

// DeleteConversation removes a conversation. If it was an agent's current one,
// the next request starts another.
func (s *Service) DeleteConversation(id string) error {
	return s.history.with(func(st *store.Store) error {
		for key, conversation := range s.history.current {
			if conversation == id {
				s.history.set(key, "")
			}
		}
		return st.Delete(id)
	})
}

// DeleteHistory removes every conversation.
func (s *Service) DeleteHistory() error {
	return s.history.with(func(st *store.Store) error {
		s.history.current = nil
		return st.DeleteAll()
	})
}
