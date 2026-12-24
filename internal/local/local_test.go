package local

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/runner"
)

// This test binary stands in for the runner. It writes a line to the file named
// as its settings for each start, and exits at once unless its key is "stay".
func TestMain(m *testing.M) {
	if os.Getenv("LOCAL_TEST_RUNNER") == "" {
		os.Exit(m.Run())
	}
	in := bufio.NewReader(os.Stdin)
	line, _ := in.ReadBytes('\n')
	var l runner.Launch
	json.Unmarshal(line, &l)
	note := func(s string) {
		f, _ := os.OpenFile(l.Config, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, s)
		f.Close()
	}
	note("start")
	if l.Key != "stay" {
		fmt.Fprintln(os.Stderr, "first\nbad settings")
		os.Exit(1)
	}
	io.Copy(io.Discard, in)
	note("stop")
	os.Exit(0)
}

func lines(path string) []string {
	data, _ := os.ReadFile(path)
	return strings.Fields(string(data))
}

func run(t *testing.T, key string, problem func(string)) (notes string, stop func()) {
	t.Setenv("LOCAL_TEST_RUNNER", "1")
	notes = filepath.Join(t.TempDir(), "notes")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r := &Runner{Bin: os.Args[0], Launch: runner.Launch{Key: key, Config: notes}, OnProblem: problem,
		First: time.Millisecond, Longest: 5 * time.Millisecond}
	go func() { r.Run(ctx); close(done) }()
	return notes, func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("the runner did not stop")
		}
	}
}

func wait(t *testing.T, notes string, n int) {
	t.Helper()
	for range 1000 {
		if len(lines(notes)) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("got %v", lines(notes))
}

func TestStartsAgainAndSaysWhy(t *testing.T) {
	problems := make(chan string, 1000)
	notes, stop := run(t, "crash", func(p string) { problems <- p })
	wait(t, notes, 3)
	stop()
	if p := <-problems; p != "the runner stopped: bad settings" {
		t.Errorf("got %q", p)
	}
}

func TestStopsWithTheApp(t *testing.T) {
	notes, stop := run(t, "stay", func(p string) { t.Errorf("problem %q", p) })
	wait(t, notes, 1)
	stop()
	if got := strings.Join(lines(notes), " "); got != "start stop" {
		t.Errorf("got %q", got)
	}
}

func TestMoveAgent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runner.json")
	if err := MoveAgent(config.Agent{}, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("wrote a file without an agent")
	}
	if err := MoveAgent(config.Agent{Workspace: "/w", Model: "haiku"}, path); err != nil {
		t.Fatal(err)
	}
	if err := MoveAgent(config.Agent{Workspace: "/other"}, path); err != nil {
		t.Fatal(err)
	}
	c, err := runner.LoadConfig(path)
	if err != nil || len(c.Agents) != 1 || c.Agents[0].Workspace != "/w" || c.Agents[0].Model != "haiku" {
		t.Fatalf("got %+v, %v", c, err)
	}
}
