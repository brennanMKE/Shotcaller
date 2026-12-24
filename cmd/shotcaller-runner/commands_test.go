package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/listener"
	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
	"github.com/brennanMKE/Shotcaller/internal/service"
)

// app is the real app's side, without its page.
type app struct {
	store    *pairing.Store
	hub      *hub.Hub
	listener *listener.Listener
}

func newApp(t *testing.T) *app {
	t.Helper()
	a, dir := &app{}, t.TempDir()
	var err error
	if a.store, err = pairing.Open(filepath.Join(dir, "runners.json")); err != nil {
		t.Fatal(err)
	}
	if a.hub, err = hub.New(hub.Options{Key: "0123456789abcdef", Identify: a.store.Identify}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(protocol.Path, a.hub.Paired())
	mux.Handle(pairing.Path, a.store.Handler(func(pairing.Runner) {}, func() {}))
	if a.listener, err = listener.Open(dir, mux, func() {}); err != nil {
		t.Fatal(err)
	}
	a.listen(t)
	t.Cleanup(func() { a.hub.Close(); a.listener.Close() })
	return a
}

func (a *app) listen(t *testing.T) {
	t.Helper()
	socket, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := socket.Addr().(*net.TCPAddr).Port
	socket.Close()
	if err := a.listener.Set(listener.Settings{Address: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	until(t, "listening", func() bool { return a.listener.Status().Listening })
}

func (a *app) invite(t *testing.T) string {
	t.Helper()
	code, _ := a.store.NewCode()
	i, err := a.listener.Invite(code)
	if err != nil {
		t.Fatal(err)
	}
	return i.String()
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 1500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never happened: ", what)
}

type cli struct {
	t    *testing.T
	dir  string
	home string
	ran  *[]string
}

func newCLI(t *testing.T) cli {
	return cli{t: t, dir: filepath.Join(t.TempDir(), "runner"), home: t.TempDir(), ran: new([]string)}
}

// do runs a command with a service manager that only notes what it was asked.
func (c cli) do(in string, args ...string) (string, error) {
	c.t.Helper()
	var out bytes.Buffer
	err := command(c.t.Context(), append(args[:1:1], append([]string{"--dir", c.dir}, args[1:]...)...), system{
		in: strings.NewReader(in), out: &out, service: func(dir string) (*service.Service, error) {
			return &service.Service{OS: "linux", Home: c.home, UID: 501, Bin: os.Args[0], Dir: dir, Path: "/bin",
				Run: func(name string, args ...string) error {
					*c.ran = append(*c.ran, name+" "+strings.Join(args, " "))
					return nil
				}}, nil
		}})
	if err != nil {
		return out.String() + err.Error(), err
	}
	return out.String(), nil
}

func (c cli) want(in, text string, args ...string) {
	c.t.Helper()
	if out, err := c.do(in, args...); err != nil || !strings.Contains(out, text) {
		c.t.Errorf("%s: want %q, got %s, %v", args[0], text, out, err)
	}
}

func (c cli) refuses(in, text string, args ...string) {
	c.t.Helper()
	if out, err := c.do(in, args...); err == nil || !strings.Contains(out, text) {
		c.t.Errorf("%s: want the error %q, got %s", args[0], text, out)
	}
}

func (c cli) settings(text string) {
	c.t.Helper()
	if err := os.WriteFile(filepath.Join(c.dir, "runner.json"), []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func TestCommands(t *testing.T) {
	lookEvery = 10 * time.Millisecond
	defer log.SetOutput(os.Stderr)
	defer log.SetFlags(log.Flags())
	a, c := newApp(t), newCLI(t)
	c.refuses("", "not paired", "run")
	c.refuses("", "not paired", "install")
	c.want("", "not paired", "status")
	c.refuses("", "PROBLEM  pairing", "doctor")
	c.refuses("SECRET\n", "not a complete pairing text", "pair")

	invite := a.invite(t)
	if out, err := c.do("", "pair", invite); err == nil || strings.Contains(out, invite) {
		t.Errorf("a secret as an argument: got %s", out)
	}
	out, err := c.do(invite+"\n", "pair", "--name", "mini")
	if err != nil || !strings.Contains(out, `"mini"`) || !strings.Contains(out, "name your agents") {
		t.Fatalf("got %s", out)
	}
	secret, err := pairing.LoadCredentials(filepath.Join(c.dir, "pairing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, secret.Key) {
		t.Error("pair shows the key")
	}
	c.settings(`{"agents":[{"name":"Elliot","workspace":"/nowhere/at/all","access":"chat"}]}`)
	c.want("", "not running", "status")

	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		ended <- command(ctx, []string{"run", "--service", "--dir", c.dir}, system{})
	}()
	online := func(name string) func() bool {
		return func() bool {
			for _, r := range a.hub.Runners() {
				if r.Name == name && r.Online {
					return true
				}
			}
			return false
		}
	}
	until(t, "online", online("mini"))
	locks := runtime.GOOS == "darwin" || runtime.GOOS == "linux"
	if locks {
		until(t, "connected", func() bool { out, _ := c.do("", "status"); return strings.Contains(out, "connected since") })
		c.want("", "Elliot (claude, chat access) in /nowhere/at/all", "status")
		out, _ = c.do("", "doctor")
		if !strings.Contains(out, "knows this computer") || strings.Contains(out, "PROBLEM  the app") || strings.Contains(out, "PROBLEM  runner") ||
			!strings.Contains(out, "PROBLEM  agent Elliot") {
			t.Errorf("doctor: got %s", out)
		}
	}
	if len(a.hub.Runners()) != 1 || !online("mini")() {
		t.Error("doctor disturbed the runner")
	}

	// The app moves to another port.
	a.listen(t)
	c.refuses("", "PROBLEM  the app", "doctor")
	c.refuses("", "host and a port", "address", "nowhere")
	c.want("", "now looks", "address", fmt.Sprintf("127.0.0.1:%d", a.listener.Status().Port))
	until(t, "online at the new address", online("mini"))

	// The app removes it. A new pairing works without a restart.
	id := a.store.List()[0].ID
	if err := a.store.Remove(id); err != nil {
		t.Fatal(err)
	}
	a.hub.Remove(id)
	if locks {
		until(t, "refused", func() bool { out, _ := c.do("", "status"); return strings.Contains(out, "refused this runner's key") })
	}
	c.want(a.invite(t), "Paired", "pair", "--name", "again")
	until(t, "online again", online("again"))

	stop()
	if err := <-ended; err != nil {
		t.Errorf("run: got %v", err)
	}
	said, err := os.ReadFile(filepath.Join(c.dir, "runner.log"))
	if err != nil || !strings.Contains(string(said), "connected to 127.0.0.1") || strings.Count(string(said), "without a restart") != 1 || strings.Contains(string(said), secret.Key) {
		t.Errorf("the log says %s, %v", said, err)
	}
}

func TestServiceCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no service there")
	}
	a, c := newApp(t), newCLI(t)
	c.want(a.invite(t), "Paired", "pair")
	c.settings(`{"agents":[{"name":"Elliot"}]}`)
	c.refuses("", "workspace is missing", "install")
	c.settings(`{"agents":[]}`)
	c.refuses("", "not installed", "remove")
	c.want("", "enable-linger", "install")
	c.want("", "installed", "status")
	c.want("", "restarted", "restart")
	c.want("", "removed", "remove")
	if len(*c.ran) != 6 {
		t.Errorf("ran %q", *c.ran)
	}
	if _, err := os.Stat(filepath.Join(c.dir, "pairing.json")); err != nil {
		t.Error("the pairing is gone")
	}
}

func TestUsage(t *testing.T) {
	c := newCLI(t)
	c.want("", "Usage:", "help")
	c.refuses("", "unknown command", "dance")
	c.refuses("", "too many arguments", "status", "x")
	if out, err := c.do("", "pair", "--code=SECRET"); err == nil || strings.Contains(out, "SECRET") {
		t.Errorf("got %s", out)
	}
	if out, err := c.do("", "version"); err != nil || strings.TrimSpace(out) == "" {
		t.Errorf("got %q, %v", out, err)
	}
	if _, err := os.Stat(c.dir); !errors.Is(err, os.ErrNotExist) {
		t.Error("made a folder")
	}
}
