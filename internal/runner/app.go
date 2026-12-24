package runner

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"

	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// App says how to reach the app.
type App struct {
	URL    string
	Key    string
	Client *http.Client // nil for the local app, which has no TLS
}

// PairedApp returns the app that this computer was paired with.
func PairedApp(c pairing.Credentials) App {
	return App{URL: "wss://" + c.Address + protocol.Path, Key: c.Key, Client: pairing.Client(c.Fingerprint)}
}

var errPlain = errors.New("the address is on another computer, and the connection would not be encrypted")

// check refuses to send the key or a request unencrypted to another computer.
func (a App) check() error {
	u, err := url.Parse(a.URL)
	if err != nil {
		return err
	}
	if u.Scheme == "wss" && a.Client != nil {
		return nil
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err != nil || !ip.IsLoopback() {
		return errPlain
	}
	return nil
}
