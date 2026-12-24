// Package setup installs the speech servers on this Mac. Each server has a
// program that installs itself; this package runs them, adds up their progress
// and makes a token for the app.
package setup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Program is a server's own program, which came with the app.
type Program struct {
	Kind string // earshot or mouthpiece
	Path string
}

// Step is a part of an installation. Bytes are what is left to download.
type Step struct {
	ID    string `json:"id"`
	Bytes int64  `json:"bytes"`
}

// line is one line that a program writes. Unknown events and fields are ignored.
type line struct {
	Event   string `json:"event"`
	Steps   []Step `json:"steps"`
	Step    string `json:"step"`
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	URL     string `json:"url"`
	Version string `json:"version"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error is why a program could not install its server.
type Error struct {
	Kind    string
	Code    string // offline, disk_full, port_in_use, unsupported, checksum or failed
	Message string
}

func (e *Error) Error() string { return e.Message }

// Server is how far one server is.
type Server struct {
	Kind  string `json:"kind"`
	Step  string `json:"step"`
	State string `json:"state"` // waiting, running, done or failed
}

// Progress is how far the whole installation is.
type Progress struct {
	State   string   `json:"state"` // running, done, failed or stopped
	Servers []Server `json:"servers"`
	Done    int64    `json:"done"`
	Total   int64    `json:"total"`
	Seconds int      `json:"seconds"` // about how long it still takes, or -1
	Code    string   `json:"code"`
	Problem string   `json:"problem"`
}

// Result is where an installed server answers.
type Result struct {
	URL       string
	TokenFile string
}

// TokenFile is where Install keeps the token for a server.
func TokenFile(dir, kind string) string { return filepath.Join(dir, kind+".local.token") }

// run starts a program and calls each for every line it writes.
func (p Program) run(ctx context.Context, each func(line), args ...string) error {
	cmd := exec.CommandContext(ctx, p.Path, args...)
	cmd.Dir = os.TempDir()
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 90 * time.Second // it can have to put an older server back first
	notes := &tail{}
	cmd.Stderr = notes
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return &Error{p.Kind, "failed", err.Error()}
	}
	var failure *Error
	lines := bufio.NewScanner(out)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var l line
		if json.Unmarshal(lines.Bytes(), &l) != nil {
			continue
		}
		if l.Event == "error" {
			failure = &Error{p.Kind, l.Code, l.Message}
			continue
		}
		if each != nil {
			each(l)
		}
	}
	err = cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case failure != nil:
		return failure
	case err != nil:
		return &Error{p.Kind, "failed", strings.TrimSpace(err.Error() + ". " + notes.String())}
	}
	return nil
}

// tail keeps the end of what is written to it.
type tail struct{ data []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if extra := len(t.data) - 500; extra > 0 {
		t.data = bytes.Clone(t.data[extra:])
	}
	return len(p), nil
}

func (t *tail) String() string { return strings.ToValidUTF8(string(t.data), "") }

// Plan says how much each server still has to download. It changes nothing.
func Plan(ctx context.Context, programs []Program) (map[string][]Step, error) {
	out := map[string][]Step{}
	for _, p := range programs {
		planned := false
		err := p.run(ctx, func(l line) {
			if l.Event == "plan" {
				out[p.Kind], planned = l.Steps, true
			}
		}, "setup", "--plan", "--json")
		if err != nil {
			return nil, err
		}
		if !planned {
			return nil, &Error{p.Kind, "failed", "the installer gave no plan"}
		}
	}
	return out, nil
}

// starting is how long a server takes to start, after everything is there. It
// has to read its model.
const starting = 25 * time.Second

// tracker adds up the progress of all servers.
type tracker struct {
	mu       sync.Mutex
	now      func() time.Time
	tell     func(Progress)
	servers  []Server
	steps    []map[string]*[2]int64 // by server and step: done and total
	rate     rate
	lastTold time.Time
}

func newTracker(programs []Program, tell func(Progress)) *tracker {
	t := &tracker{now: time.Now, tell: tell}
	for _, p := range programs {
		t.servers = append(t.servers, Server{Kind: p.Kind, State: "waiting"})
		t.steps = append(t.steps, map[string]*[2]int64{})
	}
	return t
}

func (t *tracker) handle(i int, l line) {
	t.mu.Lock()
	defer t.mu.Unlock()
	at := func(id string) *[2]int64 {
		if t.steps[i][id] == nil {
			t.steps[i][id] = new([2]int64)
		}
		return t.steps[i][id]
	}
	changed := false
	switch l.Event {
	case "plan":
		for _, s := range l.Steps {
			at(s.ID)[1] = max(s.Bytes, 0)
		}
		changed = true
	case "progress":
		changed = t.servers[i].Step != l.Step
		t.servers[i].Step = l.Step
		// A step can count from what an earlier attempt left.
		s := at(l.Step)
		s[1] = max(l.Total, 0)
		s[0] = min(max(l.Done, 0), s[1])
	default:
		return
	}
	t.report("running", changed)
}

func (t *tracker) state(i int, state string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.servers[i].State = state
	if state == "done" {
		for _, s := range t.steps[i] {
			s[0] = s[1]
		}
	}
	t.report("running", true)
}

func (t *tracker) progress(state string) Progress {
	p := Progress{State: state, Servers: append([]Server{}, t.servers...), Seconds: -1}
	left := 0
	for i, steps := range t.steps {
		for _, s := range steps {
			p.Done += s[0]
			p.Total += s[1]
		}
		if t.servers[i].State != "done" {
			left++
		}
	}
	if seconds, ok := t.rate.left(t.now(), p.Done, p.Total); ok {
		p.Seconds = int((seconds + time.Duration(min(left, 1))*starting).Seconds())
	}
	return p
}

// report tells the page at most four times a second, unless something other
// than the count has changed.
func (t *tracker) report(state string, now bool) {
	if at := t.now(); now || at.Sub(t.lastTold) >= 250*time.Millisecond {
		t.lastTold = at
		t.tell(t.progress(state))
	}
}

// rate guesses how long a download still takes from the last half minute.
type rate struct {
	marks []mark
}

type mark struct {
	at   time.Time
	done int64
}

func (r *rate) left(now time.Time, done, total int64) (time.Duration, bool) {
	if n := len(r.marks); n > 0 && done < r.marks[n-1].done {
		r.marks = nil // it began to count again
	}
	if n := len(r.marks); n == 0 || now.Sub(r.marks[n-1].at) >= time.Second {
		r.marks = append(r.marks, mark{now, done})
	}
	for len(r.marks) > 2 && now.Sub(r.marks[0].at) > 30*time.Second {
		r.marks = r.marks[1:]
	}
	if done >= total {
		return 0, total > 0
	}
	first := r.marks[0]
	took, got := now.Sub(first.at), done-first.done
	if took < 3*time.Second || got <= 0 {
		return 0, false
	}
	return time.Duration(float64(total-done) / float64(got) * float64(took)), true
}

// Install installs the servers at the same time, and makes a token for each. The
// token has the given name at the server and is kept in dir. accepts says
// whether a server takes the token in a file. tell gets the progress, one call
// at a time.
func Install(ctx context.Context, programs []Program, dir, name string, accepts func(kind string, r Result) bool, tell func(Progress)) (map[string]Result, error) {
	t := newTracker(programs, tell)
	results := make([]Result, len(programs))
	errs := make([]error, len(programs))
	var wait sync.WaitGroup
	for i, p := range programs {
		wait.Go(func() {
			t.state(i, "running")
			errs[i] = p.setup(ctx, func(l line) {
				if l.Event == "done" {
					results[i].URL = l.URL
				}
				t.handle(i, l)
			})
			if errs[i] == nil && results[i].URL == "" {
				errs[i] = &Error{p.Kind, "failed", "the installer ended without saying where the server is"}
			}
			if errs[i] == nil {
				results[i].TokenFile = TokenFile(dir, p.Kind)
				errs[i] = p.token(ctx, name, results[i], accepts)
			}
			if errs[i] != nil {
				t.state(i, "failed")
				return
			}
			t.state(i, "done")
		})
	}
	wait.Wait()
	out := map[string]Result{}
	for i, p := range programs {
		if errs[i] == nil {
			out[p.Kind] = results[i]
		}
	}
	return out, errors.Join(errs...)
}

// again is how long to wait for another setup of the same server.
var again = 2 * time.Second

// setup installs the server. When the app was ended in the middle, its setup
// goes on alone, so this waits for that one.
func (p Program) setup(ctx context.Context, each func(line)) error {
	for {
		err := p.run(ctx, each, "setup", "--json")
		var e *Error
		if !errors.As(err, &e) || e.Code != "busy" {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(again):
		}
	}
}

// token makes a token, unless the one from an earlier installation still works.
func (p Program) token(ctx context.Context, name string, r Result, accepts func(string, Result) bool) error {
	if _, err := os.Stat(r.TokenFile); err == nil {
		if accepts(p.Kind, r) {
			return nil
		}
		if err := os.Remove(r.TokenFile); err != nil {
			return err
		}
	}
	// The name is only this app's. A token whose file is gone is of no use.
	_ = p.run(ctx, nil, "token", "revoke", name)
	if err := p.run(ctx, nil, "token", "create", name, "--output", r.TokenFile); err != nil {
		return fmt.Errorf("a token could not be made: %w", err)
	}
	if !accepts(p.Kind, r) {
		return &Error{p.Kind, "failed", "the server does not accept its new token"}
	}
	return nil
}

// Remove stops the servers and removes them, with their models and tokens.
func Remove(ctx context.Context, programs []Program) error {
	var errs []error
	for _, p := range programs {
		errs = append(errs, p.run(ctx, nil, "setup", "--remove", "--model", "--tokens", "--json"))
	}
	return errors.Join(errs...)
}
