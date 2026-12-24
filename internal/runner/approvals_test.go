package runner

import (
	"context"
	"testing"
	"time"

	"github.com/Kolonnade/Karyatid/runtime"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// asking starts a run that takes long, and returns what an agent's connections
// to a host would get.
func asking(t *testing.T) (*rig, func(host string) chan bool, func()) {
	g := newRig(t, fakeAgent(t, runtime.Fake))
	stop := g.start()
	g.ask("1", "Count slowly from 1 to 2000.")
	time.Sleep(300 * time.Millisecond)
	return g, func(host string) chan bool {
		out := make(chan bool, 1)
		go func() { out <- g.runner.approve(context.Background(), "1", host) }()
		return out
	}, stop
}

func (g *rig) question(host string) hub.Approval {
	g.t.Helper()
	for range 500 {
		for _, a := range g.hub.Approvals() {
			if a.Host == host {
				return a
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	g.t.Fatal("no question about ", host)
	return hub.Approval{}
}

func result(t *testing.T, c chan bool, want bool) {
	t.Helper()
	select {
	case got := <-c:
		if got != want {
			t.Errorf("allowed=%v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no answer")
	}
}

func TestApproveAndRefuse(t *testing.T) {
	g, reach, _ := asking(t)
	one, two := reach("github.com"), reach("github.com") // one question for both
	a := g.question("github.com")
	if a.Agent != "Elliot" || a.RunID != "1" || a.Expires.Before(time.Now()) || len(g.hub.Approvals()) != 1 {
		t.Errorf("got %+v", g.hub.Approvals())
	}
	if !g.hub.Decide(a.ID, true) || g.hub.Decide(a.ID, false) {
		t.Error("only the first decision counts")
	}
	result(t, one, true)
	result(t, two, true)
	result(t, reach("github.com"), true) // for the rest of the run

	no := reach("example.com")
	g.hub.Decide(g.question("example.com").ID, false)
	result(t, no, false)
	result(t, reach("example.com"), false)
	if len(g.hub.Approvals()) != 0 {
		t.Error("asked again")
	}
	if g.runner.approve(t.Context(), "another run", "github.com") {
		t.Error("allowed for a run that does not exist")
	}
}

func TestApprovalWithoutAnswer(t *testing.T) {
	t.Run("time out", func(t *testing.T) {
		g, reach, _ := asking(t)
		g.runner.mu.Lock()
		g.runner.approvalWait = 200 * time.Millisecond
		g.runner.mu.Unlock()
		c := reach("github.com")
		a := g.question("github.com")
		result(t, c, false)
		g.hub.Decide(a.ID, true)
		time.Sleep(100 * time.Millisecond)
		result(t, reach("github.com"), false)
	})
	t.Run("disconnect", func(t *testing.T) {
		g, reach, _ := asking(t)
		c := reach("github.com")
		g.question("github.com")
		g.hub.Close()
		result(t, c, false)
		result(t, reach("example.com"), false) // nobody to ask
	})
	t.Run("interrupt", func(t *testing.T) {
		g, reach, _ := asking(t)
		c := reach("github.com")
		g.question("github.com")
		g.hub.Interrupt("1")
		result(t, c, false)
		if len(g.hub.Approvals()) != 0 {
			t.Error("still asking")
		}
	})
}

func TestApprovalLimit(t *testing.T) {
	g, reach, _ := asking(t)
	for i := range maxApprovals {
		reach(string(rune('a'+i)) + ".example")
	}
	g.question("t.example")
	result(t, reach("more.example"), false)
}

func TestApprovalMessage(t *testing.T) {
	for _, host := range []string{"", "a b", "evil\u202ehost", "x\n"} {
		if _, err := protocol.Encode(protocol.Message{Type: protocol.Approval, RunID: "1", ApprovalID: "2", Host: host}); err == nil {
			t.Errorf("%q was taken", host)
		}
	}
}
