package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSplit(t *testing.T) {
	for _, c := range []struct{ name, in, spoken, full string }{
		{"summary and answer", "<spoken>All tests pass.</spoken>\n\n`go test` passed.", "All tests pass.", "`go test` passed."},
		{"summary only", "<spoken>Done.</spoken>", "Done.", "Done."},
		{"no summary", "## Result\n\nmore", "Result", "## Result\n\nmore"},
		{"marks and links", "See **the** [plan](docs/PLAN.md).", "See the plan.", "See **the** [plan](docs/PLAN.md)."},
		{"only code", "```\nx\n```", "The answer is on the screen.", "```\nx\n```"},
	} {
		if got := Split(c.in); got.Spoken != c.spoken || got.Full != c.full {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
}

func TestNoWorkspace(t *testing.T) {
	if _, err := New("", "", nil, nil).Ask(context.Background(), "hi"); err == nil {
		t.Fatal("want an error")
	}
}

// Asks the real Claude Code, so it uses the account's allowance.
func TestLive(t *testing.T) {
	if os.Getenv("SHOTCALLER_LIVE") == "" {
		t.Skip("set SHOTCALLER_LIVE=1 to run")
	}
	home, _ := os.UserHomeDir()
	dir, err := os.MkdirTemp(home, "shotcaller-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	os.WriteFile(dir+"/note.txt", []byte("The code word is pelican.\n"), 0o600)
	a := New(dir, "haiku", nil, func(s string) { t.Log("step:", s) })
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, q := range []string{"Read note.txt and tell me the code word.", "What was that word again? Do not read the file."} {
		start := time.Now()
		got, err := a.Ask(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%.1f s: %+v", time.Since(start).Seconds(), got)
		if !strings.Contains(strings.ToLower(got.Spoken), "pelican") {
			t.Errorf("got %+v", got)
		}
	}
}
