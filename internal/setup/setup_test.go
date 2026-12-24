//go:build !windows

package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// program is a stand-in for a server's own program. It notes how it was called.
func program(t *testing.T, kind, setup string) Program {
	t.Helper()
	path := filepath.Join(t.TempDir(), kind)
	script := `#!/bin/sh
echo "$*" >> "$0.calls"
case "$1 $2" in
"setup --plan") echo '{"event":"plan","steps":[{"id":"model","bytes":1000}]}' ;;
"setup --json") ` + setup + ` ;;
"token create") printf secret > "$5" ;;
"token revoke") echo "no such token" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return Program{kind, path}
}

func calls(t *testing.T, p Program) string {
	t.Helper()
	data, _ := os.ReadFile(p.Path + ".calls")
	return string(data)
}

const works = `echo '{"event":"plan","steps":[{"id":"model","bytes":1000},{"id":"start","bytes":0}]}'
echo 'not json'
echo '{"event":"news","step":"x"}'
echo '{"event":"progress","step":"model","done":400,"total":1000}'
echo '{"event":"progress","step":"model","done":1000,"total":1000}'
echo '{"event":"progress","step":"start","done":0,"total":0}'
echo '{"event":"done","url":"http://127.0.0.1:1","version":"1"}'`

func accepts(string, Result) bool { return true }

func TestInstall(t *testing.T) {
	a, b := program(t, "earshot", works), program(t, "mouthpiece", works)
	dir := t.TempDir()
	var told []Progress
	got, err := Install(t.Context(), []Program{a, b}, dir, "The app", accepts, func(p Progress) { told = append(told, p) })
	if err != nil || len(got) != 2 || got["earshot"].URL != "http://127.0.0.1:1" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if data, _ := os.ReadFile(got["mouthpiece"].TokenFile); string(data) != "secret" {
		t.Errorf("token file: %q", data)
	}
	last := told[len(told)-1]
	if last.Done != 2000 || last.Total != 2000 || last.Servers[0].State != "done" || last.Servers[1].State != "done" {
		t.Errorf("the last progress is %+v", last)
	}
	// Again: a token that works stays.
	if _, err := Install(t.Context(), []Program{a}, dir, "The app", accepts, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(calls(t, a), "token create"); n != 1 {
		t.Errorf("made %d tokens", n)
	}
	// One that is refused is replaced.
	tries := 0
	if _, err := Install(t.Context(), []Program{a}, dir, "The app", func(string, Result) bool { tries++; return tries > 1 }, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(calls(t, a), "token create"); n != 2 {
		t.Errorf("made %d tokens", n)
	}
}

func TestFailures(t *testing.T) {
	for name, c := range map[string]struct{ script, code, message string }{
		"says why":   {`echo '{"event":"error","code":"disk_full","message":"No room"}'; exit 1`, "disk_full", "No room"},
		"just ends":  {`echo oops >&2; exit 3`, "failed", "oops"},
		"no address": {`true`, "failed", "without saying"},
	} {
		good := program(t, "mouthpiece", works)
		got, err := Install(t.Context(), []Program{program(t, "earshot", c.script), good}, t.TempDir(), "x", accepts, func(Progress) {})
		var e *Error
		if !errors.As(err, &e) || e.Kind != "earshot" || e.Code != c.code || !strings.Contains(e.Message, c.message) {
			t.Errorf("%s: got %v", name, err)
		}
		if len(got) != 1 || got["mouthpiece"].URL == "" { // the other one goes on
			t.Errorf("%s: got %+v", name, got)
		}
	}
	if _, err := Plan(t.Context(), []Program{{"earshot", "/nowhere/at/all"}}); err == nil {
		t.Error("a missing program is no error")
	}
}

// A person can stop, and the program gets the chance to end well.
func TestStop(t *testing.T) {
	p := program(t, "earshot", `trap 'echo bye >> "$0.calls"; exit 1' TERM
echo '{"event":"progress","step":"model","done":1,"total":1000}'
while :; do sleep 0.05; done`)
	ctx, cancel := context.WithCancel(t.Context())
	_, err := Install(ctx, []Program{p}, t.TempDir(), "x", accepts, func(g Progress) {
		if g.Done > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if !strings.Contains(calls(t, p), "bye") {
		t.Error("the program was killed")
	}
}

func TestPlan(t *testing.T) {
	p := program(t, "earshot", "exit 1")
	got, err := Plan(t.Context(), []Program{p})
	if err != nil || len(got["earshot"]) != 1 || got["earshot"][0].Bytes != 1000 {
		t.Errorf("got %+v, %v", got, err)
	}
	if c := calls(t, p); c != "setup --plan --json\n" {
		t.Errorf("called %q", c)
	}
}

func TestTimeLeft(t *testing.T) {
	var r rate
	start := time.Now()
	at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
	if _, ok := r.left(at(0), 0, 1000); ok {
		t.Error("guessed from nothing")
	}
	r.left(at(5), 50, 1000)
	if got, ok := r.left(at(10), 100, 1000); !ok || got != 90*time.Second {
		t.Errorf("got %v, %v", got, ok)
	}
	// It becomes ten times as fast, and the old speed is soon forgotten.
	for s := 11; s <= 45; s++ {
		r.left(at(s), int64(100+(s-10)*100), 10_000)
	}
	if got, _ := r.left(at(46), 3700, 10_000); got < 60*time.Second || got > 66*time.Second {
		t.Errorf("got %v", got)
	}
	if got, ok := r.left(at(47), 10_000, 10_000); !ok || got != 0 {
		t.Errorf("at the end: %v, %v", got, ok)
	}
}

// The setup of an app that was ended goes on alone. The next one waits for it.
func TestBusy(t *testing.T) {
	again = 10 * time.Millisecond
	p := program(t, "earshot", `if [ "$(grep -c "setup --json" "$0.calls")" -lt 3 ]; then
echo '{"event":"error","code":"busy","message":"Another setup is running."}'; exit 1; fi
`+works)
	if got, err := Install(t.Context(), []Program{p}, t.TempDir(), "x", accepts, func(Progress) {}); err != nil || got["earshot"].URL == "" {
		t.Errorf("got %+v, %v", got, err)
	}
	if n := strings.Count(calls(t, p), "setup --json"); n != 3 {
		t.Errorf("tried %d times", n)
	}
}
