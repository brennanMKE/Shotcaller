package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Kolonnade/Karyatid/detect"
	"github.com/Kolonnade/Karyatid/runtime"

	"github.com/brennanMKE/Shotcaller/internal/agent"
	"github.com/brennanMKE/Shotcaller/internal/private"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
	"github.com/brennanMKE/Shotcaller/internal/version"
)

const (
	maxWaiting = 16               // messages waiting to be sent in one conversation
	lockWait   = 15 * time.Second // for a runner that is stopping
)

// Runner runs agents for the app. Runs go on while the connection is down, and
// their results stay on disk until the app confirms them.
type Runner struct {
	// OnState, if set before Connect, is told when the connection comes and
	// goes, and why it went.
	OnState func(connected bool, why error)

	cfg      Config
	hide     []string
	stateDir string
	clis     []string
	unlock   func()
	working  sync.WaitGroup // one for each conversation

	mu            sync.Mutex
	closed        bool
	link          *protocol.Link // nil while disconnected
	conversations map[conversation]*talk
	saved         map[string]string // conversation → the CLI's session id
	runs          map[string]*run
	order         []string // of runs
	journal       *journal
	attempt       context.CancelFunc // ends the present connection
	woke          chan struct{}
	approvalWait  time.Duration
}

type conversation struct{ agent, id string }

func (c conversation) String() string { return c.agent + "/" + c.id }

// talk is one conversation: its session and the messages on their way to it.
type talk struct {
	session *agent.Session
	inbox   chan *run
}

type run struct {
	protocol.Message // the request
	ctx              context.Context
	cancel           context.CancelFunc
	talk             *talk
	delivery         string
	stopped          bool // because the person asked
	result           *protocol.Message
	approvals        map[string]*approval // by host
}

// New returns a runner. stateDir keeps session ids. Agents can never read it or
// the paths in hide.
func New(cfg Config, stateDir string, hide []string) (*Runner, error) {
	if err := cfg.check(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	r := &Runner{cfg: cfg, stateDir: stateDir, hide: realPaths(append(slices.Clone(hide), stateDir)),
		conversations: map[conversation]*talk{}, saved: map[string]string{}, runs: map[string]*run{}, woke: make(chan struct{}, 1), approvalWait: protocol.ApprovalWait}
	var err error
	if r.unlock, err = Lock(stateDir, lockWait); err != nil {
		return nil, err
	}
	if err = r.recall(); err != nil {
		r.unlock()
		return nil, err
	}
	for _, cli := range []string{runtime.Claude, runtime.Codex, runtime.OpenCode} {
		if (&detect.Detector{Only: []string{cli}}).Bin(cli) != "" {
			r.clis = append(r.clis, cli)
		}
	}
	if data, err := os.ReadFile(r.sessionsFile()); err == nil {
		_ = json.Unmarshal(data, &r.saved) // without it, conversations start over
	}
	return r, nil
}

// realPaths adds where each path really is. The sandbox compares real paths, so
// a path through a link would hide nothing.
func realPaths(paths []string) []string {
	all := slices.Clone(paths)
	for _, p := range paths {
		rest := ""
		for at := filepath.Clean(p); filepath.IsAbs(at); at = filepath.Dir(at) {
			if real, err := filepath.EvalSymlinks(at); err == nil {
				if real = filepath.Join(real, rest); !slices.Contains(all, real) {
					all = append(all, real)
				}
				break
			}
			rest = filepath.Join(filepath.Base(at), rest) // it may not exist yet
		}
	}
	return all
}

// recall takes up the runs of the runner before this one. Nobody can say how
// far one without a result got, unless its agent never had it.
func (r *Runner) recall() error {
	var err error
	if r.journal, err = openJournal(filepath.Join(r.stateDir, "runs")); err != nil {
		return err
	}
	for _, old := range r.journal.open() {
		if old.Result == nil {
			next := *old
			next.Ended, next.Result = wallClock(), cutShort(old.ID, old.Started)
			if err := r.journal.put(next); err != nil {
				return err
			}
			old = &next
		}
		r.runs[old.ID] = &run{Message: protocol.Message{RunID: old.ID}, cancel: func() {}, result: old.Result}
		r.order = append(r.order, old.ID)
	}
	r.trim()
	return nil
}

// cutShort is the result of a run that the runner's end stopped.
func cutShort(id string, started bool) *protocol.Message {
	if started {
		return unknown(id, "the runner stopped before this was done, and part of it may have been done")
	}
	return notStarted(id, "the runner stopped before the agent began this")
}

func notStarted(id, why string) *protocol.Message {
	return &protocol.Message{Type: protocol.Finish, RunID: id, Status: protocol.Failed, Reason: protocol.NotStarted, Error: why}
}

func unknown(id, why string) *protocol.Message {
	return &protocol.Message{Type: protocol.Finish, RunID: id, Status: protocol.Failed, Reason: protocol.Unknown, Error: why}
}

// trim drops what is over the limits. The caller holds r.mu, or is the only
// one with r.
func (r *Runner) trim() {
	for _, id := range r.journal.old(wallClock()) {
		log.Print("dropped an answer that the app did not fetch")
		r.forget(id)
	}
	r.journal.trim(wallClock())
}

// forget drops a run and keeps its id. The caller holds r.mu.
func (r *Runner) forget(id string) {
	delete(r.runs, id)
	r.order = slices.DeleteFunc(r.order, func(o string) bool { return o == id })
	r.journal.over(id)
}

func (r *Runner) sessionsFile() string { return filepath.Join(r.stateDir, "sessions.json") }

// Connect keeps a connection to the app until ctx ends. It gives up only when
// trying again can't help.
func (r *Runner) Connect(ctx context.Context, app App) error {
	if err := app.check(); err != nil {
		return err
	}
	watch, stop := context.WithCancel(ctx)
	defer stop()
	go onWake(watch, wakeCheck, wallClock, r.reconnect)

	const first, longest = 250 * time.Millisecond, 10 * time.Second
	wait := first
	said := ""
	for {
		start := time.Now()
		attempt, cancel := context.WithCancel(ctx)
		r.mu.Lock()
		r.attempt = cancel
		r.mu.Unlock()
		err := r.connect(attempt, app)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if status := (websocket.CloseError{}); errors.As(err, &status) && status.Code == protocol.CloseIncompatible {
			err = &incompatible{status.Reason}
		}
		r.state(false, err)
		if errors.Is(err, ErrRefused) {
			r.stopAll()
			return err
		}
		if errors.As(err, new(*incompatible)) {
			return err
		}
		if err.Error() != said { // the app can be away for days
			said = err.Error()
			log.Print("disconnected: ", err)
		}
		if time.Since(start) > time.Minute {
			wait = first
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.woke:
			wait = first
			continue
		case <-time.After(vary(wait)):
		}
		wait = min(wait*2, longest)
	}
}

// reconnect starts over at once. After sleep, the old connection is usually
// dead without either side knowing.
func (r *Runner) reconnect() {
	select {
	case r.woke <- struct{}{}:
	default:
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.attempt != nil {
		r.attempt()
	}
}

// incompatible says in the app's words what to update.
type incompatible struct{ why string }

func (e *incompatible) Error() string { return e.why }

func (r *Runner) state(connected bool, why error) {
	if r.OnState != nil {
		r.OnState(connected, why)
	}
}

// ErrRefused means that the app does not know the key.
var ErrRefused = errors.New("the app refused this runner's key")

func (r *Runner) connect(ctx context.Context, app App) error {
	dial, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(dial, app.URL, &websocket.DialOptions{HTTPClient: app.Client, HTTPHeader: http.Header{"Authorization": {"Bearer " + app.Key}}})
	if err != nil {
		if res != nil && res.StatusCode == http.StatusUnauthorized {
			return ErrRefused
		}
		return err
	}
	link := protocol.NewLink(ws, protocol.DefaultTiming)
	defer link.Close()
	defer context.AfterFunc(ctx, link.Close)()

	computer, _ := os.Hostname()
	hello := protocol.Message{Type: protocol.Hello, Version: protocol.Version, Runner: r.cfg.Name,
		Computer: protocol.Clip(computer, protocol.MaxName), Build: protocol.Clip(version.Version, protocol.MaxName),
		OS: goruntime.GOOS + "/" + goruntime.GOARCH, CLIs: r.clis}
	for _, a := range r.cfg.Agents {
		hello.Agents = append(hello.Agents, protocol.Agent{Name: a.Name, CLI: a.CLI, Model: a.Model})
	}
	r.mu.Lock()
	r.trim()
	hello.Runs = slices.Clone(r.order)
	if err := link.Send(hello); err != nil {
		r.mu.Unlock()
		return err
	}
	for _, id := range r.order {
		r.report(link, r.runs[id])
	}
	r.link = link
	r.mu.Unlock()
	r.state(true, nil)
	defer func() {
		r.mu.Lock()
		if r.link == link {
			r.link = nil
			for _, run := range r.runs { // nobody can answer now
				run.refuseAll()
			}
		}
		r.mu.Unlock()
	}()
	for {
		m, err := link.Read(0)
		if err != nil {
			return err
		}
		switch m.Type {
		case protocol.Run:
			r.take(m)
		case protocol.Interrupt:
			r.interrupt(m.RunID)
		case protocol.FinishAck:
			r.confirm(m.RunID)
		case protocol.Decision:
			r.decide(m.RunID, m.ApprovalID, m.Allow)
		}
	}
}

// report sends where a run stands. The caller holds r.mu.
func (r *Runner) report(link *protocol.Link, run *run) {
	if link == nil {
		return
	}
	if run.result != nil {
		if err := link.Send(*run.result); err != nil { // it can never be sent as it is
			log.Print("could not send a result: ", err)
			_ = link.Send(protocol.Message{Type: protocol.Finish, RunID: run.RunID, Status: protocol.Failed, Error: "the answer could not be sent"})
		}
	} else if run.delivery != "" {
		_ = link.Send(protocol.Message{Type: protocol.Accepted, RunID: run.RunID, Delivery: run.delivery})
	}
}

func (r *Runner) take(m protocol.Message) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old := r.runs[m.RunID]; old != nil {
		r.report(r.link, old)
		return
	}
	if r.closed {
		return // the app sends it again to the next runner
	}
	refuse := func(result *protocol.Message) {
		if r.link != nil {
			_ = r.link.Send(*result)
		}
	}
	if r.journal.records[m.RunID] != nil {
		refuse(unknown(m.RunID, "this request was taken before, and its answer is no longer here"))
		return
	}
	if len(r.order) >= protocol.MaxList && !r.dropOldest() {
		refuse(&protocol.Message{Type: protocol.Finish, RunID: m.RunID, Status: protocol.Failed, Error: "this computer has too many requests"})
		return
	}
	if err := r.journal.put(record{ID: m.RunID, Taken: wallClock()}); err != nil {
		log.Print("could not note a request: ", err)
		refuse(&protocol.Message{Type: protocol.Finish, RunID: m.RunID, Status: protocol.Failed, Error: "the runner can't write to its folder, so it did not start"})
		return
	}
	run := &run{Message: m}
	run.ctx, run.cancel = context.WithCancel(context.Background())
	r.runs[m.RunID] = run
	r.order = append(r.order, m.RunID)
	talk, err := r.talk(conversation{m.Agent, m.Conversation})
	if err != nil {
		r.finish(m.RunID, failed(err.Error()))
		return
	}
	run.talk = talk
	select {
	case talk.inbox <- run:
	default:
		r.finish(m.RunID, failed("this conversation has too many requests waiting"))
	}
}

// dropOldest makes room by dropping the oldest result.
func (r *Runner) dropOldest() bool {
	for _, id := range r.order {
		if r.runs[id].result != nil {
			r.forget(id)
			return true
		}
	}
	return false
}

func failed(why string) agent.Result {
	return agent.Result{Status: runtime.StatusFailed, Err: why}
}

// talk finds or starts a conversation. The caller holds r.mu.
func (r *Runner) talk(c conversation) (*talk, error) {
	if t := r.conversations[c]; t != nil {
		return t, nil
	}
	i := slices.IndexFunc(r.cfg.Agents, func(a Agent) bool { return a.Name == c.agent })
	if i < 0 {
		return nil, fmt.Errorf("this computer has no agent named %q", c.agent)
	}
	a := r.cfg.Agents[i]
	t := &talk{inbox: make(chan *run, maxWaiting)}
	var ask func(context.Context, string, string) bool
	if a.Network == NetworkAsk {
		ask = r.approve
	}
	t.session = agent.New(agent.Config{
		CLI: a.CLI, Bin: a.bin, Env: a.env, Model: a.Model, Effort: a.Effort, Workspace: a.Workspace, Access: a.Access,
		Instructions: a.Instructions, Hide: r.hide, Unsandboxed: r.cfg.AllowUnsandboxed, Ask: ask,
	}, r.saved[c.String()], agent.Events{Start: r.begin, Step: r.step, End: r.end}, func(id string) { r.save(c, id) })
	r.conversations[c] = t
	r.working.Go(func() {
		for run := range t.inbox {
			r.start(t, run)
		}
	})
	return t, nil
}

func (r *Runner) start(t *talk, run *run) {
	if run.ctx.Err() != nil {
		r.end(run.RunID, agent.Result{Status: runtime.StatusInterrupted})
		return
	}
	delivery, err := t.session.Send(run.ctx, run.RunID, run.Text)
	if run.ctx.Err() != nil {
		if err != nil {
			r.end(run.RunID, agent.Result{Status: runtime.StatusInterrupted})
			return
		}
		go t.session.Interrupt(run.RunID) // can take seconds
	}
	if err != nil {
		r.end(run.RunID, failed(err.Error()))
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if run.result == nil {
		run.delivery = delivery.String()
		r.report(r.link, run)
	}
}

// begin notes on disk that the agent is about to get a run. After that, even a
// crash can't make it start again.
func (r *Runner) begin(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	run, old := r.runs[id], r.journal.records[id]
	if r.closed || run == nil || run.result != nil || run.stopped || old == nil {
		return errors.New("the request is over")
	}
	next := *old
	next.Started = true
	if err := r.journal.put(next); err != nil {
		log.Print("could not note a request: ", err)
		return errors.New("the runner can't write to its folder, so it did not start")
	}
	return nil
}

func (r *Runner) interrupt(id string) {
	r.mu.Lock()
	run := r.runs[id]
	if run != nil {
		run.refuseAll()
	}
	if run == nil || run.result != nil {
		r.mu.Unlock()
		return
	}
	run.stopped = true
	run.cancel() // if it is still on its way to the agent
	r.mu.Unlock()
	go run.talk.session.Interrupt(id) // can take seconds
}

// stopAll interrupts every run. The app has removed this runner, so nobody
// could stop them or would see their answers.
func (r *Runner) stopAll() {
	r.mu.Lock()
	var open []string
	for _, id := range r.order {
		if r.runs[id].result == nil {
			open = append(open, id)
		}
	}
	r.mu.Unlock()
	slices.Reverse(open) // what waits goes first, so that it doesn't begin
	for _, id := range open {
		r.interrupt(id)
	}
}

func (r *Runner) step(id, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.link != nil && r.runs[id] != nil {
		_ = r.link.Send(protocol.Message{Type: protocol.Step, RunID: id, Text: protocol.Clip(text, protocol.MaxStep)})
	}
}

func (r *Runner) end(id string, result agent.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finish(id, result)
}

// finish keeps a run's result until the app confirms it. The caller holds r.mu.
func (r *Runner) finish(id string, result agent.Result) {
	run := r.runs[id]
	if run == nil || run.result != nil {
		return
	}
	run.cancel()
	run.refuseAll()
	m := protocol.Message{Type: protocol.Finish, RunID: id, Status: string(result.Status),
		Spoken: protocol.Clip(result.Spoken, protocol.MaxSpoken), Full: protocol.Clip(result.Full, protocol.MaxFull),
		Error: protocol.Clip(result.Err, protocol.MaxError)}
	if u := result.Usage; u != nil {
		m.Usage = &protocol.Usage{InputTokens: u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens, OutputTokens: u.OutputTokens, CostUSD: u.CostUSD}
	}
	next := record{ID: id, Taken: wallClock(), Ended: wallClock(), Result: &m}
	if old := r.journal.records[id]; old != nil {
		next.Taken, next.Started = old.Taken, old.Started
	}
	switch {
	case result.Status == runtime.StatusCompleted:
	case run.stopped && (result.Unsent || !next.Started):
		m.Status, m.Error = protocol.Interrupted, ""
	case run.stopped: // also when the CLI had to be ended for it
		m.Status, m.Error = protocol.Interrupted, ""
	case result.Unsent:
		m = *notStarted(id, result.Err)
	case r.closed:
		m = *cutShort(id, next.Started)
	}
	run.result = &m
	if err := r.journal.put(next); err != nil {
		log.Print("could not save an answer, so it is lost if the runner restarts: ", err)
	}
	r.trim()
	r.report(r.link, run)
}

func (r *Runner) confirm(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	run := r.runs[id]
	if run == nil || run.result == nil {
		return
	}
	again := run.result.Reason == protocol.NotStarted
	r.forget(id)
	if again {
		r.journal.remove(id)
	}
}

// save keeps a conversation's session id for the next start of the runner.
func (r *Runner) save(c conversation, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saved[c.String()] == id {
		return
	}
	if id == "" {
		delete(r.saved, c.String())
	} else {
		r.saved[c.String()] = id
	}
	data, err := json.Marshal(r.saved)
	if err != nil {
		return
	}
	if err = private.WriteFile(r.sessionsFile(), data); err != nil {
		log.Print("could not save a session id: ", err)
	}
}

// Close stops every agent and saves how each run ended.
func (r *Runner) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	for _, run := range r.runs {
		run.cancel()
	}
	talks := r.conversations
	r.conversations = map[conversation]*talk{}
	for _, t := range talks {
		close(t.inbox)
	}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range talks {
		wg.Go(t.session.Close)
	}
	wg.Wait()
	r.working.Wait()
	r.unlock()
}
