package runner

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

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

// Check asks the app whether it is there and accepts the key. It does not
// disturb a runner that is connected.
func (a App) Check(ctx context.Context) error {
	if err := a.check(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.Replace(a.URL, "ws", "http", 1), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.Key)
	client := a.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusUpgradeRequired: // the key was accepted, and this was not a WebSocket
		return nil
	case http.StatusUnauthorized:
		return ErrRefused
	}
	return fmt.Errorf("the app answered %s", res.Status)
}
