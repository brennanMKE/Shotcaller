package runner

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kolonnade/Karyatid/runtime"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

const key = "0123456789abcdef"

// The fake agent CLI is this test binary.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "work" {
		work(os.Args[2])
		os.Exit(0)
	}
	if os.Getenv(runtime.FakeCLIEnv) == "1" {
		os.Exit(runtime.FakeCLI(os.Args[1:], os.Stdin, os.Stdout))
	}
	runtime.RegisterFakes()
	os.Exit(m.Run())
}

type rig struct {
	t      *testing.T
	hub    *hub.Hub
	app    App
	steps  chan string
	config Config
	state  string
	runner *Runner
}

func newRig(t *testing.T, agents ...Agent) *rig {
	t.Helper()
	g := &rig{t: t, steps: make(chan string, 1000), state: t.TempDir(),
		config: Config{Name: "desk", AllowUnsandboxed: true, Agents: agents}}
	h, err := hub.New(hub.Options{Key: key, OnStep: func(id, s string) { g.steps <- id + " " + s }})
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	t.Cleanup(func() { h.Close(); s.Close() })
	g.hub, g.app = h, App{URL: s.URL, Key: key}
	return g
}

func fakeAgent(t *testing.T, cli string) Agent {
	work, sessions := t.TempDir(), t.TempDir()
	return Agent{Name: "Elliot", CLI: cli, Workspace: work, bin: os.Args[0], env: []string{runtime.FakeStateEnv + "=" + sessions}}
}

// start runs a runner until the returned function is called.
func (g *rig) start() (stop func()) {
	g.t.Helper()
	r, err := New(g.config, g.state, nil)
	if err != nil {
		g.t.Fatal(err)
	}
	g.runner = r
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Connect(ctx, g.app) }()
	g.online(true)
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		<-done
		r.Close()
		g.online(false)
	}
	g.t.Cleanup(stop)
	return stop
}

func (g *rig) online(want bool) {
	g.t.Helper()
	for range 1000 {
		if r := g.hub.Runners(); len(r) == 1 && r[0].Online == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	g.t.Fatalf("the runner never became online=%v", want)
}

type reply struct {
	hub.Answer
	err error
}

func (g *rig) ask(id, text string) chan reply {
	out := make(chan reply, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		a, err := g.hub.Ask(ctx, id, "desk", g.config.Agents[0].Name, "c", text)
		out <- reply{a, err}
	}()
	return out
}

func (g *rig) waitFor(id string, text string) {
	g.t.Helper()
	limit := time.After(20 * time.Second)
	for {
		select {
		case s := <-g.steps:
			if strings.HasPrefix(s, id+" ") && strings.Contains(s, text) {
				return
			}
		case <-limit:
			g.t.Fatalf("no step %q for %s", text, id)
		}
	}
}

func TestAnswerAndMemory(t *testing.T) {
	g := newRig(t, fakeAgent(t, runtime.Fake))
	stop := g.start()
	if r := <-g.ask("1", "Remember the word pelican."); r.err != nil || r.Full == "" || r.Usage == nil {
		t.Fatalf("got %+v", r)
	}
	if r := <-g.ask("2", "What word was it?"); r.err != nil || !strings.Contains(r.Spoken, "pelican") {
		t.Fatalf("got %+v", r)
	}
	// Another runner process goes on with the saved session.
	stop()
	g.start()
	if r := <-g.ask("3", "What word was it?"); r.err != nil || !strings.Contains(r.Spoken, "pelican") {
		t.Fatalf("after a restart: got %+v", r)
	}
}

func TestInterruptAndQueue(t *testing.T) {
	g := newRig(t, fakeAgent(t, runtime.Fake))
	g.start()
	if r := <-g.ask("0", "Remember the word pelican."); r.err != nil {
		t.Fatal(r.err)
	}
	first := g.ask("1", "Count slowly from 1 to 500.")
	time.Sleep(300 * time.Millisecond)
	second := g.ask("2", "What word was it?")
	time.Sleep(300 * time.Millisecond)
	third := g.ask("3", "Remember the word heron.")
	time.Sleep(300 * time.Millisecond)
	g.hub.Interrupt("3") // takes it back, and nothing else
	if r := <-third; !errors.Is(r.err, hub.ErrInterrupted) {
		t.Errorf("the one taken back: got %+v", r)
	}
	select {
	case r := <-first:
		t.Fatalf("the running one ended: %+v", r)
	default:
	}
	g.hub.Interrupt("1")
	if r := <-first; !errors.Is(r.err, hub.ErrInterrupted) {
		t.Errorf("the running one: got %+v", r)
	}
	if r := <-second; r.err != nil || !strings.Contains(r.Full, "pelican") {
		t.Errorf("the waiting one: got %+v", r)
	}
	// Stopping everything at once leaves nothing running.
	all := []chan reply{g.ask("4", "Count slowly from 1 to 500."), g.ask("5", "Count slowly from 1 to 500."), g.ask("6", "Count slowly from 1 to 500.")}
	time.Sleep(300 * time.Millisecond)
	for _, id := range []string{"6", "5", "4"} {
		g.hub.Interrupt(id)
	}
	for i, c := range all {
		select {
		case r := <-c:
			if !errors.Is(r.err, hub.ErrInterrupted) {
				t.Errorf("%d: got %+v", i+4, r)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%d is still running", i+4)
		}
	}
}

func TestSecondMessage(t *testing.T) {
	for _, cli := range []string{runtime.Fake, runtime.FakeSteer} {
		g := newRig(t, fakeAgent(t, cli))
		stop := g.start()
		first := g.ask("1", "Count slowly from 1 to 60.")
		time.Sleep(400 * time.Millisecond)
		second := g.ask("2", "Remember the word heron.")
		a, b := <-first, <-second
		if a.err != nil || b.err != nil || a.Full == "" {
			t.Errorf("%s: got %+v and %+v", cli, a, b)
		}
		if steered := b.Full == ""; steered != (cli == runtime.FakeSteer) {
			t.Errorf("%s: second answer %q", cli, b.Full)
		}
		stop()
	}
}

func TestCrashAndResume(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil || goruntime.GOOS == "windows" {
		t.Skip("needs a Unix shell")
	}
	a := fakeAgent(t, runtime.Fake)
	crash := filepath.Join(a.Workspace, "crash.sh")
	if err := os.WriteFile(crash, []byte("kill -9 $PPID\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	g := newRig(t, a)
	g.start()
	if r := <-g.ask("1", "Remember the word pelican."); r.err != nil {
		t.Fatal(r.err)
	}
	// The CLI kills itself during a turn.
	if r := <-g.ask("2", "fake: run sh "+crash); r.err == nil || !strings.Contains(r.err.Error(), "could not finish") {
		t.Fatalf("got %+v", r)
	}
	if r := <-g.ask("3", "What word was it?"); r.err != nil || !strings.Contains(r.Full, "pelican") {
		t.Fatalf("after a crash: got %+v", r)
	}
}

// Messages may be repeated, and a result waits until it is confirmed.
func TestRepeats(t *testing.T) {
	a := fakeAgent(t, runtime.Fake)
	r, err := New(Config{AllowUnsandboxed: true, Agents: []Agent{a}}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	m := protocol.Message{Type: protocol.Run, RunID: "1", Agent: "Elliot", Conversation: "c", Text: "hi"}
	r.take(m)
	r.take(m)
	var first *protocol.Message
	for range 1000 {
		r.mu.Lock()
		first = r.runs["1"].result
		r.mu.Unlock()
		if first != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if first == nil || first.Status != protocol.Completed {
		t.Fatalf("got %+v", first)
	}
	r.take(m)
	r.mu.Lock()
	if r.runs["1"].result != first || len(r.order) != 1 {
		t.Error("a repeat ran again")
	}
	r.mu.Unlock()
	r.confirm("1")
	r.take(m)
	if len(r.runs) != 0 || len(r.order) != 0 {
		t.Error("a repeat of a confirmed run ran again")
	}
}

func TestFailures(t *testing.T) {
	a := fakeAgent(t, runtime.Fake)
	a.Workspace = filepath.Join(a.Workspace, "missing")
	g := newRig(t, a)
	g.start()
	if r := <-g.ask("1", "hi"); r.err == nil || !strings.Contains(r.err.Error(), "not a directory") {
		t.Errorf("missing workspace: got %+v", r)
	}
	if _, err := g.hub.Ask(t.Context(), "2", "desk", "Nobody", "c", "hi"); err == nil || !strings.Contains(err.Error(), "no agent named") {
		t.Errorf("unknown agent: got %v", err)
	}
}

func TestLoadConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runner.json")
	if c, err := LoadConfig(path); err != nil || len(c.Agents) != 0 || c.Name == "" {
		t.Fatalf("missing file: got %+v, %v", c, err)
	}
	for in, want := range map[string]string{
		`{"agents":[{"name":"a","workspace":"/w"}]}`:                               "",
		`{"agents":[{"name":"a","workspace":"/w","acess":"chat"}]}`:                "acess",
		`{"agents":[{"name":"a","workspace":"/w","access":"full"}]}`:               "access must be",
		`{"agents":[{"name":"a","workspace":"/w","cli":"fake"}]}`:                  "cli must be",
		`{"agents":[{"name":"a"}]}`:                                                "workspace is missing",
		`{"agents":[{"name":"a","workspace":"/w"},{"name":"a","workspace":"/w"}]}`: "two agents",
	} {
		os.WriteFile(path, []byte(in), 0o600)
		c, err := LoadConfig(path)
		if want == "" {
			if err != nil || c.Agents[0].CLI != runtime.Claude || c.Agents[0].Access != runtime.AccessWorkspace {
				t.Errorf("%s: got %+v, %v", in, c, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", in, err)
		}
	}
}

// Asks the real CLIs in the sandbox, so it uses the accounts' allowance. Name
// them in SHOTCALLER_LIVE_CLIS, such as "claude:haiku codex".
func TestLive(t *testing.T) {
	list := os.Getenv("SHOTCALLER_LIVE_CLIS")
	if list == "" {
		t.Skip("set SHOTCALLER_LIVE_CLIS to run")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Fields(list) {
		cli, model, _ := strings.Cut(name, ":")
		t.Run(cli, func(t *testing.T) {
			dir, err := os.MkdirTemp(home, "shotcaller-test-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			os.WriteFile(filepath.Join(dir, "note.txt"), []byte("The code word is pelican.\n"), 0o600)
			g := newRig(t, Agent{Name: "Elliot", CLI: cli, Model: model, Workspace: dir})
			g.config.AllowUnsandboxed = false
			g.start()
			for i, q := range []string{"Read note.txt and tell me the code word.", "What was that word again? Do not read the file."} {
				start := time.Now()
				r := <-g.ask(string(rune('1'+i)), q)
				if r.err != nil {
					t.Fatal(r.err)
				}
				t.Logf("%.1f s: spoken %q, full %q", time.Since(start).Seconds(), r.Spoken, r.Full)
				if !strings.Contains(strings.ToLower(r.Spoken), "pelican") {
					t.Error("the answer is wrong")
				}
			}
		})
	}
}

func TestNeverUnencrypted(t *testing.T) {
	r, err := New(Config{}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, url := range []string{"ws://192.0.2.1:1/v1/runner", "ws://localhost.example:1/v1/runner", "wss://192.0.2.1:1/v1/runner"} {
		if err := r.Connect(t.Context(), App{URL: url, Key: key}); !errors.Is(err, errPlain) {
			t.Errorf("%s: got %v", url, err)
		}
	}
}

func TestRealPaths(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(filepath.Join(dir, "real"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "real"), link); err != nil {
		t.Skip(err)
	}
	real, _ := filepath.EvalSymlinks(filepath.Join(dir, "real"))
	got := realPaths([]string{filepath.Join(link, "not", "yet"), ".ssh"})
	if len(got) != 3 || got[1] != ".ssh" || got[2] != filepath.Join(real, "not", "yet") {
		t.Errorf("got %q", got)
	}
}

// A stop at any moment stops the real CLI, and the conversation goes on. The
// agent would write a file at the end of its work.
func TestLiveStop(t *testing.T) {
	list := os.Getenv("SHOTCALLER_LIVE_CLIS")
	if list == "" {
		t.Skip("set SHOTCALLER_LIVE_CLIS to run")
	}
	for _, name := range strings.Fields(list) {
		cli, model, _ := strings.Cut(name, ":")
		t.Run(cli, func(t *testing.T) {
			home, _ := os.UserHomeDir()
			work, err := os.MkdirTemp(home, "shotcaller-test-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(work)
			g := newRig(t, Agent{Name: "Elliot", CLI: cli, Model: model, Workspace: work})
			g.config.AllowUnsandboxed = false
			g.start()
			if r := <-g.ask("first", "Please remember the word pelican. Answer only: yes."); r.err != nil {
				t.Fatal(r.err)
			}
			for i, wait := range []time.Duration{0, 5 * time.Millisecond, 50 * time.Millisecond, 500 * time.Millisecond, 2 * time.Second} {
				id := string(rune('a' + i))
				got := g.ask(id, "Run this shell command and wait for it: sleep 6; touch done-"+id)
				time.Sleep(wait)
				g.hub.Interrupt(id)
				select {
				case r := <-got:
					if !errors.Is(r.err, hub.ErrInterrupted) {
						t.Errorf("after %v: got %+v", wait, r)
					}
				case <-time.After(30 * time.Second):
					t.Fatalf("after %v: still running", wait)
				}
			}
			time.Sleep(12 * time.Second)
			if files, _ := filepath.Glob(filepath.Join(work, "done-*")); len(files) > 0 {
				t.Errorf("the agent went on: %v", files)
			}
			if r := <-g.ask("last", "Which word did I ask you to remember? Answer with the word only."); r.err != nil || !strings.Contains(strings.ToLower(r.Full), "pelican") {
				t.Errorf("the conversation is gone: %+v", r)
			}
		})
	}
}
