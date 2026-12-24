package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/runner"
)

// Pairs a runner through the methods that the page uses, over TLS, asks it
// something, and removes it.
func TestPairedRunner(t *testing.T) {
	a := testAgents(t, `{"agents":[]}`)
	s := &Service{agents: a}
	if _, err := s.NewPairingCode(); err == nil {
		t.Error("made a code while not listening")
	}
	for try := 1; ; try++ { // another program can take the free port first
		socket, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := socket.Addr().(*net.TCPAddr).Port
		socket.Close()
		if err = s.SetRunnerListener("127.0.0.1", port, false); err == nil {
			break
		}
		if try == 5 {
			t.Fatal(err)
		}
	}
	code, err := s.NewPairingCode()
	if err != nil {
		t.Fatal(err)
	}
	invite, err := pairing.ParseInvite(code.Text)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := pairing.Pair(t.Context(), invite, pairing.About{Name: "mini"})
	if err != nil {
		t.Fatal(err)
	}

	r, err := runner.New(runner.Config{Name: "This computer", Agents: []runner.Agent{{Name: "Elliot", Workspace: "/nowhere/at/all"}}}, filepath.Join(t.TempDir(), "state"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- r.Connect(ctx, runner.PairedApp(credentials)) }()
	waitUntil(t, a, "both online", func(st Status) bool {
		return len(st.Runners) == 2 && st.Runners[0].Online && st.Runners[1].Online
	})
	list := s.PairedRunners()
	if len(list) != 1 || !list[0].Online || list[0].Name != "mini" || list[0].LastConnected.IsZero() || list[0].Build == "" {
		t.Fatalf("got %+v", list)
	}
	id := list[0].ID
	if _, err := s.Ask(t.Context(), "1", id, "Elliot", "hi"); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("got %v", err)
	}
	// It claims the local runner's name, and gets none of its requests.
	if _, err := s.Ask(t.Context(), "2", "This computer", "Elliot", "hi"); err == nil || !strings.Contains(err.Error(), "no agent named") {
		t.Errorf("got %v", err)
	}

	if err := s.RemoveRunner(id); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("the removed runner got %v", err)
	}
	if _, err := s.Ask(t.Context(), "3", id, "Elliot", "hi"); !errors.Is(err, hub.ErrOffline) || len(s.PairedRunners()) != 0 {
		t.Errorf("after removal: got %v", err)
	}
}

// Broken files for other computers don't stop the local runner.
func TestBrokenPairingFiles(t *testing.T) {
	for _, file := range []string{"runners.json", "listener.json", "certificate.pem"} {
		bin, dir := buildRunner(t)
		if err := os.WriteFile(filepath.Join(dir, file), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		a, err := startAgents(bin, dir, nil, func() {}, func(string, string) {}, func(string, string) {}, func(string, any) {})
		if err != nil {
			t.Fatal(err)
		}
		waitUntil(t, a, "online", func(s Status) bool { return len(s.Runners) == 1 && s.Runners[0].Online })
		s := &Service{agents: a}
		if got := s.RunnerListener().Problem; !strings.Contains(got, file) {
			t.Errorf("%s: got %q", file, got)
		}
		a.close()
	}
}
