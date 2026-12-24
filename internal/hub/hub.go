// Package hub accepts runner connections and follows each run from request to
// answer.
package hub

import (
	"cmp"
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
	Key       string // what the local runner must present; required
	OnChange  func() // a runner came or went
	OnStep    func(runID, step string)
	Timing    protocol.Timing
	HelloWait time.Duration // for a runner's first message
	Away      time.Duration // before a lost runner's runs fail
	MaxLinks  int           // of each kind: local and paired

	// Identify finds the paired runner that has a key. Without it there are
	// none. OnHello is called each time one connects.
	Identify func(key string) (id, name string, ok bool)
	OnHello  func(id string, hello protocol.Message)
}

// Local is the id of the runner that comes with the app.
const Local = "local"

// Runner is a runner the app has seen. The ID comes from its key. The name is
// for people: a paired runner can't choose it.
type Runner struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Computer string           `json:"computer"`
	Build    string           `json:"build"`
	OS       string           `json:"os"`
	CLIs     []string         `json:"clis"`
	Agents   []protocol.Agent `json:"agents"`
	Online   bool             `json:"online"`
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
	ErrRemoved     = errors.New("the runner was removed")
)

// Hub follows runs. It is the http.Handler for the local runner; Paired returns
// the one for other computers.
type Hub struct {
	opt     Options
	keyHash [32]byte
	slots   chan struct{} // of the local runner
	remote  chan struct{} // of paired runners

	mu       sync.Mutex
	closed   bool
	links    map[*protocol.Link]string // open connections → runner id
	runners  map[string]*runnerState
	problems map[string]string // runner id → why it was turned away
	runs     map[string]*run
}

type runnerState struct {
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
	if opt.OnStep == nil {
		opt.OnStep = func(string, string) {}
	}
	if opt.OnHello == nil {
		opt.OnHello = func(string, protocol.Message) {}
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
		remote: make(chan struct{}, opt.MaxLinks), links: map[*protocol.Link]string{}, runners: map[string]*runnerState{}, problems: map[string]string{}, runs: map[string]*run{}}, nil
}

// Runners lists the runners seen since the app started: the local one, then by
// name.
func (h *Hub) Runners() []Runner {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Runner, 0, len(h.runners))
	for _, r := range h.runners {
		info := r.info
		info.Online = r.link != nil
		out = append(out, info)
	}
	slices.SortFunc(out, func(a, b Runner) int {
		if (a.ID == Local) != (b.ID == Local) {
			if a.ID == Local {
				return -1
			}
			return 1
		}
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return out
}

// Problem says why a runner's last connection was turned away, if it was.
func (h *Hub) Problem(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.problems[id]
}

// find returns a runner by id. The local runner's name works too. The names of
// others don't, so that a name can't send a request to the wrong computer. The
// caller holds h.mu.
func (h *Hub) find(runner string) (string, *runnerState) {
	if r := h.runners[runner]; r != nil {
		return runner, r
	}
	if r := h.runners[Local]; r != nil && r.info.Name == runner {
		return Local, r
	}
	return "", nil
}

// Ask sends a request to an agent and waits for the answer. The caller makes
// the id. runner is a runner's id. When ctx ends, the run is interrupted.
func (h *Hub) Ask(ctx context.Context, id, runner, agent, conversation, text string) (Answer, error) {
	m := protocol.Message{Type: protocol.Run, RunID: id, Agent: agent, Conversation: conversation, Text: text}
	if _, err := protocol.Encode(m); err != nil {
		return Answer{}, err
	}
	r := &run{message: m, done: make(chan protocol.Message, 1)}
	h.mu.Lock()
	var to *runnerState
	r.runner, to = h.find(runner)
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
		case removed:
			return Answer{}, ErrRemoved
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
	if to := h.runners[r.runner]; to != nil && to.link != nil {
		_ = to.link.Send(protocol.Message{Type: protocol.Interrupt, RunID: id})
	}
}

const removed = "removed" // a run's status when its runner is

// Remove disconnects a paired runner, fails its runs and forgets it. Its key
// must already have stopped working.
func (h *Hub) Remove(id string) {
	h.mu.Lock()
	for link, of := range h.links {
		if of == id {
			delete(h.links, link)
			link.Close()
		}
	}
	if r := h.runners[id]; r != nil && r.timer != nil {
		r.timer.Stop()
	}
	delete(h.runners, id)
	delete(h.problems, id)
	for run, r := range h.runs {
		if r.runner == id {
			h.finish(run, protocol.Message{Status: removed})
		}
	}
	h.mu.Unlock()
	h.opt.OnChange()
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

// ServeHTTP accepts the local runner. Serve it on loopback only.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, h.slots, func(key string) (string, string, bool) {
		hash := sha256.Sum256([]byte(key))
		return Local, "", subtle.ConstantTimeCompare(hash[:], h.keyHash[:]) == 1
	})
}

// Paired accepts runners on other computers. Serve it only over TLS. The local
// runner's key does not work here.
func (h *Hub) Paired() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.serve(w, r, h.remote, func(key string) (string, string, bool) {
			if h.opt.Identify == nil {
				return "", "", false
			}
			return h.opt.Identify(key)
		})
	})
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request, slots chan struct{}, identify func(key string) (id, name string, ok bool)) {
	// Runners are programs. Only a web page sends an origin.
	if len(r.Header.Values("Origin")) > 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	key, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	id, name, ok := identify(key)
	if !bearer || !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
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
	defer context.AfterFunc(r.Context(), link.Close)() // the server is closing
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.links[link] = id
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.links, link)
		h.mu.Unlock()
	}()
	// The runner may have been removed before Remove could see this link.
	if _, _, ok := identify(key); !ok {
		return
	}

	hello, err := link.Read(h.opt.HelloWait)
	switch {
	case errors.Is(err, protocol.ErrVersion):
		why := protocol.Mismatch(protocol.Version, hello.Version)
		h.mu.Lock()
		h.problems[id] = why
		h.mu.Unlock()
		link.Refuse(protocol.CloseIncompatible, why)
		h.opt.OnChange()
		return
	case err != nil:
		link.Refuse(websocket.StatusPolicyViolation, "no valid hello")
		return
	case hello.Type != protocol.Hello:
		link.Refuse(websocket.StatusPolicyViolation, "the first message must be hello")
		return
	}
	if name == "" {
		name = hello.Runner
	}
	if !h.arrive(link, id, name, hello) {
		return
	}
	if id != Local {
		h.opt.OnHello(id, hello)
	}
	h.opt.OnChange()
	for {
		m, err := link.Read(0)
		if err != nil {
			break
		}
		h.handle(link, id, m)
	}
	if h.leave(link, id) {
		h.opt.OnChange()
	}
}

// arrive makes a link its runner's only one, and settles what became of its
// runs. It returns false if the runner has just been removed.
func (h *Hub) arrive(link *protocol.Link, id, name string, hello protocol.Message) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.links[link]; !ok {
		return false
	}
	delete(h.problems, id)
	r := h.runners[id]
	if r == nil {
		r = &runnerState{}
		h.runners[id] = r
	}
	if r.link != nil {
		r.link.Close()
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.link = link
	r.info = Runner{ID: id, Name: name, Computer: hello.Computer, Build: hello.Build, OS: hello.OS, CLIs: hello.CLIs, Agents: hello.Agents}
	for runID, run := range h.runs {
		if run.runner != id {
			continue
		}
		if !slices.Contains(hello.Runs, runID) {
			if run.accepted {
				h.finish(runID, protocol.Message{Status: protocol.Failed, Error: "the runner restarted before it was done"})
				continue
			}
			_ = link.Send(run.message)
		}
		if run.interrupted {
			_ = link.Send(protocol.Message{Type: protocol.Interrupt, RunID: runID})
		}
	}
	return true
}

// leave marks a runner offline, unless another connection has replaced this one.
func (h *Hub) leave(link *protocol.Link, id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	r := h.runners[id]
	if r == nil || r.link != link {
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
		for runID, run := range h.runs {
			if run.runner == id {
				h.finish(runID, protocol.Message{Status: protocol.Failed, Error: "the runner went offline"})
			}
		}
	})
	r.timer = timer
	return true
}

func (h *Hub) handle(link *protocol.Link, id string, m protocol.Message) {
	h.mu.Lock()
	r := h.runs[m.RunID]
	if r != nil && r.runner != id {
		r = nil // another runner's run
	}
	step := ""
	switch m.Type {
	case protocol.Accepted:
		if r != nil {
			r.accepted = true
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
}
