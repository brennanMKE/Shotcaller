// Package agent keeps one Claude Code session running on this computer, in
// Karyatid's sandbox, and asks it one thing at a time.
package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kolonnade/Karyatid/confine"
	"github.com/Kolonnade/Karyatid/detect"
	"github.com/Kolonnade/Karyatid/runtime"
)

const system = `Your user is talking to you by voice, through an app called Shotcaller. Their words come from speech recognition, so expect misheard words, and ask when a mistake would matter.
Start every final reply with a spoken summary in <spoken> tags: one to three short plain sentences in the user's language, with no Markdown, code, paths or links. After the closing tag, write the full answer for the screen, or nothing if the summary says it all.`

// Answer is a reply, split into what to say and what to show.
type Answer struct {
	Spoken string `json:"spoken"`
	Full   string `json:"full"`
}

// Agent is one session. The process starts with the first question.
type Agent struct {
	workspace, model string
	hide             []string
	onStep           func(string)

	asking  sync.Mutex // held for a whole turn
	mu      sync.Mutex // guards the fields below
	process runtime.Runtime
	session string
	state   string
	turn    int
}

// New returns an agent that works in the workspace folder. hide are folders it
// must never read. onStep is called with short progress lines.
func New(workspace, model string, hide []string, onStep func(string)) *Agent {
	return &Agent{workspace: workspace, model: model, hide: hide, onStep: onStep}
}

// ErrBusy means the agent is still answering.
var ErrBusy = errors.New("the agent is still working on the last request")

// Ask sends one request and waits for the answer.
func (a *Agent) Ask(ctx context.Context, text string) (Answer, error) {
	if a.workspace == "" {
		return Answer{}, errors.New("no agent is set up: add its workspace folder to the settings file")
	}
	if !a.asking.TryLock() {
		return Answer{}, ErrBusy
	}
	defer a.asking.Unlock()

	process, err := a.start(ctx)
	if err != nil {
		return Answer{}, err
	}
	a.turn++
	id := strconv.Itoa(a.turn)
	if _, err := process.Send(ctx, runtime.Turn{ID: id, Text: text}); err != nil {
		a.drop(process)
		return Answer{}, err
	}
	done := ctx.Done()
	for {
		select {
		case <-done:
			done = nil // keep reading until the turn has ended
			go interrupt(process)
		case e, ok := <-process.Events():
			if !ok || e.Kind == runtime.KindExited {
				a.drop(process)
				return Answer{}, fmt.Errorf("the agent stopped unexpectedly: %s", e.Err)
			}
			if e.Kind == runtime.KindStep && e.Step.Text != "" {
				a.onStep(e.Step.Text)
			}
			if e.Kind != runtime.KindTurnEnd || e.TurnID != id {
				continue
			}
			switch e.Status {
			case runtime.StatusCompleted:
				return Split(e.Text), nil
			case runtime.StatusInterrupted:
				return Answer{}, context.Canceled
			}
			return Answer{}, fmt.Errorf("the agent could not finish: %s", e.Err)
		}
	}
}

// Interrupt stops the current request and keeps the session.
func (a *Agent) Interrupt() {
	a.mu.Lock()
	process := a.process
	a.mu.Unlock()
	if process != nil {
		interrupt(process)
	}
}

// Close ends the process.
func (a *Agent) Close() {
	a.mu.Lock()
	process := a.process
	a.mu.Unlock()
	if process == nil {
		return
	}
	interrupt(process)
	a.drop(process)
}

func interrupt(process runtime.Runtime) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = process.Interrupt(ctx)
}

// drop stops a process. The next question resumes its session in a new one.
func (a *Agent) drop(process runtime.Runtime) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.process != process {
		return
	}
	a.session = process.SessionID()
	a.process = nil
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		for range process.Events() { // Stop needs its events read
		}
	}()
	_ = process.Stop(ctx)
	os.RemoveAll(a.state)
}

func (a *Agent) start(ctx context.Context) (runtime.Runtime, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.process != nil {
		return a.process, nil
	}
	mech, err := confine.OuterSandbox(ctx)
	if err != nil {
		return nil, fmt.Errorf("this computer has no sandbox, so agents can't run on it: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	work, err := confine.CheckWorkspace(a.workspace, home)
	if err != nil {
		return nil, err
	}
	bin := (&detect.Detector{Only: []string{runtime.Claude}}).Bin(runtime.Claude)
	if bin == "" {
		return nil, errors.New("Claude Code is not installed on this computer")
	}
	newRuntime, ok := runtime.Lookup(runtime.Claude)
	if !ok {
		return nil, errors.New("Karyatid has no Claude Code adapter")
	}
	state, err := os.MkdirTemp("", "shotcaller-")
	if err != nil {
		return nil, err
	}
	if state, err = filepath.EvalSymlinks(state); err != nil { // the sandbox matches real paths
		return nil, err
	}
	deny := confine.DenyPatterns(work, home, confine.DefaultWorkspaceDeny())
	process := newRuntime()
	err = process.Start(ctx, runtime.Spec{
		Runtime: runtime.Claude, Bin: bin, Name: "shotcaller", Model: a.model, ResumeID: a.session,
		Home: home, WorkDir: work, StateDir: state, Access: runtime.AccessWorkspace, System: system,
		Deny: deny, HomeDeny: a.hide, Outer: true,
		Env: confine.CleanEnv(os.Environ(), confine.EnvOptions{Runtime: runtime.Claude, Drop: []string{runtime.DefaultTokenEnv}}),
		Confine: &confine.Sandbox{
			Mech: mech, Runtime: runtime.Claude, Home: home, Work: work, Scratch: work, State: state,
			Deny: deny, DenyHome: a.hide, Hosts: confine.ProviderHosts(runtime.Claude), Keychain: true, Environ: os.Environ(),
		},
	})
	if err != nil {
		os.RemoveAll(state)
		return nil, err
	}
	a.process, a.state = process, state
	return process, nil
}

var (
	spokenTag = regexp.MustCompile(`(?s)<spoken>(.*?)</spoken>`)
	codeBlock = regexp.MustCompile("(?s)```.*?(```|$)")
	link      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	marks     = regexp.MustCompile("(?m)^\\s*(#+|[-*]|>)\\s+|[*`]+")
)

// Split separates the spoken summary from the full answer. Without a summary,
// it cleans up the first paragraph to speak.
func Split(reply string) Answer {
	if m := spokenTag.FindStringSubmatch(reply); m != nil && strings.TrimSpace(m[1]) != "" {
		spoken := strings.TrimSpace(m[1])
		full := strings.TrimSpace(spokenTag.ReplaceAllString(reply, ""))
		if full == "" {
			full = spoken
		}
		return Answer{Spoken: spoken, Full: full}
	}
	full := strings.TrimSpace(spokenTag.ReplaceAllString(reply, ""))
	plain := link.ReplaceAllString(codeBlock.ReplaceAllString(full, ""), "$1")
	first, _, _ := strings.Cut(strings.TrimSpace(marks.ReplaceAllString(plain, "")), "\n\n")
	if first == "" {
		first = "The answer is on the screen."
	}
	if r := []rune(first); len(r) > 500 {
		first = string(r[:500])
	}
	return Answer{Spoken: first, Full: full}
}
