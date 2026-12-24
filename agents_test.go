package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// buildRunner builds the real runner in a new folder.
func buildRunner(t *testing.T) (bin, dir string) {
	t.Helper()
	dir = t.TempDir()
	bin = filepath.Join(dir, "shotcaller-runner")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/shotcaller-runner").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return bin, dir
}

// testAgents builds and starts the real runner with the given settings.
func testAgents(t *testing.T, settings string) *agents {
	t.Helper()
	bin, dir := buildRunner(t)
	if err := os.WriteFile(filepath.Join(dir, "runner.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := startAgents(bin, dir, nil, func() {}, func(string, string) {}, func(string, string) {}, func(string, any) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	return a
}

func waitUntil(t *testing.T, a *agents, what string, ok func(Status) bool) {
	t.Helper()
	for range 1000 {
		if ok(a.status()) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s: got %+v", what, a.status())
}

func TestRunnerProcess(t *testing.T) {
	a := testAgents(t, `{"agents":[{"name":"Elliot","workspace":"/nowhere/at/all"}]}`)
	online := func(s Status) bool { return s.Problem == "" && len(s.Runners) == 1 && s.Runners[0].Online }
	waitUntil(t, a, "online", online)
	if got := a.status().Runners[0].Agents; len(got) != 1 || got[0].Name != "Elliot" {
		t.Errorf("agents %+v", got)
	}
	// The request goes to the other process and its refusal comes back.
	s := &Service{agents: a}
	if _, err := s.Ask(t.Context(), "1", "This computer", "Elliot", "hi"); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("got %v", err)
	}
	if runtime.GOOS == "windows" {
		return // no pkill
	}
	// It comes back after a crash, and the next request reaches it.
	if err := exec.Command("pkill", "-9", "-f", filepath.Dir(a.settings)+"/shotcaller-runner").Run(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, a, "says it stopped", func(s Status) bool { return s.Problem != "" })
	waitUntil(t, a, "online again", online)
	if _, err := s.Ask(t.Context(), "2", "This computer", "Elliot", "hi"); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("after a crash: got %v", err)
	}
}

func TestBrokenRunnerSettings(t *testing.T) {
	a := testAgents(t, `{"agents":[{"name":"Elliot"}]}`)
	waitUntil(t, a, "problem", func(s Status) bool { return strings.Contains(s.Problem, "workspace is missing") })
}
