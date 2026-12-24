// Package hub accepts runner connections and follows each run from request to
// answer.
package hub

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// Options configure a Hub. Zero durations and counts get defaults.
type Options struct {
	Key       string                       // what runners must present; required
	OnChange  func()                       // a runner came or went
	OnAccept  func(runID, delivery string) // protocol.Started, Queued or Steered
	OnStep    func(runID, step string)
	Timing    protocol.Timing
	HelloWait time.Duration // for a runner's first message
	Away      time.Duration // before a lost runner's runs fail
	MaxLinks  int
}

// Runner is a runner the app has seen.
type Runner struct {
	Name   string           `json:"name"`
	OS     string           `json:"os"`
	CLIs   []string         `json:"clis"`
	Agents []protocol.Agent `json:"agents"`
	Online bool             `json:"online"`
}

// Answer is a completed run's result.
type Answer struct {
	Spoken string          `json:"spoken"`
	Full   string          `json:"full"`
	Usage  *protocol.Usage `json:"usage,omitempty"`
}

// Errors about runs.
var (
	ErrOffline     = errors.New("the runner is offline")
	ErrInterrupted = errors.New("the request was stopped")
	ErrDuplicate   = errors.New("this request was already sent")
)

// Hub is an http.Handler for runner connections.
type Hub struct {
	opt     Options
	keyHash [32]byte
	slots   chan struct{}

	mu      sync.Mutex
	closed  bool
	links   map[*protocol.Link]bool
	runners map[string]*runner
	runs    map[string]*run
}

type runner struct {
	info  Runner
	link  *protocol.Link // nil while away
	timer *time.Timer    // fails its runs
}

type run struct {
	runner      string
	message     protocol.Message
	accepted    bool
	interrupted bool
	done        chan protocol.Message // has room for the one result
}

// New returns a hub.
func New(opt Options) (*Hub, error) {
	if len(opt.Key) < 16 {
		return nil, errors.New("hub: the key is too short")
	}
	if opt.OnChange == nil {
		opt.OnChange = func() {}
	}
	if opt.OnAccept == nil {
		opt.OnAccept = func(string, string) {}
	}
	if opt.OnStep == nil {
		opt.OnStep = func(string, string) {}
	}
	if opt.Timing == (protocol.Timing{}) {
		opt.Timing = protocol.DefaultTiming
	}
	if opt.HelloWait == 0 {
		opt.HelloWait = 5 * time.Second
	}
	if opt.Away == 0 {
		opt.Away = 30 * time.Second
	}
	if opt.MaxLinks == 0 {
		opt.MaxLinks = 16
	}
	return &Hub{opt: opt, keyHash: sha256.Sum256([]byte(opt.Key)), slots: make(chan struct{}, opt.MaxLinks),
		links: map[*protocol.Link]bool{}, runners: map[string]*runner{}, runs: map[string]*run{}}, nil
}

// Runners lists the runners seen since the app started, by name.
func (h *Hub) Runners() []Runner {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Runner, 0, len(h.runners))
	for _, r := range h.runners {
		info := r.info
		info.Online = r.link != nil
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b Runner) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Ask sends a request to an agent and waits for the answer. The caller makes
// the id. When ctx ends, the run is interrupted.
func (h *Hub) Ask(ctx context.Context, id, runnerName, agent, conversation, text string) (Answer, error) {
	m := protocol.Message{Type: protocol.Run, RunID: id, Agent: agent, Conversation: conversation, Text: text}
	if _, err := protocol.Encode(m); err != nil {
		return Answer{}, err
	}
	r := &run{runner: runnerName, message: m, done: make(chan protocol.Message, 1)}
	h.mu.Lock()
	to := h.runners[runnerName]
	if to == nil || to.link == nil {
		h.mu.Unlock()
		return Answer{}, ErrOffline
	}
	if h.runs[id] != nil {
		h.mu.Unlock()
		return Answer{}, ErrDuplicate
	}
	h.runs[id] = r
	_ = to.link.Send(m)
	h.mu.Unlock()

	select {
	case <-ctx.Done():
		h.Interrupt(id)
		h.mu.Lock()
		delete(h.runs, id) // a late result is confirmed and dropped
		h.mu.Unlock()
		return Answer{}, ctx.Err()
	case result := <-r.done:
		switch result.Status {
		case protocol.Completed:
			return Answer{Spoken: result.Spoken, Full: result.Full, Usage: result.Usage}, nil
		case protocol.Interrupted:
			return Answer{}, ErrInterrupted
		}
		return Answer{}, fmt.Errorf("the agent could not finish: %s", result.Error)
	}
}

// Interrupt asks the runner to stop a run. Ask returns once it has.
func (h *Hub) Interrupt(id string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.runs[id]
	if r == nil {
		return
	}
	r.interrupted = true // sent again if the runner is away now
	if to := h.runners[r.runner]; to.link != nil {
		_ = to.link.Send(protocol.Message{Type: protocol.Interrupt, RunID: id})
	}
}

// Close disconnects every runner and fails their runs.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for link := range h.links {
		link.Close()
	}
	for id := range h.runs {
		h.finish(id, protocol.Message{Status: protocol.Failed, Error: "the app is closing"})
	}
}

// finish gives a run its result. The caller holds h.mu.
func (h *Hub) finish(id string, result protocol.Message) {
	if r := h.runs[id]; r != nil {
		delete(h.runs, id)
		r.done <- result
	}
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Runners are programs. Only a web page sends an origin.
	if len(r.Header.Values("Origin")) > 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	hash := sha256.Sum256([]byte(key))
	if !ok || subtle.ConstantTimeCompare(hash[:], h.keyHash[:]) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		http.Error(w, "too many connections", http.StatusServiceUnavailable)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // Accept has answered
	}
	link := protocol.NewLink(ws, h.opt.Timing)
	defer link.Close()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.links[link] = true
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.links, link)
		h.mu.Unlock()
	}()

	hello, err := link.Read(h.opt.HelloWait)
	switch {
	case errors.Is(err, protocol.ErrVersion):
		link.Refuse(protocol.CloseIncompatible, err.Error())
		return
	case err != nil:
		link.Refuse(websocket.StatusPolicyViolation, "no valid hello")
		return
	case hello.Type != protocol.Hello:
		link.Refuse(websocket.StatusPolicyViolation, "the first message must be hello")
		return
	}
	h.arrive(link, hello)
	h.opt.OnChange()
	for {
		m, err := link.Read(0)
		if err != nil {
			break
		}
		h.handle(link, hello.Runner, m)
	}
	if h.leave(link, hello.Runner) {
		h.opt.OnChange()
	}
}

// arrive takes over a runner's name and settles what became of its runs.
func (h *Hub) arrive(link *protocol.Link, hello protocol.Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.runners[hello.Runner]
	if r == nil {
		r = &runner{}
		h.runners[hello.Runner] = r
	}
	if r.link != nil {
		r.link.Close()
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.link = link
	r.info = Runner{Name: hello.Runner, OS: hello.OS, CLIs: hello.CLIs, Agents: hello.Agents}
	for id, run := range h.runs {
		if run.runner != hello.Runner {
			continue
		}
		if !slices.Contains(hello.Runs, id) {
			if run.accepted {
				h.finish(id, protocol.Message{Status: protocol.Failed, Error: "the runner restarted before it was done"})
				continue
			}
			_ = link.Send(run.message)
		}
		if run.interrupted {
			_ = link.Send(protocol.Message{Type: protocol.Interrupt, RunID: id})
		}
	}
}

// leave marks a runner offline, unless another connection has replaced this one.
func (h *Hub) leave(link *protocol.Link, name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.runners[name]
	if r.link != link {
		return false
	}
	r.link = nil
	if h.closed {
		return false
	}
	var timer *time.Timer
	timer = time.AfterFunc(h.opt.Away, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if r.timer != timer { // it came back
			return
		}
		for id, run := range h.runs {
			if run.runner == name {
				h.finish(id, protocol.Message{Status: protocol.Failed, Error: "the runner went offline"})
			}
		}
	})
	r.timer = timer
	return true
}

func (h *Hub) handle(link *protocol.Link, name string, m protocol.Message) {
	h.mu.Lock()
	r := h.runs[m.RunID]
	if r != nil && r.runner != name {
		r = nil // another runner's run
	}
	step, delivery := "", ""
	switch m.Type {
	case protocol.Accepted:
		if r != nil {
			r.accepted = true
			delivery = m.Delivery
		}
	case protocol.Step:
		if r != nil {
			r.accepted = true
			step = m.Text
		}
	case protocol.Finish:
		if r != nil {
			h.finish(m.RunID, m)
		}
		_ = link.Send(protocol.Message{Type: protocol.FinishAck, RunID: m.RunID})
	}
	h.mu.Unlock()
	if step != "" {
		h.opt.OnStep(m.RunID, step)
	}
	if delivery != "" {
		h.opt.OnAccept(m.RunID, delivery)
	}
}
