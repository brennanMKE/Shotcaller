package runner

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kolonnade/Karyatid/runtime"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// work is what the agent does in these tests: it notes that it ran, and goes on
// until the test lets it finish.
func work(dir string) {
	f, err := os.OpenFile(filepath.Join(dir, "ran"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(1)
	}
	f.WriteString("ran\n")
	f.Close()
	for range 3000 {
		if _, err := os.Stat(filepath.Join(dir, "finish")); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// network is a connection that can fail. It passes bytes to a server.
type network struct {
	socket net.Listener
	target atomic.Value // string
	down   atomic.Bool  // refuses everything
	toApp  atomic.Bool  // loses what the runner sends
	toRun  atomic.Bool  // loses what the app sends
	total  atomic.Int32 // connections made
	mu     sync.Mutex
	open   []net.Conn
}

func newNetwork(t *testing.T) *network {
	t.Helper()
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	n := &network{socket: socket}
	go func() {
		for {
			from, err := socket.Accept()
			if err != nil {
				return
			}
			n.connect(from)
		}
	}()
	t.Cleanup(func() { socket.Close(); n.cut() })
	return n
}

func (n *network) connect(from net.Conn) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.down.Load() {
		from.Close()
		return
	}
	to, err := net.Dial("tcp", n.target.Load().(string))
	if err != nil {
		from.Close()
		return
	}
	n.open = append(n.open, from, to)
	n.total.Add(1)
	go pass(to, from, &n.toApp)
	go pass(from, to, &n.toRun)
}

func pass(to, from net.Conn, lose *atomic.Bool) {
	defer to.Close()
	defer from.Close()
	buf := make([]byte, 32<<10)
	for {
		n, err := from.Read(buf)
		if n > 0 && !lose.Load() {
			if _, err := to.Write(buf[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (n *network) cut() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.down.Store(true)
	for _, c := range n.open {
		c.Close()
	}
	n.open = nil
}

func (n *network) restore() {
	n.toApp.Store(false)
	n.toRun.Store(false)
	n.down.Store(false)
}

// lossy is a rig with such a network between the app and the runner.
type lossy struct {
	*rig
	net  *network
	opt  hub.Options
	work string // folder
}

func newLossy(t *testing.T, away time.Duration) *lossy {
	t.Helper()
	l := &lossy{net: newNetwork(t), work: t.TempDir(), opt: hub.Options{Key: key, Away: away, File: filepath.Join(t.TempDir(), "requests.json")}}
	l.rig = &rig{t: t, state: t.TempDir(), app: App{URL: "ws://" + l.net.socket.Addr().String(), Key: key},
		config: Config{Name: "desk", AllowUnsandboxed: true, Agents: []Agent{fakeAgent(t, runtime.Fake)}}}
	l.launch()
	t.Cleanup(func() { // Windows can't delete a folder that a program works in
		_ = os.WriteFile(filepath.Join(l.work, "finish"), nil, 0o600)
		if goruntime.GOOS == "windows" {
			time.Sleep(time.Second)
		}
	})
	return l
}

// launch starts the app, or starts it again.
func (l *lossy) launch() {
	l.t.Helper()
	if l.hub != nil {
		l.hub.Close()
	}
	h, err := hub.New(l.opt)
	if err != nil {
		l.t.Fatal(err)
	}
	s := httptest.NewServer(h)
	l.t.Cleanup(func() { h.Close(); s.Close() })
	l.hub = h
	l.net.target.Store(s.Listener.Addr().String())
}

func (l *lossy) request() string { return "fake: run " + os.Args[0] + " work " + l.work }

func (l *lossy) ran() int {
	data, _ := os.ReadFile(filepath.Join(l.work, "ran"))
	return bytes.Count(data, []byte("\n"))
}

func (l *lossy) finish() {
	l.t.Helper()
	if err := os.WriteFile(filepath.Join(l.work, "finish"), nil, 0o600); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lossy) until(what string, ok func() bool) {
	l.t.Helper()
	for range 2000 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	l.t.Fatal("never happened: ", what)
}

// open returns how many runs the runner has open, and how many have a result.
func (l *lossy) open() (all, ended int) {
	l.runner.mu.Lock()
	defer l.runner.mu.Unlock()
	for _, r := range l.runner.journal.open() {
		all++
		if r.Result != nil {
			ended++
		}
	}
	return all, ended
}

func TestLostConnection(t *testing.T) {
	started := func(l *lossy) { l.until("started", func() bool { return l.ran() == 1 }) }
	ended := func(l *lossy) { l.until("ended", func() bool { _, n := l.open(); return n == 1 }) }
	pause := func() { time.Sleep(100 * time.Millisecond) }
	nothing := func(*lossy) {}
	for _, c := range []struct {
		name         string
		before, lose func(l *lossy)
	}{
		{"before the request arrives", func(l *lossy) { l.net.toRun.Store(true) }, func(*lossy) { pause() }},
		{"before acceptance arrives", func(l *lossy) { l.net.toApp.Store(true) }, func(l *lossy) { started(l); pause() }},
		{"during work", nothing, func(l *lossy) { started(l); pause() }},
		{"after completion", nothing, func(l *lossy) { started(l); l.net.cut(); l.finish(); ended(l) }},
		{"before confirmation", nothing, func(l *lossy) { started(l); l.net.toRun.Store(true); l.finish(); ended(l); pause() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLossy(t, time.Minute)
			l.start()
			c.before(l)
			got := l.ask("1", l.request())
			c.lose(l)
			l.net.cut()
			l.net.restore()
			started(l)
			l.finish()
			if r := <-got; r.err != nil || r.Full == "" {
				t.Errorf("got %+v", r)
			}
			l.until("confirmed", func() bool { all, _ := l.open(); return all == 0 })
			if l.ran() != 1 || len(l.hub.Waiting()) != 0 {
				t.Errorf("ran %d times, waiting %+v", l.ran(), l.hub.Waiting())
			}
		})
	}
}

// The app is away for longer than it waits, or quits, while the agent works.
func TestAppAwayDuringWork(t *testing.T) {
	for _, quits := range []bool{false, true} {
		l := newLossy(t, 50*time.Millisecond)
		l.start()
		got := l.ask("1", l.request())
		l.until("started", func() bool { return l.ran() == 1 })
		if quits {
			l.net.down.Store(true)
			l.launch()
		}
		l.net.cut()
		if r := <-got; !errors.Is(r.err, hub.ErrAway) && !(quits && errors.Is(r.err, hub.ErrClosing)) {
			t.Errorf("got %+v", r)
		}
		l.finish()
		l.until("ended", func() bool { _, n := l.open(); return n == 1 })
		l.net.restore()
		l.until("answer", func() bool {
			w := l.hub.Waiting()
			return len(w) == 1 && w[0].State == hub.Answered && w[0].Answer.Full != ""
		})
		if all, _ := l.open(); all != 1 {
			t.Error("the runner forgot an answer that nobody has seen")
		}
		l.hub.Dismiss("1")
		l.until("confirmed", func() bool { all, _ := l.open(); return all == 0 })
		if l.ran() != 1 {
			t.Errorf("ran %d times", l.ran())
		}
	}
}

// The runner stops during a run, in an orderly way or in a crash. Nobody can say
// how far the run got, so it does not start again.
func TestRunnerStopsDuringWork(t *testing.T) {
	for _, crash := range []bool{false, true} {
		l := newLossy(t, time.Minute)
		stop := l.start()
		got := l.ask("1", l.request())
		l.until("started", func() bool { return l.ran() == 1 })
		if crash {
			l.net.cut()
		}
		stop()
		if crash { // leave the folder as a crash would have
			if err := l.runner.journal.put(record{ID: "1", Taken: wallClock(), Started: true}); err != nil {
				t.Fatal(err)
			}
			l.net.restore()
		}
		l.start()
		if r := <-got; !errors.Is(r.err, hub.ErrUnknown) {
			t.Errorf("crash %v: got %+v, %v", crash, r, r.err)
		}
		l.until("confirmed", func() bool { all, _ := l.open(); return all == 0 })
		if l.ran() != 1 {
			t.Errorf("ran %d times", l.ran())
		}
	}
}

// A follow-up that was waiting for its turn never reached the agent, so it goes
// to the next runner, once.
func TestRunnerStopsWhileOneWaits(t *testing.T) {
	for _, crash := range []bool{false, true} {
		l := newLossy(t, time.Minute)
		stop := l.start()
		first := l.ask("1", l.request())
		l.until("started", func() bool { return l.ran() == 1 })
		second := l.ask("2", l.request())
		l.until("waiting", func() bool {
			l.runner.mu.Lock()
			defer l.runner.mu.Unlock()
			run := l.runner.runs["2"]
			return run != nil && run.delivery == protocol.Queued
		})
		if crash {
			l.net.cut()
		}
		stop()
		if crash {
			for _, r := range []record{{ID: "1", Taken: wallClock(), Started: true}, {ID: "2", Taken: wallClock()}} {
				if err := l.runner.journal.put(r); err != nil {
					t.Fatal(err)
				}
			}
			l.net.restore()
		}
		l.start()
		if r := <-first; !errors.Is(r.err, hub.ErrUnknown) {
			t.Errorf("crash %v, running: got %v", crash, r.err)
		}
		l.finish()
		if r := <-second; r.err != nil || r.Full == "" {
			t.Errorf("crash %v, waiting: got %+v, %v", crash, r, r.err)
		}
		if l.ran() != 2 { // once each
			t.Errorf("crash %v: ran %d times", crash, l.ran())
		}
		l.until("confirmed", func() bool { all, _ := l.open(); return all == 0 })
	}
}

func TestLimits(t *testing.T) {
	dir := t.TempDir()
	j, err := openJournal(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := wallClock()
	answer := func(size int) *protocol.Message { return &protocol.Message{Full: strings.Repeat("x", size)} }
	day := 24 * time.Hour
	for _, r := range []record{
		{ID: "expired", Taken: now.Add(-9 * day), Ended: now.Add(-8 * day), Result: answer(1)},
		{ID: "big, old", Taken: now.Add(-3 * time.Hour), Ended: now, Result: answer(keepAnswers / 2)},
		{ID: "big, new", Taken: now.Add(-2 * time.Hour), Ended: now, Result: answer(keepAnswers / 2)},
		{ID: "../working", Taken: now.Add(-20 * day)},
		{ID: "new", Taken: now.Add(-time.Hour), Ended: now, Result: answer(1)},
		{ID: "over", Taken: now, Ended: now.Add(-31 * day), Over: true},
	} {
		if err := j.put(r); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(j.old(now), "|"); got != "big, old|expired" {
		t.Errorf("got %q", got)
	}
	j.trim(now)
	os.WriteFile(filepath.Join(dir, "x.json"), []byte("{"), 0o600)
	os.WriteFile(filepath.Join(dir, "y.json.new-1"), nil, 0o600)
	if j, err = openJournal(dir); err != nil || len(j.records) != 5 || j.records["over"] != nil || j.records["../working"] == nil {
		t.Errorf("got %v, %v", j.records, err)
	}
	for i := range keepIDs {
		id := fmt.Sprint(i)
		j.records[id] = &record{ID: id, Ended: now, Over: true}
	}
	j.records["oldest"] = &record{ID: "oldest", Ended: now.Add(-time.Hour), Over: true}
	j.trim(now)
	if j.records["oldest"] != nil {
		t.Error("kept too many ids")
	}
}

// Beyond the most runs that hello may list, old results make room.
func TestTooManyRuns(t *testing.T) {
	r, err := New(Config{}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for i := range protocol.MaxList + 5 {
		r.take(protocol.Message{Type: protocol.Run, RunID: fmt.Sprint(i), Agent: "Nobody", Conversation: "c", Text: "hi"})
	}
	if len(r.order) != protocol.MaxList || len(r.runs) != protocol.MaxList || r.order[0] != "5" {
		t.Errorf("%d runs, %d in order", len(r.runs), len(r.order))
	}
}

func TestOneRunnerPerFolder(t *testing.T) {
	if goruntime.GOOS != "darwin" && goruntime.GOOS != "linux" {
		t.Skip("no lock on this system")
	}
	dir := t.TempDir()
	unlock, err := Lock(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(dir, 0); !errors.Is(err, ErrRunning) {
		t.Errorf("got %v", err)
	}
	unlock()
	if unlock, err = Lock(dir, 0); err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestWake(t *testing.T) {
	var ahead atomic.Int64
	woke := make(chan bool, 10)
	go onWake(t.Context(), time.Millisecond, func() time.Time { return wallClock().Add(time.Duration(ahead.Load())) }, func() { woke <- true })
	select {
	case <-woke:
		t.Fatal("woke without sleeping")
	case <-time.After(100 * time.Millisecond):
	}
	ahead.Store(int64(time.Hour))
	select {
	case <-woke:
	case <-time.After(5 * time.Second):
		t.Fatal("did not notice")
	}
	for range 100 {
		if d := vary(time.Second); d < time.Second/2 || d > time.Second {
			t.Fatalf("got %v", d)
		}
	}
}

// After sleep, a connection is replaced without waiting for it to time out.
func TestReconnectsAfterWaking(t *testing.T) {
	l := newLossy(t, time.Minute)
	l.start()
	before := l.net.total.Load()
	l.runner.reconnect()
	l.until("a new connection", func() bool { return l.net.total.Load() > before })
	l.online(true)
}

// Logs must not have what was said, or keys.
func TestLogs(t *testing.T) {
	var mu sync.Mutex
	var said bytes.Buffer
	log.SetOutput(writer(func(p []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return said.Write(p) }))
	defer log.SetOutput(os.Stderr)
	l := newLossy(t, time.Minute)
	stop := l.start()
	if r := <-l.ask("1", "Remember the word pelican."); r.err != nil {
		t.Fatal(r.err)
	}
	before := l.net.total.Load()
	l.net.cut()
	l.net.restore()
	l.until("a new connection", func() bool { return l.net.total.Load() > before })
	stop()
	mu.Lock()
	defer mu.Unlock()
	if s := said.String(); !strings.Contains(s, "disconnected") || strings.Contains(s, "pelican") || strings.Contains(s, key) {
		t.Errorf("the log says: %s", s)
	}
}

type writer func([]byte) (int, error)

func (w writer) Write(p []byte) (int, error) { return w(p) }

// The app removes the runner while an agent works. Nobody could stop the agent
// from there any more.
func TestRemovedDuringWork(t *testing.T) {
	l := newLossy(t, time.Minute)
	l.start()
	l.ask("1", l.request())
	l.until("started", func() bool { return l.ran() == 1 })
	first := l.hub
	l.opt.Key = "another-key-0123456789"
	l.launch()
	defer func() { l.hub = first }() // for the rig, which waits until its runner is gone
	l.net.cut()
	l.net.restore()
	l.until("stopped", func() bool { _, n := l.open(); return n == 1 })
	if r := l.runner.journal.open()[0].Result; r.Status != protocol.Interrupted {
		t.Errorf("got %+v", r)
	}
}
