package main

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/discover"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// ServerRow is a speech server that is saved, that announces itself on the
// network, or both.
type ServerRow struct {
	Name  string `json:"name"`
	URL   string `json:"url"`
	Saved bool   `json:"saved"`
	Found bool   `json:"found"`
	// State of a saved server is "works", "unreachable", "needs_token",
	// "token_refused", "unable" or "other" (another kind of server). One that is
	// only found is "found", or "unreachable".
	State   string `json:"state"`
	Problem string `json:"problem"` // in words, unless it works
	Version string `json:"version"`
	Token   bool   `json:"token"`  // it says that it needs one
	Unable  bool   `json:"unable"` // it says that it can't do its work now
	Open    bool   `json:"open"`   // others on the network could listen
	InUse   bool   `json:"inUse"`  // requests go there
}

// ServerList has both kinds. Problem says why the network could not be searched.
type ServerList struct {
	Earshot    []ServerRow `json:"earshot"`
	Mouthpiece []ServerRow `json:"mouthpiece"`
	Problem    string      `json:"problem"`
}

// finding looks for servers on the local network.
type finding struct {
	look func(ctx context.Context, kind string) ([]discover.Server, []discover.Record, error) // nil for the real network

	mu  sync.Mutex
	raw map[string][]discover.Record // from the last search
}

func (f *finding) search(ctx context.Context, kind string) ([]discover.Server, error) {
	look := f.look
	if look == nil {
		look = discover.Finder{}.Look
	}
	found, raw, err := look(ctx, kind)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.raw == nil {
		f.raw = map[string][]discover.Record{}
	}
	f.raw[kind] = raw
	return found, err
}

// FoundRecords is what servers announced at the last search.
func (s *Service) FoundRecords() []discover.Record {
	s.finding.mu.Lock()
	defer s.finding.mu.Unlock()
	return append(append([]discover.Record{}, s.finding.raw["earshot"]...), s.finding.raw["mouthpiece"]...)
}

// Servers says how each saved speech server is. With search, it also looks for
// two seconds for servers on the local network. Search only when a person has
// asked for it: macOS may then ask them for permission.
//
// With quiet, a token that is still in the keychain stays there, because reading
// it could ask the person something. Then "works" only means that it answers.
//
// Only saved servers get a token. Anyone on the network can announce another.
func (s *Service) Servers(ctx context.Context, search, quiet bool) ServerList {
	s.settings.mu.Lock()
	now := s.settings.config
	s.settings.mu.Unlock()
	var out ServerList
	var problems [2]error
	var wait sync.WaitGroup
	for i, k := range []struct {
		kind, label string
		server      config.Server
		rows        *[]ServerRow
	}{{"earshot", "Earshot", now.Earshot, &out.Earshot}, {"mouthpiece", "Mouthpiece", now.Mouthpiece, &out.Mouthpiece}} {
		wait.Go(func() {
			var found []discover.Server
			var both sync.WaitGroup
			if search {
				both.Go(func() { found, problems[i] = s.finding.search(ctx, k.kind) })
			}
			saved := make([]ServerRow, len(k.server.URLs))
			for i, address := range k.server.URLs {
				both.Go(func() { saved[i] = s.checkSaved(ctx, k.kind, k.label, address, k.server, quiet) })
			}
			both.Wait()
			*k.rows = merge(ctx, saved, found)
		})
	}
	wait.Wait()
	if err := cmp.Or(problems[0], problems[1]); err != nil {
		out.Problem = err.Error()
	}
	return out
}

func (s *Service) checkSaved(ctx context.Context, kind, label, address string, server config.Server, quiet bool) ServerRow {
	r := ServerRow{Name: address, URL: address, Saved: true, Open: open(address), State: "works"}
	if u, err := url.Parse(address); err == nil {
		r.Name = u.Hostname()
	}
	var answer *speech.Error
	if quiet && !s.settings.atHand(kind, server) {
		var err error
		if r.Version, err = speech.Health(ctx, address); err != nil && !errors.As(err, &answer) {
			r.State, r.Problem = "unreachable", err.Error()
			if errors.Is(err, speech.ErrOther) {
				r.State = "other"
			}
		}
		return r
	}
	var version sync.WaitGroup
	version.Go(func() { r.Version, _ = speech.Health(ctx, address) })
	server.URLs = []string{address}
	soon, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := speech.NewClient(label, s.settings.target(kind, server, "")).Check(soon)
	version.Wait()
	if err == nil {
		return r
	}
	r.Problem = err.Error()
	switch {
	case errors.Is(err, speech.ErrOther):
		r.State = "other"
	case !errors.As(err, &answer):
		r.State = "unreachable"
	case answer.Status == 401 || answer.Status == 403:
		r.State, r.Token = "token_refused", true
		if server.TokenFile == "" && !server.Keychain {
			r.State = "needs_token"
		}
	case answer.Status == 503:
		r.State = "unable"
	default:
		r.State = "other"
	}
	if r.State == "unreachable" && r.Version != "" { // for example, the token can't be read
		r.State = "token_refused"
	}
	return r
}

// merge puts what was found into the saved rows, and the rest after them.
func merge(ctx context.Context, rows []ServerRow, found []discover.Server) []ServerRow {
	for _, f := range found {
		if (config.Server{URLs: []string{f.URL}}).Check() != nil {
			continue
		}
		if i := slices.IndexFunc(rows, func(r ServerRow) bool { return same(r.URL, f.URL) }); i >= 0 {
			r := &rows[i]
			if r.Found {
				continue
			}
			r.Name, r.Found, r.Token, r.Unable, r.Version = f.Name, true, r.Token || f.Token, f.Unable, cmp.Or(f.Version, r.Version)
			if f.Unable && r.State == "works" {
				r.State = "unable"
			}
			continue
		}
		rows = append(rows, ServerRow{Name: f.Name, URL: f.URL, Found: true, State: "found", Token: f.Token, Unable: f.Unable, Version: f.Version, Open: open(f.URL)})
	}
	var wait sync.WaitGroup
	for i := range rows {
		if r := &rows[i]; !r.Saved {
			wait.Go(func() {
				if _, err := speech.Health(ctx, r.URL); err != nil {
					r.State, r.Problem = "unreachable", err.Error()
					if errors.Is(err, speech.ErrOther) {
						r.State = "other"
					}
				}
			})
		}
	}
	wait.Wait()
	for i := range rows { // requests go to the next one only if one doesn't answer
		if r := &rows[i]; r.Saved && r.State != "unreachable" && r.State != "unable" {
			r.InUse = r.State == "works"
			break
		}
	}
	return rows
}

// open says whether others on the network could listen. Tailscale encrypts by
// itself.
func open(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "http" && !strings.HasSuffix(strings.ToLower(u.Hostname()), ".ts.net") && !slices.Contains([]string{"127.0.0.1", "::1", "localhost"}, u.Hostname())
}

// same says whether two addresses are of one server. One that can be reached
// with both http and https, at their usual ports, is the same.
func same(a, b string) bool {
	clean := func(address string) string {
		u, err := url.Parse(address)
		if err != nil {
			return address
		}
		port := u.Port()
		if port == map[string]string{"http": "80", "https": "443"}[u.Scheme] {
			port = ""
		}
		if port != "" {
			port = u.Scheme + ":" + port
		}
		return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".") + " " + port + strings.TrimRight(u.Path, "/")
	}
	return clean(a) == clean(b)
}
