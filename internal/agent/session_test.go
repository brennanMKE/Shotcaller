package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kolonnade/Karyatid/runtime"
)

// The fake agent CLI is this test binary.
func TestMain(m *testing.M) {
	if os.Getenv(runtime.FakeCLIEnv) == "1" {
		os.Exit(runtime.FakeCLI(os.Args[1:], os.Stdin, os.Stdout))
	}
	runtime.RegisterFakes()
	os.Exit(m.Run())
}

type talker struct {
	t       *testing.T
	cfg     Config
	saved   string
	results chan Result
	*Session
}

func newTalker(t *testing.T) *talker {
	k := &talker{t: t, results: make(chan Result, 10), cfg: Config{CLI: runtime.Fake, Bin: os.Args[0], Workspace: t.TempDir(),
		Access: runtime.AccessWorkspace, Env: []string{runtime.FakeStateEnv + "=" + t.TempDir()}, Unsandboxed: true}}
	k.open()
	t.Cleanup(func() { k.Close() })
	return k
}

func (k *talker) open() {
	k.Session = New(k.cfg, k.saved, Events{Start: func(string) error { return nil }, Step: func(string, string) {},
		End: func(_ string, r Result) { k.results <- r }}, func(id string) { k.saved = id })
}

func (k *talker) send(text string) {
	k.t.Helper()
	if _, err := k.Send(context.Background(), text, text); err != nil {
		k.t.Fatal(err)
	}
}

func (k *talker) remembers(what string) {
	k.t.Helper()
	k.send("What word was it?")
	if r := <-k.results; !strings.Contains(r.Full, "pelican") {
		k.t.Errorf("%s: the memory is gone: %+v", what, r)
	}
}

func TestMemorySurvives(t *testing.T) {
	k := newTalker(t)
	k.send("Remember the word pelican.")
	<-k.results

	k.Close()
	k.open()
	k.send("Count slowly from 1 to 500.") // the first turn after a restart
	k.Close()
	<-k.results
	k.open()
	k.remembers("closed during a turn")

	k.Close()
	k.open()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := k.Send(ctx, "x", "x"); err == nil {
		<-k.results
	}
	k.remembers("stopped while the CLI started")

	k.Close()
	k.open()
	k.send("Count slowly from 1 to 500.")
	time.Sleep(200 * time.Millisecond)
	k.Interrupt("Count slowly from 1 to 500.")
	<-k.results
	k.Close()
	k.open()
	k.remembers("stopped by the person")

	// One start fails, perhaps because the CLI is signed out. After two, the
	// saved session may be the reason.
	broken := func() {
		t.Helper()
		k.Session.cfg.Bin = filepath.Join(t.TempDir(), "nothing")
		if _, err := k.Send(context.Background(), "x", "x"); err == nil {
			t.Error("started a CLI that is not there")
		}
		k.Session.cfg.Bin = os.Args[0]
	}
	k.Close()
	k.open()
	broken()
	k.remembers("one start failed")
	k.Close()
	k.open()
	broken()
	broken()
	k.send("What word was it?")
	if r := <-k.results; r.Status != runtime.StatusCompleted || strings.Contains(r.Full, "pelican") {
		t.Errorf("after two failed starts: got %+v", r)
	}
}

func TestRest(t *testing.T) {
	k := newTalker(t)
	k.idle = 200 * time.Millisecond
	k.send("Remember the word pelican.")
	<-k.results
	k.mu.Lock()
	p := k.proc
	k.mu.Unlock()
	select {
	case <-p.gone:
	case <-time.After(10 * time.Second):
		t.Fatal("an idle process goes on")
	}
	k.send("Count slowly from 1 to 100.") // longer than the wait
	if r := <-k.results; r.Status != runtime.StatusCompleted {
		t.Errorf("ended a process at work: %+v", r)
	}
	k.remembers("after a rest")

	// A CLI that never got a message has no session to go on with.
	k = newTalker(t)
	k.idle = 100 * time.Millisecond
	start := k.events.Start
	k.events.Start = func(string) error { return errors.New("no") }
	if _, err := k.Send(context.Background(), "x", "x"); err == nil {
		t.Fatal("want an error")
	}
	k.mu.Lock()
	p = k.proc
	k.mu.Unlock()
	select {
	case <-p.gone:
	case <-time.After(10 * time.Second):
		t.Fatal("a process that never worked goes on")
	}
	k.events.Start = start
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.resume != "" {
		t.Errorf("would go on with %q", k.resume)
	}
}

// slow is a CLI that takes a moment to accept a message.
type slow struct {
	runtime.Runtime
	asked chan struct{}
	deaf  int // stops that it ignores
	end   func()
}

func (s *slow) Send(ctx context.Context, _ runtime.Turn) (runtime.Delivery, error) {
	select {
	case <-ctx.Done():
		return 0, errors.New("gave up")
	case <-time.After(300 * time.Millisecond):
		return runtime.Started, nil
	}
}

func (s *slow) Interrupt(context.Context) error {
	s.asked <- struct{}{}
	if s.deaf--; s.deaf >= 0 {
		return errors.New("no active turn")
	}
	go s.end()
	return nil
}
func (s *slow) Capabilities() runtime.Capabilities { return runtime.Capabilities{} }
func (s *slow) SessionID() string                  { return "" }
func (s *slow) Stop(context.Context) error         { s.end(); return nil }

func TestStopOnTheWay(t *testing.T) {
	for _, deaf := range []int{0, 2, 1000} {
		ended := make(chan Result, 1)
		s := New(Config{}, "", Events{Start: func(string) error { return nil }, End: func(_ string, r Result) { ended <- r }}, func(string) {})
		s.patience = time.Second
		cli := &slow{deaf: deaf, asked: make(chan struct{}, 100)}
		p := &process{Runtime: cli, joined: map[string]string{}, gone: make(chan struct{})}
		cli.end = func() { s.end(p, "1", Result{Status: runtime.StatusInterrupted}) }
		s.proc = p
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		if _, err := s.Send(ctx, "1", "work"); err != nil {
			t.Fatalf("gave up although the CLI has the message: %v", err)
		}
		s.Interrupt("1")
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Errorf("ignores %d stops: the agent goes on", deaf)
		}
		if n := len(cli.asked); deaf < 1000 && n != deaf+1 {
			t.Errorf("asked %d times", n)
		}
	}
}

// late is a CLI that takes a while to take a message.
type late struct {
	slow
	delay   time.Duration
	stopped chan struct{}
	sent    chan string
}

func (l *late) Send(_ context.Context, t runtime.Turn) (runtime.Delivery, error) {
	l.sent <- t.ID
	time.Sleep(l.delay)
	return runtime.Started, nil
}
func (l *late) Interrupt(context.Context) error { l.end(); return nil }
func (l *late) Stop(context.Context) error      { l.stopped <- struct{}{}; return nil }

// The time that a message takes does not count against the turn, and never ends
// the process under the next one.
func TestInterruptAfterSlowSend(t *testing.T) {
	s := New(Config{}, "", Events{Start: func(string) error { return nil }, End: func(string, Result) {}}, func(string) {})
	s.patience = 100 * time.Millisecond
	cli := &late{delay: 500 * time.Millisecond, stopped: make(chan struct{}, 1), sent: make(chan string, 9)}
	p := &process{Runtime: cli, joined: map[string]string{}, gone: make(chan struct{})}
	cli.end = func() { s.end(p, "1", Result{Status: runtime.StatusInterrupted}) }
	s.proc = p
	go s.Send(context.Background(), "1", "one")
	<-cli.sent
	go func() {
		time.Sleep(20 * time.Millisecond)
		s.mu.Lock()
		p.held = append(p.held, runtime.Turn{ID: "2", Text: "two"})
		s.mu.Unlock()
	}()
	time.Sleep(50 * time.Millisecond)
	s.Interrupt("1")
	select {
	case <-cli.stopped:
		s.mu.Lock()
		t.Errorf("process stopped although turn 1 ended on the first ask; running now: %v", p.turns)
		s.mu.Unlock()
	default:
	}
}

// What a turn was allowed to reach is closed before the next turn begins.
func TestAllowedConnectionsEndWithTurn(t *testing.T) {
	var order []string // every entry is made before the next step of the test
	s := New(Config{}, "", Events{Start: func(string) error { return nil }, End: func(id string, _ Result) { order = append(order, "end "+id) }}, func(string) {})
	cli := &late{stopped: make(chan struct{}, 1), sent: make(chan string)}
	p := &process{Runtime: cli, joined: map[string]string{}, gone: make(chan struct{}), forget: func() { order = append(order, "forget") }}
	s.proc = p
	go s.Send(context.Background(), "1", "one")
	<-cli.sent
	if d, err := s.Send(context.Background(), "2", "two"); err != nil || d != runtime.Queued {
		t.Fatal(d, err)
	}
	s.end(p, "1", Result{Status: runtime.StatusCompleted})
	order = append(order, "sent "+<-cli.sent)
	s.end(p, "2", Result{Status: runtime.StatusCompleted})
	s.end(p, "2", Result{Status: runtime.StatusCompleted}) // reported twice
	if got := strings.Join(order, ", "); got != "forget, end 1, sent 2, forget, end 2" {
		t.Error(got)
	}
}

// joins is a CLI whose turn fails while it takes a message for that turn.
type joins struct {
	slow
	fail func()
}

func (j *joins) Capabilities() runtime.Capabilities { return runtime.Capabilities{Steer: true} }
func (j *joins) Send(_ context.Context, t runtime.Turn) (runtime.Delivery, error) {
	if t.ID == "1" {
		return runtime.Started, nil
	}
	j.fail()
	return runtime.Steered, nil
}

func TestJoinsFailedTurn(t *testing.T) {
	got := map[string]Result{}
	s := New(Config{}, "", Events{Start: func(string) error { return nil }, End: func(id string, r Result) { got[id] = r }}, func(string) {})
	cli := &joins{}
	p := &process{Runtime: cli, joined: map[string]string{}, gone: make(chan struct{})}
	cli.fail = func() { s.end(p, "1", Result{Status: runtime.StatusFailed, Err: "why"}) }
	s.proc = p
	for _, id := range []string{"1", "2"} {
		if _, err := s.Send(context.Background(), id, "work"); err != nil {
			t.Fatal(err)
		}
	}
	if got["2"].Status != runtime.StatusFailed || got["2"].Err != "why" {
		t.Errorf("got %+v", got)
	}
}
