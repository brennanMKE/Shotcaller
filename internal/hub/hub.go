// Package hub accepts runner connections and follows each run from request to
// answer.
package hub

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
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
	Key         string                       // what the local runner must present; required
	OnChange    func()                       // a runner came or went
	OnAccept    func(runID, delivery string) // protocol.Started, Queued or Steered
	OnStep      func(runID, step string)
	Timing      protocol.Timing
	HelloWait   time.Duration // for a runner's first message
	Away        time.Duration // before Ask stops waiting for a lost runner
	Late        time.Duration // after which an answer should not be spoken
	File        string        // keeps the open requests, without their text; empty keeps none
	OnWaiting   func()        // Waiting has something new
	OnApprovals func()        // Approvals has changed
	// OnGone reports a request that ended after its Ask without a result to
	// show: it was stopped, or its runner was removed.
	OnGone       func(id string, why error)
	ApprovalWait time.Duration // before the runner refuses by itself
	MaxLinks     int           // of one runner: a new one replaces the old one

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

// Hub follows runs. It is the http.Handler for the local runner; Paired returns
// the one for other computers.
type Hub struct {
	opt     Options
	keyHash [32]byte

	mu       sync.Mutex
	closed   bool
	links    map[*protocol.Link]string // open connections → runner id
	open     map[string]int            // connections of each runner, also new ones
	early    map[string]bool           // interrupts that came before their run
	runners  map[string]*runnerState
	problems map[string]string // runner id → why it was turned away
	runs     map[string]*run
	news     bool             // OnWaiting is due
	gone     map[string]error // OnGone is due

	approvals    []Approval
	newApprovals bool // OnApprovals is due
}

type runnerState struct {
	info  Runner
	link  *protocol.Link // nil while away
	timer *time.Timer    // ends the wait for it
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
	if opt.OnHello == nil {
		opt.OnHello = func(string, protocol.Message) {}
	}
	if opt.OnApprovals == nil {
		opt.OnApprovals = func() {}
	}
	if opt.ApprovalWait == 0 {
		opt.ApprovalWait = protocol.ApprovalWait
	}
	if opt.OnGone == nil {
		opt.OnGone = func(string, error) {}
	}
	if opt.OnWaiting == nil {
		opt.OnWaiting = func() {}
	}
	if opt.Late == 0 {
		opt.Late = 5 * time.Minute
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
		opt.MaxLinks = 4
	}
	h := &Hub{opt: opt, keyHash: sha256.Sum256([]byte(opt.Key)), open: map[string]int{}, early: map[string]bool{},
		links: map[*protocol.Link]string{}, runners: map[string]*runnerState{}, problems: map[string]string{}, runs: map[string]*run{}}
	h.load()
	return h, nil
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

// Name returns the name of the runner with an id, or else the id.
func (h *Hub) Name(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r := h.runners[id]; r != nil {
		return r.info.Name
	}
	return id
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
	h.abandon(id)
	h.dropApprovals(func(a Approval) bool { return a.Runner == id })
	h.unlock()
	h.opt.OnChange()
}

// Close disconnects every runner. Their runs go on, and the next launch asks
// for the answers.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for link := range h.links {
		link.Close()
	}
	for _, r := range h.runs {
		r.leave(ErrClosing)
	}
}

// unlock also reports what has changed for Waiting.
func (h *Hub) unlock() {
	news := h.news && !h.closed
	approvals := h.newApprovals && !h.closed
	gone := h.gone
	h.news, h.newApprovals, h.gone = false, false, nil
	h.mu.Unlock()
	for id, why := range gone {
		h.opt.OnGone(id, why)
	}
	if news {
		h.opt.OnWaiting()
	}
	if approvals {
		h.opt.OnApprovals()
	}
}

// ServeHTTP accepts the local runner. Serve it on loopback only.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, func(key string) (string, string, bool) {
		hash := sha256.Sum256([]byte(key))
		return Local, "", subtle.ConstantTimeCompare(hash[:], h.keyHash[:]) == 1
	})
}

// Paired accepts runners on other computers. Serve it only over TLS. The local
// runner's key does not work here.
func (h *Hub) Paired() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.serve(w, r, func(key string) (string, string, bool) {
			if h.opt.Identify == nil {
				return "", "", false
			}
			return h.opt.Identify(key)
		})
	})
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request, identify func(key string) (id, name string, ok bool)) {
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
	h.mu.Lock()
	full := h.open[id] >= h.opt.MaxLinks
	if !full {
		h.open[id]++
	}
	h.mu.Unlock()
	defer func() {
		if full {
			return
		}
		h.mu.Lock()
		if h.open[id]--; h.open[id] == 0 {
			delete(h.open, id)
		}
		h.mu.Unlock()
	}()
	if full {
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

// arrive makes a link its runner's only one. It returns false if the runner has just been removed.
func (h *Hub) arrive(link *protocol.Link, id, name string, hello protocol.Message) bool {
	h.mu.Lock()
	defer h.unlock()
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
		h.dropApprovals(func(a Approval) bool { return a.Runner == id }) // the runner has refused them
	}
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
	r.link = link
	r.info = Runner{ID: id, Name: name, Computer: hello.Computer, Build: hello.Build, OS: hello.OS, CLIs: hello.CLIs, Agents: hello.Agents}
	h.reconcile(link, id, hello.Runs)
	return true
}

// leave marks a runner offline, unless another connection has replaced this one.
func (h *Hub) leave(link *protocol.Link, id string) bool {
	h.mu.Lock()
	defer h.unlock()
	r := h.runners[id]
	if r == nil || r.link != link {
		return false
	}
	r.link = nil
	h.dropApprovals(func(a Approval) bool { return a.Runner == id }) // it has refused them
	if h.closed {
		return false
	}
	h.news = true
	var timer *time.Timer
	timer = time.AfterFunc(h.opt.Away, func() {
		h.mu.Lock()
		defer h.unlock()
		if r.timer != timer || h.closed { // it came back
			return
		}
		for _, run := range h.runs {
			if run.Runner == id {
				run.leave(ErrAway)
				h.news = true
			}
		}
	})
	r.timer = timer
	return true
}
