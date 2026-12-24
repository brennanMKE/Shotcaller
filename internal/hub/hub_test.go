package hub

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	if g := wait(t, got); !errors.Is(g.err, ErrAway) {
		t.Errorf("got %+v", g)
	}
	online(t, h, false)
	if w := h.Waiting(); len(w) != 1 || w[0].State != Away || w[0].Agent != "Elliot" || w[0].RunnerName != "desk" {
		t.Errorf("got %+v", w)
	}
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
	if g := wait(t, lost); !errors.Is(g.err, ErrUnknown) {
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

// Two paired runners and the local one, which all claim the same name.
func TestPairedRunners(t *testing.T) {
	var mu sync.Mutex
	keys := map[string]string{"key-a": "a", "key-b": "b"}
	h, url := setup(t, Options{Identify: func(key string) (string, string, bool) {
		mu.Lock()
		defer mu.Unlock()
		id := keys[key]
		return id, "Runner " + id, id != ""
	}})
	s := httptest.NewServer(h.Paired())
	t.Cleanup(s.Close)
	join := func(url, key string) fakeRunner {
		t.Helper()
		ws, _, err := dial(t, url, http.Header{"Authorization": {"Bearer " + key}})
		if err != nil {
			t.Fatal(err)
		}
		r := fakeRunner{t, protocol.NewLink(ws, protocol.DefaultTiming)}
		t.Cleanup(r.Close)
		r.send(protocol.Message{Type: protocol.Hello, Version: protocol.Version, Runner: "desk"})
		return r
	}
	count := func(n int) {
		t.Helper()
		eventually(t, "runners online", func() bool {
			online := 0
			for _, r := range h.Runners() {
				if r.Online {
					online++
				}
			}
			return online == n
		})
	}
	askOf := func(id, runner string) chan result {
		out := make(chan result, 1)
		go func() {
			a, err := h.Ask(context.Background(), id, runner, "Elliot", "c", "hi")
			out <- result{a, err}
		}()
		return out
	}

	a := join(s.URL, "key-a")
	count(1)
	if g := wait(t, askOf("0", "desk")); !errors.Is(g.err, ErrOffline) { // its claim means nothing
		t.Errorf("got %+v", g)
	}
	local, b := join(url, key), join(s.URL, "key-b")
	count(3)
	if r := h.Runners(); r[0].ID != Local || r[1].Name != "Runner a" || r[2].Name != "Runner b" {
		t.Errorf("got %+v", r)
	}
	askOf("1", "desk")
	local.want(protocol.Run, "1")
	askOf("2", Local)
	local.want(protocol.Run, "2")
	got := askOf("3", "a")
	a.want(protocol.Run, "3")

	// b can't answer for a.
	b.send(protocol.Message{Type: protocol.Finish, RunID: "3", Status: protocol.Completed, Full: "no"})
	// Not confirmed either: it may be the same computer, paired again.
	b.send(protocol.Message{Type: protocol.Finish, RunID: "nobody's", Status: protocol.Completed, Full: "no"})
	b.want(protocol.FinishAck, "nobody's")

	for _, c := range []struct{ url, key string }{{url, "key-a"}, {s.URL, key}, {s.URL, "key-c"}} {
		if _, res, err := dial(t, c.url, http.Header{"Authorization": {"Bearer " + c.key}}); err == nil || res == nil || res.StatusCode != 401 {
			t.Errorf("a key at the wrong place: got %v, %v", res, err)
		}
	}

	// Removing a during a run closes its connection and refuses its key.
	mu.Lock()
	delete(keys, "key-a")
	mu.Unlock()
	h.Remove("a")
	if g := wait(t, got); !errors.Is(g.err, ErrRemoved) {
		t.Errorf("got %+v", g)
	}
	if _, err := a.Read(5 * time.Second); err == nil {
		t.Error("the connection is still open")
	}
	if _, res, err := dial(t, s.URL, http.Header{"Authorization": {"Bearer key-a"}}); err == nil || res == nil || res.StatusCode != 401 {
		t.Errorf("after removal: got %v, %v", res, err)
	}
	count(2)
	if len(h.Runners()) != 2 {
		t.Error("the removed runner is still listed")
	}
}

// Requests go on without Ask, through a lost connection and a new launch of the
// app, and an answer stays with the runner until a person has seen it.
func TestWaiting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "requests.json")
	news := make(chan bool, 100)
	opt := Options{Away: 50 * time.Millisecond, File: file, OnWaiting: func() { news <- true }}
	h, url := setup(t, opt)
	r := connect(t, h, url)
	asks := map[string]chan result{}
	for _, id := range []string{"answered", "failed", "stopped", "gone"} {
		asks[id] = ask(h, id)
		r.want(protocol.Run, id)
	}
	r.Close()
	for id, c := range asks {
		if g := wait(t, c); !errors.Is(g.err, ErrAway) {
			t.Errorf("%s: got %+v", id, g)
		}
	}
	states := func(h *Hub) map[string]string {
		out := map[string]string{}
		for _, w := range h.Waiting() {
			out[w.ID] = w.State
		}
		return out
	}
	expect := func(h *Hub, want map[string]string) {
		t.Helper()
		eventually(t, "states", func() bool { return maps.Equal(states(h), want) })
	}
	expect(h, map[string]string{"answered": Away, "failed": Away, "stopped": Away, "gone": Away})
	if data, _ := os.ReadFile(file); strings.Contains(string(data), `"hi"`) {
		t.Error("the file has the request")
	}

	// The app starts again.
	h.Close()
	h, url = setup(t, opt)
	expect(h, map[string]string{"answered": Away, "failed": Away, "stopped": Away, "gone": Away})
	r = connect(t, h, url, "answered", "failed", "stopped")
	expect(h, map[string]string{"answered": Working, "failed": Working, "stopped": Working, "gone": Unknown}) // not sent again
	finish := protocol.Message{Type: protocol.Finish, RunID: "answered", Status: protocol.Completed, Spoken: "Yes."}
	r.send(finish)
	r.send(protocol.Message{Type: protocol.Finish, RunID: "failed", Status: protocol.Failed, Error: "why"})
	r.send(protocol.Message{Type: protocol.Finish, RunID: "stopped", Status: protocol.Interrupted})
	r.want(protocol.FinishAck, "stopped") // nobody needs to see that, and the others are not confirmed
	expect(h, map[string]string{"answered": Answered, "failed": Failed, "gone": Unknown})
	for _, w := range h.Waiting() {
		if w.ID == "answered" && (w.Answer.Spoken != "Yes." || !w.Answer.Late) || w.ID == "failed" && w.Error != "why" {
			t.Errorf("got %+v", w)
		}
	}

	// It starts again before anyone has looked. The runner still has the answer.
	h.Close()
	h, url = setup(t, opt)
	expect(h, map[string]string{"answered": Away, "failed": Away, "gone": Unknown})
	h.Dismiss("failed") // while its runner is away
	h.Dismiss("gone")
	r = connect(t, h, url, "answered", "failed")
	r.want(protocol.Interrupt, "failed") // nobody wants it, and the runner may still work on it
	r.send(protocol.Message{Type: protocol.Finish, RunID: "failed", Status: protocol.Failed, Error: "why"})
	r.want(protocol.FinishAck, "failed")
	r.send(finish)
	expect(h, map[string]string{"answered": Answered})
	h.Dismiss("answered")
	r.want(protocol.FinishAck, "answered")
	if data, _ := os.ReadFile(file); string(data) != "[]" {
		t.Errorf("left %s", data)
	}
	if len(news) == 0 {
		t.Error("no news")
	}
}

func TestLateAnswer(t *testing.T) {
	for _, late := range []time.Duration{time.Nanosecond, time.Hour} {
		h, url := setup(t, Options{Late: late})
		r := connect(t, h, url)
		got := ask(h, "1")
		r.want(protocol.Run, "1")
		time.Sleep(20 * time.Millisecond)
		r.send(protocol.Message{Type: protocol.Finish, RunID: "1", Status: protocol.Completed})
		if g := wait(t, got); g.err != nil || g.answer.Late != (late < time.Hour) || g.answer.Asked.IsZero() {
			t.Errorf("%v: got %+v", late, g)
		}
	}
}

// A run whose agent never got it is sent again, but not for ever, and not after
// a person stopped it.
func TestNotStarted(t *testing.T) {
	h, url := setup(t, Options{})
	r := connect(t, h, url)
	no := func(id string) {
		r.send(protocol.Message{Type: protocol.Finish, RunID: id, Status: protocol.Failed, Reason: protocol.NotStarted})
		r.want(protocol.FinishAck, id)
	}
	got := ask(h, "1")
	for range sends {
		r.want(protocol.Run, "1")
		no("1")
	}
	if g := wait(t, got); !errors.Is(g.err, ErrNotStarted) {
		t.Errorf("got %+v", g)
	}
	got = ask(h, "2")
	r.want(protocol.Run, "2")
	h.Interrupt("2")
	r.want(protocol.Interrupt, "2")
	no("2")
	if g := wait(t, got); !errors.Is(g.err, ErrInterrupted) {
		t.Errorf("got %+v", g)
	}
}

func TestInterruptBeforeAsk(t *testing.T) {
	h, url := setup(t, Options{})
	connect(t, h, url)
	h.Interrupt("1")
	if g := wait(t, ask(h, "1")); !errors.Is(g.err, ErrInterrupted) {
		t.Errorf("got %+v", g)
	}
}

// The runner refuses its open questions when it loses the connection.
func TestApprovalEndsWithConnection(t *testing.T) {
	h, url := setup(t, Options{})
	old := connect(t, h, url)
	ask(h, "1")
	old.want(protocol.Run, "1")
	old.send(protocol.Message{Type: protocol.Approval, RunID: "1", ApprovalID: "x", Host: "github.com"})
	eventually(t, "question", func() bool { return len(h.Approvals()) == 1 })
	connect(t, h, url, "1") // before the app saw it go
	eventually(t, "no question", func() bool { return len(h.Approvals()) == 0 })
	if h.Decide("x", true) {
		t.Error("allowed a question that nobody waits for")
	}
}

// A computer that is paired again has another id, and still has its requests.
func TestPairedAgain(t *testing.T) {
	h, _ := setup(t, Options{Away: 50 * time.Millisecond, Identify: func(key string) (string, string, bool) { return key, "Runner " + key, true }})
	s := httptest.NewServer(h.Paired())
	t.Cleanup(s.Close)
	join := func(key string, runs ...string) fakeRunner {
		t.Helper()
		ws, _, err := dial(t, s.URL, http.Header{"Authorization": {"Bearer " + key}})
		if err != nil {
			t.Fatal(err)
		}
		r := fakeRunner{t, protocol.NewLink(ws, protocol.DefaultTiming)}
		t.Cleanup(r.Close)
		r.send(protocol.Message{Type: protocol.Hello, Version: protocol.Version, Runner: "desk", Runs: runs})
		eventually(t, "online", func() bool {
			return slices.ContainsFunc(h.Runners(), func(r Runner) bool { return r.ID == key && r.Online })
		})
		return r
	}
	old := join("old")
	got := make(chan result, 1)
	go func() {
		a, err := h.Ask(context.Background(), "1", "old", "Elliot", "c", "hi")
		got <- result{a, err}
	}()
	old.want(protocol.Run, "1")
	join("other", "1") // can't take a request from a runner that is here
	if w := h.Waiting(); len(w) != 0 {
		t.Errorf("got %+v", w)
	}
	old.Close()
	if g := wait(t, got); !errors.Is(g.err, ErrAway) {
		t.Errorf("got %+v", g)
	}
	again := join("new", "1")
	h.Remove("old")
	again.send(protocol.Message{Type: protocol.Finish, RunID: "1", Status: protocol.Completed, Spoken: "Yes."})
	eventually(t, "the answer", func() bool {
		w := h.Waiting()
		return len(w) == 1 && w[0].State == Answered && w[0].RunnerName == "Runner new"
	})
}

// A person stops a request while its runner is away, and closes the app.
func TestStopIsRemembered(t *testing.T) {
	opt := Options{Away: 50 * time.Millisecond, File: filepath.Join(t.TempDir(), "requests.json")}
	h, url := setup(t, opt)
	r := connect(t, h, url)
	got := ask(h, "1")
	r.want(protocol.Run, "1")
	r.Close()
	wait(t, got)
	h.Interrupt("1")
	h.Close()
	h, url = setup(t, opt)
	connect(t, h, url, "1").want(protocol.Interrupt, "1")
}

// The history hears about every request that ends without a result to show.
func TestGone(t *testing.T) {
	gone := make(chan string, 9)
	h, url := setup(t, Options{Away: 50 * time.Millisecond, OnGone: func(id string, why error) { gone <- id + ": " + why.Error() }})
	r := connect(t, h, url)
	asks := map[string]chan result{}
	for _, id := range []string{"stopped", "dismissed", "removed"} {
		asks[id] = ask(h, id)
		r.want(protocol.Run, id)
	}
	r.Close()
	for _, c := range asks {
		wait(t, c)
	}
	want := func(text string) {
		t.Helper()
		select {
		case got := <-gone:
			if got != text {
				t.Errorf("want %q, got %q", text, got)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("never heard %q", text)
		}
	}
	h.Dismiss("dismissed")
	want("dismissed: " + ErrInterrupted.Error())
	r = connect(t, h, url, "stopped", "removed")
	r.send(protocol.Message{Type: protocol.Finish, RunID: "stopped", Status: protocol.Interrupted})
	want("stopped: " + ErrInterrupted.Error())
	h.Remove(Local)
	want("removed: " + ErrRemoved.Error())
	if len(gone) > 0 {
		t.Errorf("and also %q", <-gone)
	}
}
