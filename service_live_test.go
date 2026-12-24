package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/listener"
)

// Follows docs/runner.md with the real programs: it pairs over a network
// address, installs the login service, restarts it and removes it. Only for
// computers that are thrown away afterwards, such as CI's.
func TestLiveService(t *testing.T) {
	if os.Getenv("SHOTCALLER_LIVE_SERVICE") == "" || os.Getenv("CI") == "" {
		t.Skip("only for CI, with SHOTCALLER_LIVE_SERVICE=1")
	}
	a := testAgents(t, `{"agents":[]}`)
	s := &Service{agents: a}
	address := ""
	for _, c := range s.RunnerListener().Addresses {
		if c.Kind == listener.Private || c.Kind == listener.Public {
			address = c.Address
			break
		}
	}
	if address == "" {
		t.Fatalf("no network address in %+v", s.RunnerListener().Addresses)
	}
	if err := s.SetRunnerListener(address, 0, false); err != nil {
		t.Fatal(err)
	}
	code, err := s.NewPairingCode()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	settings := `{"agents":[{"name":"Elliot","workspace":"/nowhere/at/all"}]}`
	if err := os.WriteFile(filepath.Join(dir, "runner.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	command := func(in string, args ...string) string {
		t.Helper()
		c := exec.Command(filepath.Join(filepath.Dir(a.settings), "shotcaller-runner"), append(args, "--dir", dir)...)
		c.Stdin = strings.NewReader(in)
		out, err := c.CombinedOutput()
		if err != nil {
			log, _ := os.ReadFile(filepath.Join(dir, "runner.log"))
			t.Fatalf("%v: %v: %s\nlog: %s", args, err, out, log)
		}
		return string(out)
	}
	command(code.Text+"\n", "pair", "--name", "clean")
	command("", "install")
	removed := false
	t.Cleanup(func() {
		if !removed {
			command("", "remove")
		}
	})
	id := s.PairedRunners()[0].ID
	online := func(want bool) func(Status) bool {
		return func(st Status) bool {
			for _, r := range st.Runners {
				if r.ID == id {
					return r.Online == want
				}
			}
			return !want
		}
	}
	ask := func(request string) {
		t.Helper()
		if _, err := s.Ask(t.Context(), request, id, "Elliot", "hi"); err == nil || !strings.Contains(err.Error(), "not a directory") {
			t.Errorf("%s: got %v", request, err)
		}
	}
	waitUntil(t, a, "connected", online(true))
	ask("1")
	t.Log(command("", "status"))
	before := s.PairedRunners()[0].LastConnected
	command("", "restart")
	waitUntil(t, a, "connected again", func(st Status) bool {
		return online(true)(st) && s.PairedRunners()[0].LastConnected.After(before)
	})
	ask("2")
	command("", "remove")
	removed = true
	waitUntil(t, a, "gone", online(false))
}
