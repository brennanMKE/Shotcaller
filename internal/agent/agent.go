// Package agent runs one conversation with one agent CLI through Karyatid,
// inside its sandbox. Only the runner uses it.
package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kolonnade/Karyatid/codexhome"
	"github.com/Kolonnade/Karyatid/confine"
	"github.com/Kolonnade/Karyatid/detect"
	"github.com/Kolonnade/Karyatid/redact"
	"github.com/Kolonnade/Karyatid/runtime"
	"github.com/Kolonnade/Karyatid/usage"
)

const system = `Your user is talking to you by voice, through an app called Shotcaller. Their words come from speech recognition, so expect misheard words, and ask when a mistake would matter.
Start every final reply with a spoken summary in <spoken> tags: one to three short plain sentences in the user's language, with no Markdown, code, paths or links. After the closing tag, write the full answer for the screen, or nothing if the summary says it all.`

// Config is what is fixed for an agent.
type Config struct {
	CLI, Bin     string
	Model        string
	Effort       string
	Workspace    string
	Access       string
	Instructions string
	Hide         []string // paths the agent must never read
	Unsandboxed  bool     // run even without an operating system sandbox
	Env          []string // added to the CLI's scrubbed environment
	// Ask decides whether a turn may reach a host that is not its provider's.
	// Nil means no. It is never called where the sandbox can't filter hosts.
	Ask func(ctx context.Context, id, host string) bool
}

// Result is how a turn ended.
type Result struct {
	Status runtime.Status
	Spoken string
	Full   string
	Err    string
	Usage  *usage.Usage
	// Unsent means that the CLI never got the message.
	Unsent bool
}

// Events receives what happens in a turn. The calls can come from several
// goroutines at once.
type Events struct {
	// Start comes just before the CLI gets a message. If it fails, the CLI
	// does not get it.
	Start func(id string) error
	Step  func(id, text string)
	End   func(id string, r Result) // once for every turn that Send accepted
}

// Session is one conversation. Its process starts with the first turn, and
// starts again after a crash with the same history.
type Session struct {
	cfg    Config
	events Events
	// save keeps the CLI's session id, so a later Session can resume it.
	save func(sessionID string)

	sending sync.Mutex // one Send at a time

	mu      sync.Mutex
	proc    *process
	resume  string
	doubts  int // starts in a row that failed with resume
	stopped bool

	starting atomic.Bool // start holds mu
	idle     time.Duration
	patience time.Duration // with a CLI that ignores a stop
}

// process is one life of the CLI.
type process struct {
	runtime.Runtime
	state   string
	resumed bool
	ended   int       // turns that have ended without failing
	used    time.Time // when a turn last ended
	resting bool      // it was ended from here, and not by a fault
	turns   []string  // sent and not ended, oldest first
	last    struct {  // the turn that ended last
		id     string
		status runtime.Status
		err    string
	}
	joined  map[string]string // steered turn → the turn that has its answer
	held    []runtime.Turn    // waiting for the running turn to end, oldest first
	forget  func()            // closes the connections that a turn was allowed to make
	control sync.Mutex        // held to send or interrupt, so an interrupt can't hit the next turn
	gone    chan struct{}
	took    atomic.Bool // a message was sent to it
}

const (
	sendWait = time.Minute // for the CLI to take a message
	stopWait = 3 * time.Second
	idleWait = 30 * time.Minute // before a process without work ends
)

// New returns a session. resume is an earlier session's id, or empty.
func New(cfg Config, resume string, events Events, save func(string)) *Session {
	return &Session{idle: idleWait, patience: 10 * time.Second, cfg: cfg, resume: resume, events: events, save: save}
}

// Send gives the agent one message. During a turn, the message joins it if the
// CLI can do that, and otherwise waits here, where Interrupt can take it back.
// ctx only bounds starting the CLI.
func (s *Session) Send(ctx context.Context, id, text string) (runtime.Delivery, error) {
	s.sending.Lock()
	defer s.sending.Unlock()
	var p *process
	for {
		var err error
		if p, err = s.start(ctx); err != nil {
			return 0, err
		}
		s.mu.Lock()
		if s.proc == p {
			break
		}
		s.mu.Unlock() // it has just exited
	}
	if len(p.turns) > 0 && !p.Capabilities().Steer {
		p.held = append(p.held, runtime.Turn{ID: id, Text: text})
		s.mu.Unlock()
		return runtime.Queued, nil
	}
	var before string
	if len(p.turns) > 0 {
		before = p.turns[0]
	}
	p.turns = append(p.turns, id) // first, because it can end before Send returns
	s.mu.Unlock()

	delivery, err := s.pass(ctx, p, runtime.Turn{ID: id, Text: text})
	s.mu.Lock()
	switch {
	case err != nil:
		if !p.remove(id) { // the process died, and End has reported it
			err = nil
			delivery = runtime.Started
		}
		s.restLater(p)
	case delivery == runtime.Steered && p.remove(id):
		if len(p.turns) > 0 && p.turns[0] == before {
			p.joined[id] = before
		} else { // the turn it joined has just ended
			r := Result{Status: runtime.StatusCompleted}
			if p.last.id == before {
				r.Status, r.Err = p.last.status, p.last.err
			}
			defer s.events.End(id, r)
		}
	}
	s.mu.Unlock()
	return delivery, err
}

// pass gives the CLI a message.
func (s *Session) pass(ctx context.Context, p *process, turn runtime.Turn) (runtime.Delivery, error) {
	p.control.Lock()
	defer p.control.Unlock()
	if err := s.events.Start(turn.ID); err != nil {
		return 0, err
	}
	// Once a message is on its way, only Interrupt may stop it: giving up here
	// would leave the agent working while everyone thinks that it stopped.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendWait)
	defer cancel()
	p.took.Store(true)
	delivery, err := p.Send(ctx, turn)
	if err != nil && ctx.Err() != nil {
		go p.Stop(context.Background()) // nobody knows what it does now
	}
	return delivery, err
}

func (p *process) remove(id string) bool {
	for i, t := range p.turns {
		if t == id {
			p.turns = append(p.turns[:i:i], p.turns[i+1:]...)
			return true
		}
	}
	return false
}

// next sends the oldest message that waits. The caller holds s.mu.
func (s *Session) next(p *process) {
	if s.stopped || s.proc != p || len(p.turns) > 0 || len(p.held) == 0 {
		return
	}
	turn := p.held[0]
	p.held = p.held[1:]
	p.turns = append(p.turns, turn.ID)
	go func() { // the caller may be reading the events that Send waits for
		if _, err := s.pass(context.Background(), p, turn); err != nil {
			s.end(p, turn.ID, Result{Status: runtime.StatusFailed, Err: clean(err.Error())})
		}
	}()
}

// Interrupt stops the turn id, or takes it back if it is still waiting. A
// message that joined another turn stops that turn. A CLI may ignore a stop, for
// example while a turn begins, so this asks until the turn ends, and at last ends
// the process. The conversation goes on in the next one.
func (s *Session) Interrupt(id string) {
	s.mu.Lock()
	p := s.proc
	if p == nil {
		s.mu.Unlock()
		return
	}
	for i, t := range p.held {
		if t.ID == id {
			p.held = append(p.held[:i:i], p.held[i+1:]...)
			s.mu.Unlock()
			s.events.End(id, Result{Status: runtime.StatusInterrupted})
			return
		}
	}
	s.mu.Unlock()
	for limit := (time.Time{}); ; {
		last := !limit.IsZero() && time.Now().After(limit)
		running, err := s.interrupt(p, id, last)
		if !running || last {
			return
		}
		if limit.IsZero() { // the first try may have waited for a message
			limit = time.Now().Add(s.patience)
		}
		wait := 2 * time.Second // it needs a moment
		if err != nil {
			wait = 200 * time.Millisecond
		}
		select {
		case <-p.gone:
			return
		case <-time.After(wait):
		}
	}
}

// interrupt asks once, or ends the process. It reports false if the turn is over.
// No other turn can start meanwhile, so it never stops the wrong one.
func (s *Session) interrupt(p *process, id string, end bool) (running bool, err error) {
	p.control.Lock()
	defer p.control.Unlock()
	s.mu.Lock()
	_, running = p.joined[id]
	for _, t := range p.turns {
		running = running || t == id
	}
	running = running && !s.stopped
	if running && end {
		p.resting = true
	}
	s.mu.Unlock()
	if !running {
		return false, nil
	}
	if end {
		ctx, cancel := context.WithTimeout(context.Background(), stopWait)
		defer cancel()
		return true, p.Stop(ctx)
	}
	return true, p.interrupt()
}

func (p *process) interrupt() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return p.Interrupt(ctx)
}

// Close interrupts the turn, ends the process and waits for it.
func (s *Session) Close() {
	s.mu.Lock()
	s.stopped = true
	p := s.proc
	s.mu.Unlock()
	if p == nil {
		return
	}
	_ = p.interrupt()
	ctx, cancel := context.WithTimeout(context.Background(), stopWait)
	defer cancel()
	_ = p.Stop(ctx)
	<-p.gone
}

// doubt counts the starts that fail with a saved session. It may be what is
// wrong, so after the second one the agent starts over. After the first it does
// not: perhaps the CLI is only signed out. The caller holds s.mu.
func (s *Session) doubt() {
	if s.doubts++; s.doubts > 1 {
		s.resume, s.doubts = "", 0
	}
}

// follow passes on a process's events until it exits.
func (s *Session) follow(p *process) {
	defer close(p.gone)
	exit := ""
	for e := range p.Events() {
		switch e.Kind {
		case runtime.KindStep:
			if e.Step.Text != "" {
				s.events.Step(e.TurnID, e.Step.Text)
			}
		case runtime.KindTurnEnd:
			s.end(p, e.TurnID, result(e))
		case runtime.KindExited:
			exit = e.Err
		}
	}
	s.mu.Lock()
	// A CLI can have an id and store nothing until its first message.
	if id := p.SessionID(); id != "" && (p.resumed || p.took.Load()) {
		s.resume = id
	}
	if p.resumed && p.ended == 0 && !s.stopped && !p.resting {
		s.doubt()
	}
	if s.proc == p {
		s.proc = nil
	}
	held := p.held
	p.held = nil
	left := append([]string(nil), p.turns...)
	resume := s.resume
	s.mu.Unlock()
	s.save(resume)
	for _, id := range left {
		s.end(p, id, Result{Status: runtime.StatusFailed, Err: clean("the agent stopped unexpectedly: " + exit)})
	}
	for _, t := range held {
		s.events.End(t.ID, Result{Status: runtime.StatusFailed, Err: "the agent stopped before it began this", Unsent: true})
	}
	os.RemoveAll(p.state)
}

func (s *Session) end(p *process, id string, r Result) {
	s.mu.Lock()
	known := p.remove(id)
	if r.Status != runtime.StatusFailed {
		p.ended++
		s.doubts = 0
	}
	var joined []string
	for j, to := range p.joined {
		if to == id {
			joined = append(joined, j)
			delete(p.joined, j)
		}
	}
	if known && p.forget != nil {
		p.forget() // before the next turn begins
	}
	s.next(p)
	if known {
		p.last.id, p.last.status, p.last.err = id, r.Status, r.Err
	}
	s.restLater(p)
	s.mu.Unlock()
	if known {
		if session := p.SessionID(); session != "" {
			s.save(session)
		}
		s.events.End(id, r)
	}
	for _, j := range joined {
		s.events.End(j, Result{Status: r.Status, Err: r.Err})
	}
}

// restLater lets the process rest if nothing comes for a while. The caller holds
// s.mu.
func (s *Session) restLater(p *process) {
	p.used = time.Now()
	time.AfterFunc(s.idle, func() { s.rest(p) })
}

// rest ends a process that has had no work for a while. The next message starts
// another one, which goes on with the same session.
func (s *Session) rest(p *process) {
	s.sending.Lock() // a new message waits until this is done
	defer s.sending.Unlock()
	s.mu.Lock()
	if s.stopped || s.proc != p || len(p.turns)+len(p.held) > 0 || time.Since(p.used) < s.idle {
		s.mu.Unlock()
		return
	}
	p.resting = true
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), stopWait)
	defer cancel()
	_ = p.Stop(ctx)
	<-p.gone
}

func result(e runtime.Event) Result {
	r := Result{Status: e.Status, Usage: e.Usage}
	switch e.Status {
	case runtime.StatusCompleted:
		r.Spoken, r.Full = Split(clean(e.Text))
	case runtime.StatusFailed:
		r.Err = clean(e.Err)
	}
	return r
}

func clean(s string) string {
	s, _ = redact.Redact(s)
	return s
}

// Sandbox returns the operating system's sandbox, or an error that says why
// agents can't run here.
func Sandbox(ctx context.Context) (string, error) {
	mech, err := confine.OuterSandbox(ctx)
	if err != nil {
		return "", fmt.Errorf("this computer has no sandbox, so agents can't run on it: %w", err)
	}
	return mech, nil
}

func (s *Session) start(ctx context.Context) (*process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return nil, errors.New("the runner is stopping")
	}
	if s.proc != nil {
		return s.proc, nil
	}
	s.starting.Store(true)
	defer s.starting.Store(false)
	c := s.cfg
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	work, err := confine.CheckWorkspace(c.Workspace, home)
	if err != nil {
		return nil, err
	}
	mech, err := Sandbox(ctx)
	if err != nil && !c.Unsandboxed {
		return nil, err
	}
	if c.Bin == "" {
		if c.Bin = (&detect.Detector{Only: []string{c.CLI}}).Bin(c.CLI); c.Bin == "" {
			return nil, fmt.Errorf("%s is not installed on this computer", c.CLI)
		}
	}
	newRuntime, ok := runtime.Lookup(c.CLI)
	if !ok {
		return nil, fmt.Errorf("unknown agent CLI %q", c.CLI)
	}
	state, err := os.MkdirTemp("", "shotcaller-")
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(state)
		}
	}()
	if state, err = filepath.EvalSymlinks(state); err != nil { // the sandbox matches real paths
		return nil, err
	}
	env := confine.CleanEnv(os.Environ(), confine.EnvOptions{Runtime: c.CLI, Drop: []string{runtime.DefaultTokenEnv}})
	prompt := system
	if c.Instructions != "" {
		prompt += "\n\n" + c.Instructions
	}
	deny := confine.DenyPatterns(work, home, confine.DefaultWorkspaceDeny())
	spec := runtime.Spec{
		Runtime: c.CLI, Bin: c.Bin, Name: "shotcaller", ClientName: "shotcaller", Model: c.Model, Effort: c.Effort, ResumeID: s.resume,
		Home: home, WorkDir: work, StateDir: state, Access: c.Access, System: prompt,
		Deny: deny, HomeDeny: c.Hide, Env: append(env, c.Env...),
	}
	if c.CLI == runtime.Codex {
		mirror := codexhome.Mirror{Real: codexhome.Dir(home, os.Environ()), Dir: filepath.Join(state, "codex")}
		if err := mirror.Link(); err != nil {
			return nil, err
		}
		spec.CodexHome, spec.CodexEnvHome = mirror.Real, mirror.Dir
	}
	var forget func()
	if mech != "" {
		spec.Outer = true
		sandbox := &confine.Sandbox{
			Mech: mech, Runtime: c.CLI, Home: home, Work: work, Scratch: work, State: state,
			CodexHome: spec.CodexHome, CodexEnvHome: spec.CodexEnvHome,
			Deny: deny, DenyHome: c.Hide, Hosts: confine.ProviderHosts(c.CLI), Keychain: true, Environ: os.Environ(),
		}
		if c.Ask != nil {
			sandbox.Ask = func(ctx context.Context, host string) bool { return s.mayReach(ctx, state, host) }
			forget = sandbox.CloseAsked
		}
		spec.Confine = sandbox
	}
	p := &process{Runtime: newRuntime(), state: state, resumed: s.resume != "", joined: map[string]string{}, gone: make(chan struct{}), forget: forget}
	if err := p.Start(ctx, spec); err != nil {
		if ctx.Err() == nil {
			s.doubt()
		}
		return nil, errors.New(clean(err.Error()))
	}
	keep = true
	s.proc = p
	go s.follow(p)
	return p, nil
}

// mayReach asks about the turn that runs now in the process with this state
// folder. Between turns, and while the process starts, the answer is no. start
// holds s.mu, and the CLI may wait for this answer before it is ready: that is
// why it doesn't wait for the lock.
func (s *Session) mayReach(ctx context.Context, state, host string) bool {
	for !s.mu.TryLock() {
		if s.starting.Load() || ctx.Err() != nil {
			return false
		}
		time.Sleep(time.Millisecond)
	}
	id := ""
	if s.proc != nil && s.proc.state == state && len(s.proc.turns) > 0 {
		id = s.proc.turns[0]
	}
	s.mu.Unlock()
	return id != "" && s.cfg.Ask(ctx, id, host)
}

var (
	spokenTag = regexp.MustCompile(`(?s)<spoken>(.*?)</spoken>`)
	codeBlock = regexp.MustCompile("(?s)```.*?(```|$)")
	link      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	marks     = regexp.MustCompile("(?m)^\\s*(#+|[-*]|>)\\s+|[*`]+")
)

// Split separates the spoken summary from the full answer. Without a summary,
// it cleans up the first paragraph to speak.
func Split(reply string) (spoken, full string) {
	if m := spokenTag.FindStringSubmatch(reply); m != nil && strings.TrimSpace(m[1]) != "" {
		spoken = strings.TrimSpace(m[1])
		full = strings.TrimSpace(spokenTag.ReplaceAllString(reply, ""))
		if full == "" {
			full = spoken
		}
		return spoken, full
	}
	full = strings.TrimSpace(spokenTag.ReplaceAllString(reply, ""))
	plain := link.ReplaceAllString(codeBlock.ReplaceAllString(full, ""), "$1")
	spoken, _, _ = strings.Cut(strings.TrimSpace(marks.ReplaceAllString(plain, "")), "\n\n")
	if spoken == "" {
		spoken = "The answer is on the screen."
	}
	if r := []rune(spoken); len(r) > 500 {
		spoken = string(r[:500])
	}
	return spoken, full
}
