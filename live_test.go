package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/config"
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
	settings, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	token := func(s config.Server) string {
		token, err := s.Token()
		if err != nil {
			t.Fatal(err)
		}
		return token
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
		earshot:    speech.NewClient("Earshot", settings.Earshot.URLs, token(settings.Earshot)),
		mouthpiece: speech.NewClient("Mouthpiece", settings.Mouthpiece.URLs, token(settings.Mouthpiece)),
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
