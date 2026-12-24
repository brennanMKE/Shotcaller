package hub

import (
	"slices"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// Approval is an agent's request to reach a host that its owner has not allowed
// for good. The runner waits for the decision, and refuses without one.
type Approval struct {
	ID         string    `json:"id"`
	RunID      string    `json:"runId"`
	Runner     string    `json:"runner"` // id
	RunnerName string    `json:"runnerName"`
	Agent      string    `json:"agent"`
	Host       string    `json:"host"`
	Expires    time.Time `json:"expires"`
}

// maxApprovals bounds what one runner can put in front of a person.
const maxApprovals = 20

// Approvals lists what waits for a decision, oldest first.
func (h *Hub) Approvals() []Approval {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.approvals)
}

// Decide answers one. It reports false if the runner no longer waits for it.
func (h *Hub) Decide(id string, allow bool) bool {
	h.mu.Lock()
	defer h.unlock()
	i := slices.IndexFunc(h.approvals, func(a Approval) bool { return a.ID == id })
	if i < 0 {
		return false
	}
	a := h.approvals[i]
	h.dropApprovals(func(b Approval) bool { return b.ID == id })
	r := h.runners[a.Runner]
	return r != nil && r.link != nil &&
		r.link.Send(protocol.Message{Type: protocol.Decision, RunID: a.RunID, ApprovalID: a.ID, Allow: allow}) == nil
}

// ask takes a question about one of the runner's own runs. The agent's name
// comes from the run, not from the runner. The caller holds h.mu.
func (h *Hub) ask(r *run, m protocol.Message) {
	waiting := 0
	for _, a := range h.approvals {
		if a.ID == m.ApprovalID {
			return
		}
		if a.Runner == r.Runner {
			waiting++
		}
	}
	if waiting >= maxApprovals || r.interrupted {
		return
	}
	h.approvals = append(h.approvals, Approval{ID: m.ApprovalID, RunID: r.ID, Runner: r.Runner, RunnerName: r.RunnerName,
		Agent: r.Agent, Host: m.Host, Expires: time.Now().Add(h.opt.ApprovalWait)})
	h.newApprovals = true
	time.AfterFunc(h.opt.ApprovalWait, func() {
		h.mu.Lock()
		defer h.unlock()
		h.dropApprovals(func(a Approval) bool { return a.ID == m.ApprovalID })
	})
}

// dropApprovals forgets those that match. The caller holds h.mu.
func (h *Hub) dropApprovals(match func(Approval) bool) {
	before := len(h.approvals)
	h.approvals = slices.DeleteFunc(h.approvals, match)
	h.newApprovals = h.newApprovals || len(h.approvals) != before
}
