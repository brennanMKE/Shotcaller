package runner

import (
	"context"
	"crypto/rand"
	"log"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// approval is one question for the person at the app: may the agent reach a
// host? The answer holds until the run ends. No answer, or no app, means no.
type approval struct {
	id      string
	allowed bool
	done    chan struct{} // closed once there is an answer
	timer   *time.Timer
}

func (a *approval) answered() bool {
	select {
	case <-a.done:
		return true
	default:
		return false
	}
}

// maxApprovals bounds what an agent can ask during one run.
const maxApprovals = 20

// approve waits for the person's answer. It is called for every connection an
// agent makes to a host that is not on its list, several at once.
func (r *Runner) approve(ctx context.Context, runID, host string) bool {
	r.mu.Lock()
	run := r.runs[runID]
	if run == nil || run.result != nil || run.stopped || r.link == nil {
		r.mu.Unlock()
		return false
	}
	a := run.approvals[host]
	if a == nil {
		m := protocol.Message{Type: protocol.Approval, RunID: runID, ApprovalID: rand.Text(), Host: host}
		if len(run.approvals) >= maxApprovals || r.link.Send(m) != nil {
			r.mu.Unlock()
			return false
		}
		a = &approval{id: m.ApprovalID, done: make(chan struct{})}
		a.timer = time.AfterFunc(r.approvalWait, func() { r.decide(runID, a.id, false) })
		if run.approvals == nil {
			run.approvals = map[string]*approval{}
		}
		run.approvals[host] = a
	}
	r.mu.Unlock()
	select {
	case <-a.done:
		return a.allowed
	case <-ctx.Done(): // the question stays, for when the agent tries again
		return false
	}
}

// decide takes the person's answer. Only the first one counts.
func (r *Runner) decide(runID, id string, allow bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run := r.runs[runID]
	if run == nil {
		return
	}
	for _, a := range run.approvals {
		if a.id == id && !a.answered() {
			a.timer.Stop()
			a.allowed = allow
			close(a.done)
			log.Printf("access to another host: allowed=%v", allow) // its name could be private
		}
	}
}

// refuseAll answers what is open with no. The caller holds r.mu.
func (run *run) refuseAll() {
	for _, a := range run.approvals {
		if !a.answered() {
			a.timer.Stop()
			close(a.done)
		}
	}
}
