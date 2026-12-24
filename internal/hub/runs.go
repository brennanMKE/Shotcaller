package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/private"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// forget is how long the app remembers a request that nobody answers or
// dismisses. Runners keep an answer for less.
const forget = 30 * 24 * time.Hour

// sends is how often a run may go to its runner while its agent never gets it.
const sends = 3

// Error is an error that a program can tell apart by its code.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Is compares codes.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// How Ask can fail, besides an invalid request.
var (
	ErrOffline     = &Error{"offline", "the runner is offline"} // nothing was sent
	ErrInterrupted = &Error{"interrupted", "the request was stopped"}
	ErrDuplicate   = &Error{"duplicate", "this request was already sent"}
	ErrRemoved     = &Error{"removed", "the runner was removed"}
	ErrFailed      = &Error{"failed", "the agent could not finish"}
	// ErrAway means that the request goes on without Ask. Waiting has it.
	ErrAway = &Error{"away", "the connection to the runner was lost. The answer will appear when it is back"}
	// ErrUnknown means that the work may be done, partly done or not begun.
	// Only a person can decide whether to ask again.
	ErrUnknown = &Error{"unknown", "the runner restarted or lost this request, so it may be done, partly done or not begun"}
	// ErrNotStarted means that asking again is safe.
	ErrNotStarted = &Error{"not_started", "the runner stopped before the agent began this"}
	ErrClosing    = &Error{"closing", "the app is closing"}
)

// Answer is a completed run's result.
type Answer struct {
	Spoken string          `json:"spoken"`
	Full   string          `json:"full"`
	Usage  *protocol.Usage `json:"usage,omitempty"`
	Asked  time.Time       `json:"asked"`
	// Late means that so much time has passed that the answer should be shown
	// and announced, not spoken.
	Late bool `json:"late"`
}

// States of a request that nobody waits for in Ask.
const (
	Working    = "working"
	Away       = "away"     // its runner is, and may still be working
	Answered   = "answered" // has an answer
	Failed     = "failed"
	Unknown    = "unknown"     // see ErrUnknown
	NotStarted = "not_started" // see ErrNotStarted
)

// Waiting is a request that outlived its Ask, because the connection was lost
// or the app was closed.
type Waiting struct {
	ID         string    `json:"id"`
	Runner     string    `json:"runner"` // id
	RunnerName string    `json:"runnerName"`
	Agent      string    `json:"agent"`
	Asked      time.Time `json:"asked"`
	State      string    `json:"state"`
	Answer     *Answer   `json:"answer,omitempty"` // when answered
	Error      string    `json:"error,omitempty"`  // when failed, unknown or not started
}

type run struct {
	saved
	message  protocol.Message // without text once nobody waits
	accepted bool
	sent     int
	done     chan outcome      // Ask waits for it; nil when nobody does
	result   *protocol.Message // that nobody waited for, until it is dismissed
}

// saved is what the file keeps of a run.
type saved struct {
	ID         string    `json:"id"`
	Runner     string    `json:"runner"`
	RunnerName string    `json:"runner_name"`
	Agent      string    `json:"agent"`
	Asked      time.Time `json:"asked"`
	Lost       bool      `json:"lost,omitempty"` // its runner does not know it
	// Interrupted means that a person has stopped it, whether its runner knows
	// that or not.
	Interrupted bool `json:"interrupted,omitempty"`
}

type outcome struct {
	result protocol.Message
	err    error
}

var lost = protocol.Message{Status: protocol.Failed, Reason: protocol.Unknown, Error: ErrUnknown.Message}

// leave ends Ask's wait with an error, and the run goes on. The caller holds
// h.mu.
func (r *run) leave(err error) {
	if r.done != nil {
		r.done <- outcome{err: err}
		r.done = nil
		r.message.Text = ""
	}
}

// load reads the requests that were open when the app closed.
func (h *Hub) load() {
	if h.opt.File == "" {
		return
	}
	data, err := os.ReadFile(h.opt.File)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var list []saved
	if err == nil {
		err = json.Unmarshal(data, &list)
	}
	if err != nil {
		log.Print("could not read the open requests: ", err)
	}
	for _, s := range list {
		if time.Since(s.Asked) > forget {
			continue
		}
		r := &run{saved: s}
		if s.Lost {
			r.result = &lost
		}
		h.runs[s.ID] = r
	}
}

// save writes the open requests. The caller holds h.mu.
func (h *Hub) save() {
	if h.opt.File == "" {
		return
	}
	list := []saved{}
	for _, r := range h.runs {
		list = append(list, r.saved)
	}
	data, err := json.Marshal(list)
	if err == nil {
		err = private.WriteFile(h.opt.File, data)
	}
	if err != nil {
		log.Print("could not save the open requests: ", err)
	}
}

// Ask sends a request to an agent and waits for the answer. The caller makes
// the id. runner is a runner's id. When ctx ends, the run is interrupted. When
// the runner stays away, Ask returns ErrAway and the run moves to Waiting.
func (h *Hub) Ask(ctx context.Context, id, runner, agent, conversation, text string) (Answer, error) {
	m := protocol.Message{Type: protocol.Run, RunID: id, Agent: agent, Conversation: conversation, Text: text}
	if _, err := protocol.Encode(m); err != nil {
		return Answer{}, err
	}
	done := make(chan outcome, 1) // has room for the one outcome
	h.mu.Lock()
	if h.early[id] {
		delete(h.early, id)
		h.mu.Unlock()
		return Answer{}, ErrInterrupted
	}
	of, to := h.find(runner)
	if h.closed || to == nil || to.link == nil {
		h.mu.Unlock()
		return Answer{}, ErrOffline
	}
	if h.runs[id] != nil {
		h.mu.Unlock()
		return Answer{}, ErrDuplicate
	}
	// The wall clock goes on while the computer sleeps.
	asked := time.Now().Round(0)
	h.runs[id] = &run{saved: saved{ID: id, Runner: of, RunnerName: to.info.Name, Agent: agent, Asked: asked}, message: m, sent: 1, done: done}
	h.save()
	_ = to.link.Send(m)
	h.mu.Unlock()

	select {
	case <-ctx.Done():
		h.Interrupt(id)
		h.mu.Lock()
		h.settle(id) // a late result is confirmed and dropped
		h.mu.Unlock()
		return Answer{}, ctx.Err()
	case o := <-done:
		if o.err != nil {
			return Answer{}, o.err
		}
		switch {
		case o.result.Status == protocol.Completed:
			return h.answer(o.result, asked), nil
		case o.result.Status == protocol.Interrupted:
			return Answer{}, ErrInterrupted
		case o.result.Reason == protocol.Unknown:
			return Answer{}, ErrUnknown
		case o.result.Reason == protocol.NotStarted:
			return Answer{}, ErrNotStarted
		}
		return Answer{}, &Error{ErrFailed.Code, ErrFailed.Message + ": " + o.result.Error}
	}
}

func (h *Hub) answer(m protocol.Message, asked time.Time) Answer {
	return Answer{Spoken: m.Spoken, Full: m.Full, Usage: m.Usage, Asked: asked, Late: time.Now().Round(0).Sub(asked) > h.opt.Late}
}

// Interrupt asks the runner to stop a run. Ask returns once it has.
func (h *Hub) Interrupt(id string) {
	h.mu.Lock()
	defer h.unlock()
	r := h.runs[id]
	if r == nil { // calls from the page can overtake each other
		if len(h.early) >= 100 {
			clear(h.early)
		}
		h.early[id] = true
		return
	}
	if r.result != nil {
		return
	}
	h.dropApprovals(func(a Approval) bool { return a.RunID == id })
	if !r.Interrupted { // sent again if the runner is away now
		r.Interrupted = true
		h.save()
	}
	if to := h.runners[r.Runner]; to != nil && to.link != nil {
		_ = to.link.Send(protocol.Message{Type: protocol.Interrupt, RunID: id})
	}
}

// Waiting lists the requests that nobody waits for in Ask, oldest first.
func (h *Hub) Waiting() []Waiting {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := []Waiting{}
	for _, r := range h.runs {
		if r.done != nil {
			continue
		}
		w := Waiting{ID: r.ID, Runner: r.Runner, RunnerName: r.RunnerName, Agent: r.Agent, Asked: r.Asked}
		of := h.runners[r.Runner]
		switch {
		case r.result == nil && of != nil && of.link != nil:
			w.State = Working
		case r.result == nil:
			w.State = Away
		case r.result.Status == protocol.Completed:
			w.State = Answered
			answer := h.answer(*r.result, r.Asked)
			answer.Late = true
			w.Answer = &answer
		case r.result.Reason == protocol.Unknown:
			w.State, w.Error = Unknown, r.result.Error
		case r.result.Reason == protocol.NotStarted:
			w.State, w.Error = NotStarted, r.result.Error
		default:
			w.State, w.Error = Failed, r.result.Error
		}
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b Waiting) int {
		if c := a.Asked.Compare(b.Asked); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Dismiss forgets a request in Waiting, once a person has seen its answer or
// does not want it. Only then may the runner forget the answer too, so closing
// the app before that loses nothing.
func (h *Hub) Dismiss(id string) {
	h.mu.Lock()
	defer h.unlock()
	r := h.runs[id]
	if r == nil || r.done != nil {
		return
	}
	if r.result == nil {
		h.lose(id, ErrInterrupted)
	}
	h.settle(id)
	h.news = true
	if to := h.runners[r.Runner]; r.result != nil && to != nil && to.link != nil {
		_ = to.link.Send(protocol.Message{Type: protocol.FinishAck, RunID: id})
	} // otherwise the runner sends the answer again, and handle confirms it
}

// lose notes for OnGone that a run ends without a result. The caller holds h.mu.
func (h *Hub) lose(id string, why error) {
	if h.gone == nil {
		h.gone = map[string]error{}
	}
	h.gone[id] = why
}

// settle forgets a run. The caller holds h.mu.
func (h *Hub) settle(id string) {
	if h.runs[id] != nil && !h.closed {
		delete(h.runs, id)
		h.save()
	}
}

// finish gives a run its result, and says whether the runner may forget it. The
// caller holds h.mu.
func (h *Hub) finish(r *run, result protocol.Message) bool {
	if r.done == nil && result.Status != protocol.Interrupted {
		h.news = h.news || r.result == nil
		r.result = &result
		return false
	}
	if r.done != nil {
		r.done <- outcome{result: result}
	} else {
		h.news = true
		h.lose(r.ID, ErrInterrupted)
	}
	h.settle(r.ID)
	return true
}

// abandon settles the runs of a runner that was removed, except answers that
// are here already. The caller holds h.mu.
func (h *Hub) abandon(runner string) {
	for id, r := range h.runs {
		if r.Runner == runner && r.result == nil {
			if r.done == nil {
				h.news = true
				h.lose(id, ErrRemoved)
			}
			r.leave(ErrRemoved)
			h.settle(id)
		}
	}
}

// reconcile compares the app's open runs with those of a runner that has just
// connected. The caller holds h.mu.
func (h *Hub) reconcile(link *protocol.Link, runner string, has []string) {
	for _, id := range has {
		if h.runs[id] == nil { // nobody wants it any more
			_ = link.Send(protocol.Message{Type: protocol.Interrupt, RunID: id})
		}
	}
	for id, r := range h.runs {
		if r.Runner != runner && r.result == nil && slices.Contains(has, id) {
			h.adopt(r, runner)
		}
		if r.Runner != runner || r.result != nil {
			continue
		}
		h.news = h.news || r.done == nil
		switch {
		case slices.Contains(has, id):
			r.accepted = true
		case r.done != nil && !r.accepted:
			_ = link.Send(r.message) // it never arrived; the runner knows if it did
		default:
			// It had the run and lost it. Or nobody waits, and a request
			// must not start long after it was made.
			h.finish(r, lost)
			if r.result != nil {
				r.Lost = true
				h.save()
			}
			continue
		}
		if r.Interrupted {
			_ = link.Send(protocol.Message{Type: protocol.Interrupt, RunID: id})
		}
	}
}

// adopt gives a run to a runner that has it under another id, because its
// computer was paired again. Only the runner that got a run knows its id, which
// nobody can guess. The caller holds h.mu.
func (h *Hub) adopt(r *run, runner string) {
	if old := h.runners[r.Runner]; r.Runner == Local || runner == Local || (old != nil && old.link != nil) {
		return
	}
	r.Runner = runner
	if to := h.runners[runner]; to != nil {
		r.RunnerName = to.info.Name
	}
	h.save()
}

func (h *Hub) handle(link *protocol.Link, runner string, m protocol.Message) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return // the runner keeps the result for the next launch
	}
	r := h.runs[m.RunID]
	if r != nil && r.Runner != runner {
		// Another runner's run, unless adopt has taken it.
		h.mu.Unlock()
		return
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
	case protocol.Approval:
		if r != nil && r.result == nil {
			h.ask(r, m)
		}
	case protocol.Finish:
		h.dropApprovals(func(a Approval) bool { return a.Runner == runner && a.RunID == m.RunID })
		if r != nil && r.done != nil && m.Reason == protocol.NotStarted && !r.Interrupted && r.sent < sends {
			// The confirmation makes the runner forget the id first.
			_ = link.Send(protocol.Message{Type: protocol.FinishAck, RunID: m.RunID})
			r.accepted = false
			r.sent++
			_ = link.Send(r.message)
			break
		}
		if r != nil && r.Interrupted && m.Reason == protocol.NotStarted {
			m = protocol.Message{Status: protocol.Interrupted, RunID: m.RunID}
		}
		// A run that is not open was settled before.
		if r == nil || h.finish(r, m) {
			_ = link.Send(protocol.Message{Type: protocol.FinishAck, RunID: m.RunID})
		}
	}
	h.unlock()
	if step != "" {
		h.opt.OnStep(m.RunID, step)
	}
	if delivery != "" {
		h.opt.OnAccept(m.RunID, delivery)
	}
}
