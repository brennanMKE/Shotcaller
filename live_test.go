package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/keychain"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// Runs the loop with real servers and the real Claude Code, but no microphone:
// Mouthpiece speaks each request, and that clip stands in for a person. Uses the
// default settings file, and the account's allowance.
func TestLiveLoop(t *testing.T) {
	if os.Getenv("SHOTCALLER_LIVE") == "" {
		t.Skip("set SHOTCALLER_LIVE=1 to run")
	}
	if _, err := exec.LookPath("claude"); err != nil {
		t.Skip("Claude Code is not installed")
	}
	path, err := config.Path()
	if err != nil {
		t.Fatal(err)
	}
	settings, err := openSettings(path, keychain.System())
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	dir, err := os.MkdirTemp(home, "shotcaller-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("Three boats are in the harbor.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Service{
		agents:     testAgents(t, `{"agents":[{"name":"Elliot","model":"haiku","workspace":"`+dir+`"}]}`),
		earshot:    speech.NewClient("Earshot", settings.target("earshot", settings.config.Earshot, "")),
		mouthpiece: speech.NewClient("Mouthpiece", settings.target("mouthpiece", settings.config.Mouthpiece, "")),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	for _, c := range []struct{ language, request string }{
		{"en", "Please read the note file. How many boats are in the harbor?"},
		{"ko", "노트 파일을 읽어 주세요. 항구에 배가 몇 척 있나요?"},
	} {
		clip, err := s.Speak(ctx, c.request, c.language)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		lap := func() float64 { d := time.Since(start).Seconds(); start = time.Now(); return d }
		heard, err := s.Transcribe(ctx, clip, "")
		if err != nil {
			t.Fatal(err)
		}
		text := lap()
		answer, err := s.Ask(ctx, c.language, "This computer", "Elliot", heard.Text)
		if err != nil {
			t.Fatal(err)
		}
		asked := lap()
		sound, err := s.Speak(ctx, answer.Spoken, c.language)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%.1f s clip, text %.1f s, answer %.1f s, sound %.1f s\nheard: %s\nspoken: %s",
			heard.Duration, text, asked, lap(), heard.Text, answer.Spoken)
		if heard.Language != c.language || len(sound) < 10000 {
			t.Errorf("language %q, %d bytes of sound", heard.Language, len(sound))
		}
		if !strings.ContainsAny(answer.Spoken, "3세") && !strings.Contains(strings.ToLower(answer.Spoken), "three") {
			t.Errorf("the answer does not say three: %q", answer.Spoken)
		}
	}
}

// After the app is opened again, a follow-up goes on with the real CLI's
// session.
func TestLiveRestart(t *testing.T) {
	if os.Getenv("SHOTCALLER_LIVE") == "" {
		t.Skip("set SHOTCALLER_LIVE=1 to run")
	}
	home, _ := os.UserHomeDir()
	work, err := os.MkdirTemp(home, "shotcaller-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(work)
	first := testAgents(t, `{"agents":[{"name":"Elliot","model":"haiku","workspace":"`+work+`"}]}`)
	dir := filepath.Dir(first.settings)
	open := func(a *agents) *Service {
		waitUntil(t, a, "online", func(s Status) bool { return len(s.Runners) == 1 && s.Runners[0].Online })
		s := &Service{agents: a}
		s.history.path = filepath.Join(dir, "history.db")
		if err := s.history.use(config.History{On: true}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open(first)
	if _, err := s.Ask(t.Context(), "1", "This computer", "Elliot", "Please remember the word pelican."); err != nil {
		t.Fatal(err)
	}
	s.history.close()
	first.close()

	second, err := startAgents(filepath.Join(dir, "shotcaller-runner"), dir, nil, func() {}, func(string, string) {}, func(string, string) {}, func(string, any) {})
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	s = open(second)
	defer s.history.close()
	answer, err := s.Ask(t.Context(), "2", "This computer", "Elliot", "Which word was it?")
	if err != nil || !strings.Contains(strings.ToLower(answer.Full), "pelican") {
		t.Fatalf("got %+v, %v", answer, err)
	}
	t.Log(answer.Spoken)
}

// The real Claude Code in the real sandbox reaches another site only after a
// person allows it. macOS only: elsewhere the sandbox does not filter hosts.
func TestLiveApproval(t *testing.T) {
	if os.Getenv("SHOTCALLER_LIVE") == "" || runtime.GOOS != "darwin" {
		t.Skip("set SHOTCALLER_LIVE=1 to run, on macOS")
	}
	home, _ := os.UserHomeDir()
	work, err := os.MkdirTemp(home, "shotcaller-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(work)
	a := testAgents(t, `{"agents":[{"name":"Elliot","model":"haiku","workspace":"`+work+`","network":"ask"}]}`)
	waitUntil(t, a, "online", func(s Status) bool { return len(s.Runners) == 1 && s.Runners[0].Online })
	s := &Service{agents: a}
	for _, allow := range []bool{false, true} {
		asked := map[string]bool{}
		done := make(chan struct{})
		var watching sync.WaitGroup
		watching.Go(func() {
			for {
				for _, q := range s.Approvals() {
					asked[q.Host] = true
					s.Decide(q.ID, allow && q.Host == "example.com")
				}
				select {
				case <-done:
					return
				case <-time.After(50 * time.Millisecond):
				}
			}
		})
		file := filepath.Join(work, "page.html")
		answer, err := s.Ask(t.Context(), strconv.FormatBool(allow), "local", "Elliot", "Run exactly this command once with your shell tool, and tell me whether it worked: curl -sS -m 60 -o page.html https://example.com/")
		close(done)
		watching.Wait()
		if err != nil {
			t.Fatal(err)
		}
		page, _ := os.ReadFile(file)
		got := strings.Contains(string(page), "Example Domain")
		t.Logf("allow=%v: asked about %v, page saved: %v\n%s", allow, asked, got, answer.Spoken)
		if !asked["example.com"] || got != allow {
			t.Errorf("allow=%v: asked %v, page saved %v", allow, asked, got)
		}
	}
}
