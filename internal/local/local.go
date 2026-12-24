// Package local runs the runner that comes with the app, for agents on this
// computer.
package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/runner"
)

const stopWait = 10 * time.Second // for the runner to stop its agents

// Runner keeps one runner process going.
type Runner struct {
	Bin       string
	Launch    runner.Launch
	OnProblem func(string) // why it is not running; empty once it has started again

	// Delays before starting it again after a crash. Zero gets defaults.
	First, Longest time.Duration
}

// Run starts the runner, and starts it again when it exits, until ctx ends. It
// returns once the process is gone.
func (r *Runner) Run(ctx context.Context) {
	first, longest := r.First, r.Longest
	if first == 0 {
		first = 500 * time.Millisecond
	}
	if longest == 0 {
		longest = 30 * time.Second
	}
	wait := first
	for {
		start := time.Now()
		err := r.once(ctx)
		if ctx.Err() != nil {
			return
		}
		r.OnProblem(err.Error())
		if time.Since(start) > time.Minute {
			wait = first
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, longest)
	}
}

func (r *Runner) once(ctx context.Context) error {
	line, err := json.Marshal(r.Launch)
	if err != nil {
		return err
	}
	cmd := exec.Command(r.Bin)
	hideWindow(cmd)
	var said tail
	cmd.Stderr = &said
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("the runner could not start: %w", err)
	}
	_, _ = stdin.Write(append(line, '\n')) // if it fails, the process says why
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err = <-exited:
	case <-ctx.Done():
		stdin.Close() // asks it to stop
		select {
		case <-exited:
		case <-time.After(stopWait):
			_ = cmd.Process.Kill()
			<-exited
		}
		return ctx.Err()
	}
	if last := said.last(); last != "" {
		return errors.New("the runner stopped: " + last)
	}
	return fmt.Errorf("the runner stopped: %v", err)
}

// tail keeps the end of what a process wrote.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - 4096; extra > 0 {
		t.buf = append([]byte(nil), t.buf[extra:]...)
	}
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := bytes.Split(bytes.TrimSpace(t.buf), []byte("\n"))
	return strings.TrimSpace(string(lines[len(lines)-1]))
}

var _ io.Writer = (*tail)(nil)

// Find returns the runner beside the app's own program.
func Find() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if self, err = filepath.EvalSymlinks(self); err != nil {
		return "", err
	}
	name := "shotcaller-runner"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(filepath.Dir(self), name)
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("the runner is missing: %w", err)
	}
	return bin, nil
}

// MoveAgent writes the agent of an older settings file to the runner's own
// file, unless that exists.
func MoveAgent(old config.Agent, path string) error {
	if old.Workspace == "" {
		return nil
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	data, err := json.MarshalIndent(runner.Config{Agents: []runner.Agent{
		{Name: "Claude", CLI: "claude", Model: old.Model, Workspace: old.Workspace},
	}}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}
