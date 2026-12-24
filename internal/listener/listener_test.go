package listener

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/pairing"
)

func freePort(t *testing.T) int {
	t.Helper()
	s, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	return s.Addr().(*net.TCPAddr).Port
}

func open(t *testing.T, dir string, h http.Handler) *Listener {
	t.Helper()
	l, err := Open(dir, h, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	return l
}

func listening(t *testing.T, l *Listener) {
	t.Helper()
	for range 500 {
		if l.Status().Listening {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("not listening: %+v", l.Status())
}

var hello = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hello") })

func TestOffByDefault(t *testing.T) {
	dir := t.TempDir()
	l := open(t, dir, hello)
	l.Start()
	if s := l.Status(); s.Listening || s.Address != "" || s.Every || s.Port != DefaultPort {
		t.Errorf("got %+v", s)
	}
	if _, err := l.Invite("x"); err == nil {
		t.Error("made an invite without a listener")
	}
}

func TestOneAddress(t *testing.T) {
	dir, port := t.TempDir(), freePort(t)
	l := open(t, dir, hello)
	if err := l.Set(Settings{Address: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	listening(t, l)
	invite, err := l.Invite("code")
	if err != nil {
		t.Fatal(err)
	}
	url := "https://" + invite.Address
	res, err := pairing.Client(invite.Fingerprint).Get(url)
	if err != nil {
		t.Fatal(err)
	}
	if body, _ := io.ReadAll(res.Body); string(body) != "hello" || res.TLS.Version != tls.VersionTLS13 {
		t.Errorf("got %q", body)
	}
	res.Body.Close()

	if got := l.Status().hostPort(); got != net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) {
		t.Errorf("listens on %q", got)
	}

	// Another fingerprint, and the usual rules for certificates.
	if _, err := pairing.Client(strings.Repeat("A", 43)).Get(url); !errors.Is(err, pairing.ErrCertificate) {
		t.Errorf("wrong certificate: got %v", err)
	}
	if _, err := http.Get(url); err == nil {
		t.Error("a client that doesn't know the certificate trusted it")
	}
	// Without encryption nothing is served.
	if res, err := http.Get("http://" + invite.Address); err == nil {
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 400 || strings.Contains(string(body), "hello") {
			t.Errorf("unencrypted: got %d %q", res.StatusCode, body)
		}
	}
	// This computer's other addresses don't answer. Only the loopback ones are
	// tried: macOS can ask before a program uses the local network.
	for _, a := range Addresses() {
		if a.Address == "127.0.0.1" || a.Kind != Loopback {
			continue
		}
		c, err := net.DialTimeout("tcp", net.JoinHostPort(a.Address, strconv.Itoa(port)), time.Second)
		if err == nil {
			c.Close()
			t.Errorf("%s answers too", a.Kind)
		}
	}

	// The choice survives a restart, with the same certificate.
	l.Close()
	l = open(t, dir, hello)
	l.Start()
	listening(t, l)
	if again, err := l.Invite("code"); err != nil || again != invite {
		t.Errorf("after a restart: got %v, %v", again, err)
	}
	if err := l.Set(Settings{}); err != nil || l.Status().Listening {
		t.Errorf("still listening: %v", err)
	}
	if _, err := net.DialTimeout("tcp", invite.Address, time.Second); err == nil {
		t.Error("the port is still open")
	}
}

func TestRefusedSettings(t *testing.T) {
	port := freePort(t)
	l := open(t, t.TempDir(), hello)
	if err := l.Set(Settings{Address: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	for name, s := range map[string]Settings{
		"every IPv4":    {Address: "0.0.0.0", Port: port},
		"every IPv6":    {Address: "::", Port: port},
		"mapped":        {Address: "::ffff:0.0.0.0", Port: port},
		"a name":        {Address: "localhost", Port: port},
		"bad port":      {Address: "127.0.0.1", Port: 70000},
		"a port in use": {Address: "127.0.0.1", Port: busy.Addr().(*net.TCPAddr).Port},
	} {
		if err := l.Set(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
		listening(t, l) // where it was
		if got := l.Status(); got.Address != "127.0.0.1" || got.Port != port {
			t.Errorf("%s: got %+v", name, got)
		}
	}
	// A settings file can't do it quietly either.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "listener.json"), []byte(`{"address":"0.0.0.0"}`), 0o600)
	if _, err := Open(dir, hello, func() {}); err == nil {
		t.Error("a file with 0.0.0.0 was accepted")
	}
}

// Turning the listener off ends the connections it has.
func TestSetDropsConnections(t *testing.T) {
	h, err := hub.New(hub.Options{Key: "0123456789abcdef", Identify: func(key string) (string, string, bool) { return "a", "a", key == "k" }})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	l := open(t, t.TempDir(), h.Paired())
	if err := l.Set(Settings{Address: "127.0.0.1", Port: freePort(t)}); err != nil {
		t.Fatal(err)
	}
	invite, err := l.Invite("")
	if err != nil {
		t.Fatal(err)
	}
	ws, _, err := websocket.Dial(t.Context(), "wss://"+invite.Address, &websocket.DialOptions{
		HTTPClient: pairing.Client(invite.Fingerprint), HTTPHeader: http.Header{"Authorization": {"Bearer k"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	start := time.Now()
	if err := l.Set(Settings{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Read(t.Context()); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("got %v after %v", err, time.Since(start))
	}
}

func TestKind(t *testing.T) {
	for in, want := range map[string]string{"127.0.0.1": Loopback, "::1": Loopback, "100.100.1.2": Tailnet, "fd7a:115c:a1e0::1": Tailnet,
		"192.168.1.2": Private, "10.0.0.1": Private, "fd00::1": Private, "100.1.1.1": Public, "8.8.8.8": Public, "2001:db8::1": Public} {
		if got := kind(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
	if got := best([]Address{{Address: "a", Kind: Tailnet}, {Address: "b", Kind: Loopback}}); got != "a" {
		t.Errorf("got %q", got)
	}
}

// Every interface, without really opening the port there: on macOS that can
// make the firewall ask.
func TestEveryInterface(t *testing.T) {
	list := []Address{{Address: "100.64.0.5", Kind: Tailnet}, {Address: "192.168.1.2", Kind: Private}, {Address: "127.0.0.1", Kind: Loopback}}
	for address, want := range map[string]string{"": "100.64.0.5", "192.168.1.2": "192.168.1.2", "192.0.2.1": "100.64.0.5", "0.0.0.0": "100.64.0.5"} {
		s := Settings{Address: address, Every: true}
		if err := s.check(); err != nil {
			t.Fatal(err)
		}
		if got := s.hostPort(); got != ":47800" {
			t.Errorf("%q: listens on %q", address, got)
		}
		if got := (Status{Settings: s, Addresses: list}).host(); got != want {
			t.Errorf("%q: runners are told %q", address, got)
		}
	}
	if got := (Status{Settings: Settings{Every: true}, Addresses: list[2:]}).host(); got != "" {
		t.Errorf("without a network: got %q", got)
	}
}
