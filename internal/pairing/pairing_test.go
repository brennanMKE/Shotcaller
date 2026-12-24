package pairing

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// app is the app's side: a store behind TLS with its own certificate.
type app struct {
	*Store
	dir     string
	server  *httptest.Server
	print   string
	paired  atomic.Int32
	blocked atomic.Int32
}

func newApp(t *testing.T) *app {
	t.Helper()
	a := &app{dir: t.TempDir()}
	var err error
	if a.Store, err = Open(filepath.Join(a.dir, "runners.json")); err != nil {
		t.Fatal(err)
	}
	cert, err := LoadCertificate(filepath.Join(a.dir, "certificate.pem"))
	if err != nil {
		t.Fatal(err)
	}
	a.print = Fingerprint(cert)
	a.server = httptest.NewUnstartedServer(a.Handler(func(Runner) { a.paired.Add(1) }, func() { a.blocked.Add(1) }))
	a.server.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	a.server.StartTLS()
	t.Cleanup(a.server.Close)
	return a
}

func (a *app) invite(code string) Invite {
	return Invite{Address: a.server.Listener.Addr().String(), Code: code, Fingerprint: a.print}
}

func TestPair(t *testing.T) {
	a := newApp(t)
	a.Reserved = func() []string { return []string{"This computer"} }
	code, _ := a.NewCode()
	invite, err := ParseInvite(" " + a.invite(code).String() + "\n")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Pair(t.Context(), invite, About{Name: "this computer", Computer: "mini\x1b[2J", OS: "linux/arm64", Build: "v1"})
	if err != nil || c.Name != "this computer 2" { // not the local runner's name
		t.Fatalf("got %v, %v", c, err)
	}
	id, name, ok := a.Identify(c.Key)
	if !ok || name != c.Name || a.paired.Load() != 1 {
		t.Errorf("got %q %q %v", id, name, ok)
	}
	if err := a.Connected(id, About{Name: "Another", Computer: "mini", Build: "v2"}); err != nil {
		t.Fatal(err)
	}

	// The file has the hash of the key, and the list survives a restart.
	path := filepath.Join(a.dir, "runners.json")
	if data, _ := os.ReadFile(path); strings.Contains(string(data), c.Key) || !strings.Contains(string(data), hashKey(c.Key)) {
		t.Error("the key is in the file, or its hash is not")
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if l := again.List(); len(l) != 1 || l[0].Name != c.Name || l[0].Build != "v2" || l[0].LastConnected.IsZero() {
		t.Errorf("got %+v", l)
	}
	if _, _, ok := again.Identify(c.Key); !ok {
		t.Error("the key is not known after a restart")
	}
	if err := again.Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := again.Identify(c.Key); ok || len(again.List()) != 0 {
		t.Error("a removed runner is still known")
	}
}

func TestCodes(t *testing.T) {
	a := newApp(t)
	try := func(code string) error {
		_, err := Pair(t.Context(), a.invite(code), About{Name: "r"})
		return err
	}
	refused := func(what string, err error) {
		t.Helper()
		if err == nil || err.Error() != ErrCode.Error() {
			t.Errorf("%s: got %v", what, err)
		}
	}
	refused("no code is open", try("x"))

	code, _ := a.NewCode()
	refused("wrong", try("x"))
	if err := try(code); err != nil {
		t.Errorf("valid: got %v", err)
	}
	refused("used", try(code))

	code, _ = a.NewCode()
	a.now = func() time.Time { return time.Now().Add(codeLife + time.Second) }
	refused("expired", try(code))
	a.now = time.Now

	old, _ := a.NewCode()
	code, _ = a.NewCode()
	refused("replaced", try(old))
	for range attempts - 2 {
		refused("wrong", try("x"))
	}
	if a.blocked.Load() != 0 {
		t.Error("blocked too early")
	}
	refused("wrong", try("x"))
	refused("after too many attempts", try(code))
	if a.blocked.Load() != 1 {
		t.Errorf("blocked %d times", a.blocked.Load())
	}

	code, _ = a.NewCode()
	a.CancelCode()
	refused("canceled", try(code))
	if n := len(a.List()); n != 1 {
		t.Errorf("%d runners", n)
	}
}

func TestOneCodeOneRunner(t *testing.T) {
	a := newApp(t)
	code, _ := a.NewCode()
	var wg sync.WaitGroup
	var won atomic.Int32
	for range attempts {
		wg.Go(func() {
			if _, err := Pair(context.Background(), a.invite(code), About{}); err == nil {
				won.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || len(a.List()) != 1 {
		t.Errorf("%d pairings", won.Load())
	}
}

// Someone between the two computers has another certificate.
func TestPairWithSomeoneElse(t *testing.T) {
	a, other := newApp(t), newApp(t)
	code, _ := a.NewCode()
	var asked atomic.Bool
	other.server.Config.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Store(true) })
	invite := a.invite(code)
	invite.Address = other.server.Listener.Addr().String()
	if _, err := Pair(t.Context(), invite, About{}); !errors.Is(err, ErrCertificate) {
		t.Errorf("got %v", err)
	}
	if asked.Load() {
		t.Error("the code was sent")
	}
}

func TestHandlerRefuses(t *testing.T) {
	a := newApp(t)
	code, _ := a.NewCode()
	post := func(version int, origin, method string) int {
		body, _ := json.Marshal(request{Version: version, Code: code})
		req, _ := http.NewRequest(method, a.server.URL+Path, bytes.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := Client(a.print).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := post(protocol.Version, a.server.URL, "POST"); got != 403 {
		t.Errorf("browser: got %d", got)
	}
	if got := post(protocol.Version, "", "PUT"); got != 405 {
		t.Errorf("PUT: got %d", got)
	}
	if got := post(protocol.Version+1, "", "POST"); got != 409 {
		t.Errorf("other version: got %d", got)
	}
	if got := post(protocol.Version, "", "POST"); got != 200 { // none of these used the code
		t.Errorf("valid: got %d", got)
	}
}

func TestParseInviteRefuses(t *testing.T) {
	good := Invite{Address: "[fd7a::1]:47800", Code: "ABC", Fingerprint: strings.Repeat("A", 43)}
	if got, err := ParseInvite(good.String()); err != nil || got != good {
		t.Fatalf("got %+v, %v", got, err)
	}
	for _, s := range []string{"", "ABC", "https://h:1/pair#ABC." + good.Fingerprint, good.String()[:60], "shotcaller://h/pair#ABC." + good.Fingerprint,
		"shotcaller://h:1/pair#." + good.Fingerprint, "shotcaller://h:1/pair#SECRET.short", "shotcaller://%zz/#SECRET"} {
		if _, err := ParseInvite(s); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%q: got %v", s, err)
		}
	}
}

func TestCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pairing.json")
	c := Credentials{Address: "h:1", Fingerprint: strings.Repeat("A", 43), Key: "SECRET", Name: "mini"}
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadCredentials(path); err != nil || got != c {
		t.Errorf("got %v, %v", got, err)
	}
	if s := fmt.Sprintf("%v %+v %s", c, c, c); strings.Contains(s, "SECRET") {
		t.Error("printing shows the key")
	}
	if runtime.GOOS == "windows" {
		return
	}
	os.Chmod(path, 0o644)
	if _, err := LoadCredentials(path); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("a file that others may read: got %v", err)
	}
}

func TestCertificateStays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "certificate.pem")
	one, err := LoadCertificate(path)
	if err != nil {
		t.Fatal(err)
	}
	two, err := LoadCertificate(path)
	if err != nil || Fingerprint(one) != Fingerprint(two) {
		t.Errorf("the certificate changed: %v", err)
	}
	os.WriteFile(path, []byte("x"), 0o600)
	if _, err := LoadCertificate(path); err == nil {
		t.Error("a damaged file was replaced without a word")
	}
}
