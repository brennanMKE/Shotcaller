package hub

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

const key = "0123456789abcdef"

func setup(t *testing.T, opt Options) (*Hub, string) {
	t.Helper()
	opt.Key = key
	h, err := New(opt)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	t.Cleanup(func() { h.Close(); s.Close() })
	return h, s.URL
}

func dial(t *testing.T, url string, header http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: header})
}

// fakeRunner is a runner that does only what a test tells it to.
type fakeRunner struct {
	t *testing.T
	*protocol.Link
}

func connect(t *testing.T, h *Hub, url string, runs ...string) fakeRunner {
	t.Helper()
	ws, _, err := dial(t, url, http.Header{"Authorization": {"Bearer " + key}})
	if err != nil {
		t.Fatal(err)
	}
	r := fakeRunner{t, protocol.NewLink(ws, protocol.DefaultTiming)}
	t.Cleanup(r.Close)
	r.send(protocol.Message{Type: protocol.Hello, Version: protocol.Version, Runner: "desk",
		Agents: []protocol.Agent{{Name: "Elliot", CLI: "fake"}}, Runs: runs})
	online(t, h, true)
	return r
}

func (r fakeRunner) send(m protocol.Message) {
	r.t.Helper()
	if err := r.Send(m); err != nil {
		r.t.Fatal(err)
	}
}

func (r fakeRunner) want(kind protocol.Type, id string) protocol.Message {
	r.t.Helper()
	m, err := r.Read(5 * time.Second)
	if err != nil || m.Type != kind || m.RunID != id {
		r.t.Fatalf("want %s %s, got %+v, %v", kind, id, m, err)
	}
	return m
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never happened: ", what)
}

func online(t *testing.T, h *Hub, want bool) {
	t.Helper()
	eventually(t, "runner online or offline", func() bool {
		r := h.Runners()
		return len(r) == 1 && r[0].Online == want
	})
}

type result struct {
	answer Answer
	err    error
}

func ask(h *Hub, id string) chan result {
	out := make(chan result, 1)
	go func() {
		a, err := h.Ask(context.Background(), id, "desk", "Elliot", "c", "hi")
		out <- result{a, err}
	}()
	return out
}

func wait(t *testing.T, c chan result) result {
	t.Helper()
	select {
	case r := <-c:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no result")
		return result{}
	}
}

func TestRun(t *testing.T) {
	steps := make(chan string, 2)
	h, url := setup(t, Options{OnAccept: func(id, delivery string) { steps <- id + " " + delivery }, OnStep: func(id, step string) { steps <- id + " " + step }})
	r := connect(t, h, url)
	got := ask(h, "1")
	if m := r.want(protocol.Run, "1"); m.Agent != "Elliot" || m.Text != "hi" || m.Conversation != "c" {
		t.Errorf("got %+v", m)
	}
	r.send(protocol.Message{Type: protocol.Accepted, RunID: "1", Delivery: protocol.Started})
	r.send(protocol.Message{Type: protocol.Step, RunID: "1", Text: "Reading"})
	if s := <-steps; s != "1 started" {
		t.Errorf("delivery %q", s)
	}
	if s := <-steps; s != "1 Reading" {
		t.Errorf("step %q", s)
	}
	finish := protocol.Message{Type: protocol.Finish, RunID: "1", Status: protocol.Completed, Spoken: "Hello.", Full: "**Hello.**"}
	r.send(finish)
	r.want(protocol.FinishAck, "1")
	if g := wait(t, got); g.err != nil || g.answer.Spoken != "Hello." || g.answer.Full != "**Hello.**" {
		t.Errorf("got %+v", g)
	}
	r.send(finish) // a repeat is confirmed and otherwise ignored
	r.want(protocol.FinishAck, "1")
}

func TestInterrupt(t *testing.T) {
	h, url := setup(t, Options{})
	r := connect(t, h, url)
	got := ask(h, "1")
	r.want(protocol.Run, "1")
	h.Interrupt("1")
	r.want(protocol.Interrupt, "1")
	r.send(protocol.Message{Type: protocol.Finish, RunID: "1", Status: protocol.Interrupted})
	if g := wait(t, got); !errors.Is(g.err, ErrInterrupted) {
		t.Errorf("got %+v", g)
	}
}

func TestRefusesConnections(t *testing.T) {
	h, url := setup(t, Options{MaxLinks: 1, HelloWait: 100 * time.Millisecond})
	good := "Bearer " + key
	for _, c := range []struct {
		name   string
		header http.Header
		status int
	}{
		{"no key", http.Header{}, 401},
		{"wrong key", http.Header{"Authorization": {"Bearer wrong"}}, 401},
		{"browser", http.Header{"Authorization": {good}, "Origin": {strings.Replace(url, "127.0.0.1", "localhost", 1)}}, 403},
		{"same origin", http.Header{"Authorization": {good}, "Origin": {url}}, 403},
	} {
		if _, res, err := dial(t, url, c.header); err == nil || res == nil || res.StatusCode != c.status {
			t.Errorf("%s: got %v, %v", c.name, res, err)
		}
	}
	silent, _, err := dial(t, url, http.Header{"Authorization": {good}})
	if err != nil {
		t.Fatal(err)
	}
	if _, res, err := dial(t, url, http.Header{"Authorization": {good}}); err == nil || res == nil || res.StatusCode != 503 {
		t.Errorf("second connection: got %v, %v", res, err)
	}
	if _, _, err := silent.Read(t.Context()); err == nil {
		t.Error("the connection without hello is still open")
	}
	if len(h.Runners()) != 0 {
		t.Error("a runner without hello is listed")
	}
}

func TestOldRunner(t *testing.T) {
	_, url := setup(t, Options{})
	ws, _, err := dial(t, url, http.Header{"Authorization": {"Bearer " + key}})
	if err != nil {
		t.Fatal(err)
	}
	ws.Write(t.Context(), websocket.MessageText, []byte(`{"type":"hello","version":99,"runner":"desk"}`))
	_, _, err = ws.Read(t.Context())
	if websocket.CloseStatus(err) != protocol.CloseIncompatible || !strings.Contains(err.Error(), "version") {
		t.Errorf("got %v", err)
	}
}

func TestOffline(t *testing.T) {
	h, url := setup(t, Options{Away: 50 * time.Millisecond})
	if g := wait(t, ask(h, "0")); !errors.Is(g.err, ErrOffline) {
		t.Errorf("no runner: got %+v", g)
	}
	r := connect(t, h, url)
	got := ask(h, "1")
	r.want(protocol.Run, "1")
	r.Close()
	if g := wait(t, got); g.err == nil || !strings.Contains(g.err.Error(), "offline") {
		t.Errorf("got %+v", g)
	}
	online(t, h, false)
}

func TestSilentRunnerIsOffline(t *testing.T) {
	// The runner's own pings come every 15 seconds, so it seems dead.
	h, url := setup(t, Options{Timing: protocol.Timing{Ping: time.Hour, Dead: 100 * time.Millisecond}})
	connect(t, h, url)
	online(t, h, false)
}

func TestReconnect(t *testing.T) {
	h, url := setup(t, Options{})
	r := connect(t, h, url)
	kept, lost, unseen := ask(h, "kept"), ask(h, "lost"), ask(h, "unseen")
	for range 3 {
		if m, err := r.Read(5 * time.Second); err != nil {
			t.Fatal(err)
		} else if m.RunID != "unseen" {
			r.send(protocol.Message{Type: protocol.Accepted, RunID: m.RunID, Delivery: protocol.Started})
		}
	}
	eventually(t, "accepted", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.runs["kept"].accepted && h.runs["lost"].accepted
	})
	r.Close()
	online(t, h, false)
	h.Interrupt("kept")

	r = connect(t, h, url, "kept")
	if g := wait(t, lost); g.err == nil || !strings.Contains(g.err.Error(), "restarted") {
		t.Errorf("lost: got %+v", g)
	}
	seen := map[string]bool{}
	for range 2 {
		m, err := r.Read(5 * time.Second)
		if err != nil {
			t.Fatal(err)
		}
		seen[string(m.Type)+" "+m.RunID] = true
	}
	if !seen["run unseen"] || !seen["interrupt kept"] {
		t.Errorf("got %v", seen)
	}
	r.send(protocol.Message{Type: protocol.Finish, RunID: "kept", Status: protocol.Interrupted})
	r.send(protocol.Message{Type: protocol.Finish, RunID: "unseen", Status: protocol.Completed, Full: "x"})
	if g := wait(t, kept); !errors.Is(g.err, ErrInterrupted) {
		t.Errorf("kept: got %+v", g)
	}
	if g := wait(t, unseen); g.err != nil {
		t.Errorf("unseen: got %+v", g)
	}
}

func TestCanceledAskInterrupts(t *testing.T) {
	h, url := setup(t, Options{})
	r := connect(t, h, url)
	ctx, cancel := context.WithCancel(context.Background())
	go h.Ask(ctx, "1", "desk", "Elliot", "c", "hi")
	r.want(protocol.Run, "1")
	cancel()
	r.want(protocol.Interrupt, "1")
}
