// Package listener accepts runners on other computers: over TLS, and only on
// the network address that the owner has chosen.
package listener

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/private"
)

// DefaultPort is used when the settings name none.
const DefaultPort = 47800

// Errors that a person can do something about.
var (
	ErrPort    = errors.New("the port must be between 1 and 65535")
	ErrAddress = errors.New("choose one of this computer's addresses")
	ErrEvery   = errors.New("this address means every network interface: choose that explicitly")
	ErrListen  = errors.New("can't listen there")
	ErrOff     = errors.New("choose an address to listen on first")
	ErrNetwork = errors.New("this computer has no network address now")
)

const retry = 5 * time.Second // while the address is missing, such as before a VPN is up

// Settings say where to listen. The zero value means nowhere.
type Settings struct {
	Address string `json:"address"` // one address of this computer
	Port    int    `json:"port"`
	// Every listens on every interface, now and later ones too. Address is
	// then the one that runners are told, or empty for the best one.
	Every bool `json:"every"`
}

func (s Settings) on() bool { return s.Every || s.Address != "" }

func (s Settings) hostPort() string {
	if s.Every {
		return net.JoinHostPort("", strconv.Itoa(s.Port))
	}
	return net.JoinHostPort(s.Address, strconv.Itoa(s.Port))
}

// host is the address that runners are told.
func (s Status) host() string {
	if s.Every && !s.has(s.Address) {
		return best(s.Addresses)
	}
	return s.Address
}

func (s Status) has(address string) bool {
	return slices.ContainsFunc(s.Addresses, func(a Address) bool { return a.Address == address })
}

// check completes the settings, or says what is wrong with them.
func (s *Settings) check() error {
	if s.Port == 0 {
		s.Port = DefaultPort
	}
	if s.Port < 0 || s.Port > 65535 {
		return ErrPort
	}
	if s.Address == "" {
		return nil
	}
	a, err := netip.ParseAddr(s.Address)
	if err != nil {
		return ErrAddress
	}
	if a = a.Unmap(); a.IsUnspecified() {
		if s.Every {
			s.Address = ""
			return nil
		}
		return ErrEvery
	}
	s.Address = a.String()
	return nil
}

// Status is what the page shows about the listener.
type Status struct {
	Settings
	Listening bool      `json:"listening"`
	Problem   string    `json:"problem"`
	Addresses []Address `json:"addresses"` // to choose from
}

// Listener serves one handler.
type Listener struct {
	path     string // of the settings
	cert     tls.Certificate
	handler  http.Handler
	onChange func()

	setting sync.Mutex // one change at a time

	mu       sync.Mutex
	settings Settings
	serving  bool
	problem  string
	stop     func() // ends the server and its connections
}

// Open reads the settings and the certificate from dir. Nothing listens before
// Start.
func Open(dir string, handler http.Handler, onChange func()) (*Listener, error) {
	l := &Listener{path: filepath.Join(dir, "listener.json"), handler: handler, onChange: onChange, stop: func() {}}
	data, err := os.ReadFile(l.path)
	if err == nil {
		if err = json.Unmarshal(data, &l.settings); err == nil {
			err = l.settings.check()
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", l.path, err)
	}
	if l.cert, err = pairing.LoadCertificate(filepath.Join(dir, "certificate.pem")); err != nil {
		return nil, err
	}
	return l, nil
}

// Start listens if the owner has chosen to. While the address is missing, it
// tries again.
func (l *Listener) Start() {
	l.setting.Lock()
	defer l.setting.Unlock()
	if l.settings.on() {
		l.start(nil)
	}
}

// Set changes where to listen and drops every connection. If the new address
// can't be used, everything stays as it was.
func (l *Listener) Set(s Settings) error {
	if err := s.check(); err != nil {
		return err
	}
	l.setting.Lock()
	defer l.setting.Unlock()
	old := l.settings
	l.halt()
	var socket net.Listener
	var err error
	if s.on() {
		socket, err = net.Listen("tcp", s.hostPort())
	}
	if err == nil {
		var data []byte
		if data, err = json.MarshalIndent(s, "", "  "); err == nil {
			err = private.WriteFile(l.path, append(data, '\n'))
		}
	}
	if err != nil {
		if socket != nil {
			socket.Close()
		}
		if old.on() {
			l.start(nil)
		}
		return fmt.Errorf("%w: %w", ErrListen, err)
	}
	l.mu.Lock()
	l.settings = s
	l.mu.Unlock()
	if s.on() {
		l.start(socket)
	}
	l.onChange()
	return nil
}

// Close stops listening and drops every connection.
func (l *Listener) Close() {
	l.setting.Lock()
	defer l.setting.Unlock()
	l.halt()
}

func (l *Listener) halt() {
	l.stop()
	l.stop = func() {}
	l.report(false, "")
}

func (l *Listener) report(serving bool, problem string) {
	l.mu.Lock()
	changed := l.serving != serving || l.problem != problem
	l.serving, l.problem = serving, problem
	l.mu.Unlock()
	if changed {
		l.onChange()
	}
}

// start serves on a socket, or opens one, until l.stop.
func (l *Listener) start(socket net.Listener) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	l.stop = func() { cancel(); <-done }
	address := l.settings.hostPort()
	if socket != nil {
		l.report(true, "") // now, because the owner may ask for a code at once
	}
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			var err error
			if socket == nil {
				socket, err = net.Listen("tcp", address)
			}
			if err == nil {
				l.report(true, "")
				err = l.serve(ctx, socket)
				socket = nil
			}
			if ctx.Err() != nil {
				return
			}
			l.report(false, err.Error())
			select {
			case <-ctx.Done():
			case <-time.After(retry):
			}
		}
	}()
}

func (l *Listener) serve(ctx context.Context, socket net.Listener) error {
	server := &http.Server{
		Handler:           l.handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second, // does not apply to a WebSocket
		MaxHeaderBytes:    16 << 10,
		// Handlers see the end of ctx, and so end their WebSockets.
		BaseContext:  func(net.Listener) context.Context { return ctx },
		TLSConfig:    &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{l.cert}},
		TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}, // WebSockets need HTTP/1.1
		ErrorLog:     log.New(io.Discard, "", 0),                               // strangers must not fill the log
	}
	defer context.AfterFunc(ctx, func() { server.Close() })()
	return server.ServeTLS(&limited{Listener: socket, open: map[string]int{}}, "", "")
}

// Status says what the listener is doing.
func (l *Listener) Status() Status {
	addresses := Addresses()
	l.mu.Lock()
	defer l.mu.Unlock()
	s := Status{Settings: l.settings, Listening: l.serving, Problem: l.problem, Addresses: addresses}
	if s.Port == 0 {
		s.Port = DefaultPort
	}
	if s.Listening && !s.Every && !s.has(s.Address) {
		s.Problem = "this computer does not have the address " + s.Address + " now"
	}
	return s
}

// Invite returns an invite for a code, which names where to connect.
func (l *Listener) Invite(code string) (pairing.Invite, error) {
	s := l.Status()
	if !s.Listening {
		return pairing.Invite{}, ErrOff
	}
	host := s.host()
	if host == "" {
		return pairing.Invite{}, ErrNetwork
	}
	return pairing.Invite{Address: net.JoinHostPort(host, strconv.Itoa(s.Port)), Code: code, Fingerprint: pairing.Fingerprint(l.cert)}, nil
}
