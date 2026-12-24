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
	"github.com/brennanMKE/Shotcaller/internal/protocol"
	"github.com/brennanMKE/Shotcaller/internal/version"
)

const (
	keepConfirmed = 1000 // ids of confirmed runs, so a late repeat does nothing
	maxWaiting    = 16   // messages waiting to be sent in one conversation
)

// Runner runs agents for the app. Runs go on while the connection is down.
type Runner struct {
	cfg      Config
	hide     []string
	stateDir string
	clis     []string

	mu            sync.Mutex
	closed        bool
	link          *protocol.Link // nil while disconnected
	conversations map[conversation]*talk
	saved         map[string]string // conversation → the CLI's session id
	runs          map[string]*run
	order         []string // of runs
	confirmed     []string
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
	result           *protocol.Message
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
	r := &Runner{cfg: cfg, stateDir: stateDir, hide: append(slices.Clone(hide), stateDir),
		conversations: map[conversation]*talk{}, saved: map[string]string{}, runs: map[string]*run{}}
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

func (r *Runner) sessionsFile() string { return filepath.Join(r.stateDir, "sessions.json") }

// Connect keeps a connection to the app until ctx ends. It gives up only when
// trying again can't help.
func (r *Runner) Connect(ctx context.Context, app App) error {
	if err := app.check(); err != nil {
		return err
	}
	const first, longest = 250 * time.Millisecond, 10 * time.Second
	wait := first
	for {
		start := time.Now()
		err := r.connect(ctx, app)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, errRefused) || websocket.CloseStatus(err) == protocol.CloseIncompatible {
			return err
		}
		log.Print("disconnected: ", err)
		if time.Since(start) > time.Minute {
			wait = first
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(wait):
		}
		wait = min(wait*2, longest)
	}
}

var errRefused = errors.New("the app refused this runner's key")

func (r *Runner) connect(ctx context.Context, app App) error {
	dial, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, res, err := websocket.Dial(dial, app.URL, &websocket.DialOptions{HTTPClient: app.Client, HTTPHeader: http.Header{"Authorization": {"Bearer " + app.Key}}})
	if err != nil {
		if res != nil && res.StatusCode == http.StatusUnauthorized {
			return errRefused
		}
		return err
	}
	link := protocol.NewLink(ws, protocol.DefaultTiming)
	defer link.Close()
	defer context.AfterFunc(ctx, link.Close)()

	computer, _ := os.Hostname()
	hello := protocol.Message{Type: protocol.Hello, Version: protocol.Version, Runner: r.cfg.Name,
		Computer: protocol.Clip(computer, protocol.MaxName), Build: protocol.Clip(version.String(), protocol.MaxName),
		OS: goruntime.GOOS + "/" + goruntime.GOARCH, CLIs: r.clis}
	for _, a := range r.cfg.Agents {
		hello.Agents = append(hello.Agents, protocol.Agent{Name: a.Name, CLI: a.CLI, Model: a.Model})
	}
	r.mu.Lock()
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
	defer func() {
		r.mu.Lock()
		if r.link == link {
			r.link = nil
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
		}
	}
}

// report sends where a run stands. The caller holds r.mu.
func (r *Runner) report(link *protocol.Link, run *run) {
	if link == nil {
		return
	}
	if run.result != nil {
		_ = link.Send(*run.result)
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
	if r.closed || slices.Contains(r.confirmed, m.RunID) {
		return
	}
	run := &run{Message: m}
	run.ctx, run.cancel = context.WithCancel(context.Background())
	r.runs[m.RunID] = run
	r.order = append(r.order, m.RunID)
	if len(r.order) > protocol.MaxList {
		r.finish(m.RunID, failed("this computer has too many requests"))
		return
	}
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
	t.session = agent.New(agent.Config{
		CLI: a.CLI, Bin: a.bin, Env: a.env, Model: a.Model, Effort: a.Effort, Workspace: a.Workspace, Access: a.Access,
		Instructions: a.Instructions, Hide: r.hide, Unsandboxed: r.cfg.AllowUnsandboxed,
	}, r.saved[c.String()], agent.Events{Step: r.step, End: r.end}, func(id string) { r.save(c, id) })
	r.conversations[c] = t
	go func() {
		for run := range t.inbox {
			r.start(t, run)
		}
	}()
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
		t.session.Interrupt(run.RunID)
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

func (r *Runner) interrupt(id string) {
	r.mu.Lock()
	run := r.runs[id]
	if run == nil || run.result != nil {
		r.mu.Unlock()
		return
	}
	run.cancel() // if it is still on its way to the agent
	r.mu.Unlock()
	go run.talk.session.Interrupt(id) // can take seconds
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
	m := protocol.Message{Type: protocol.Finish, RunID: id, Status: string(result.Status),
		Spoken: protocol.Clip(result.Spoken, protocol.MaxSpoken), Full: protocol.Clip(result.Full, protocol.MaxFull),
		Error: protocol.Clip(result.Err, protocol.MaxError)}
	if u := result.Usage; u != nil {
		m.Usage = &protocol.Usage{InputTokens: u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens, OutputTokens: u.OutputTokens, CostUSD: u.CostUSD}
	}
	run.result = &m
	r.report(r.link, run)
}

func (r *Runner) confirm(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if run := r.runs[id]; run == nil || run.result == nil {
		return
	}
	delete(r.runs, id)
	r.order = slices.DeleteFunc(r.order, func(o string) bool { return o == id })
	r.confirmed = append(r.confirmed, id)
	if len(r.confirmed) > keepConfirmed {
		r.confirmed = slices.Delete(r.confirmed, 0, len(r.confirmed)-keepConfirmed)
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
	temp := r.sessionsFile() + ".new"
	if err = os.WriteFile(temp, data, 0o600); err == nil {
		err = os.Rename(temp, r.sessionsFile())
	}
	if err != nil {
		log.Print("could not save a session id: ", err)
	}
}

// Close stops every agent.
func (r *Runner) Close() {
	r.mu.Lock()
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
}
