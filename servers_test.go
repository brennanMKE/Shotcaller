package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/discover"
	"github.com/brennanMKE/Shotcaller/internal/keychain"
)

func TestServers(t *testing.T) {
	serve := func(health string, info http.HandlerFunc) string {
		web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/healthz" {
				if r.Header.Get("Authorization") != "" {
					t.Error("a token was sent to /healthz")
				}
				io.WriteString(w, health)
				return
			}
			info(w, r)
		}))
		t.Cleanup(web.Close)
		return web.URL
	}
	voices := func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"voices":["female"]}`) }
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	never := func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("a server that nobody chose was asked for %s", r.URL.Path)
	}
	closed := httptest.NewServer(nil)
	closed.Close()

	s := settingsService(t, filepath.Join(t.TempDir(), "config.json"), &keychain.Memory{})
	s.finding.look = func(context.Context, string) ([]discover.Server, []discover.Record, error) {
		t.Error("searched without being asked")
		return nil, nil, nil
	}
	busy, works := serve("ok 1.0\n", status(503)), serve("ok 1.2\n", voices)
	urls := []string{closed.URL, busy, works, serve("ok 1.3\n", status(401)), serve("<html>", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "<html>") })}
	if _, err := save(t, s, map[string]any{"mouthpiece": map[string]any{"urls": urls}, "earshot": map[string]any{"urls": []string{works}}}); err != nil {
		t.Fatal(err)
	}
	states := func(rows []ServerRow) (out []string) {
		for _, r := range rows {
			state := r.State + " " + r.Version
			if r.InUse {
				state += " in use"
			}
			out = append(out, state)
		}
		return out
	}
	got := s.Servers(t.Context(), false, false)
	if want := []string{"unreachable ", "unable 1.0", "works 1.2 in use", "needs_token 1.3", "other "}; !reflect.DeepEqual(states(got.Mouthpiece), want) {
		t.Errorf("got %q, want %q", states(got.Mouthpiece), want)
	}
	if len(got.Earshot) != 1 || got.Earshot[0].State != "other" || !strings.Contains(got.Earshot[0].Problem, "swapped") {
		t.Errorf("swapped: got %+v", got.Earshot)
	}

	if _, err := save(t, s, map[string]any{"mouthpiece": map[string]any{"token": testToken}, "discovery": true}); err != nil || !s.Settings().Discovery {
		t.Fatal(err)
	}
	s.settings.tokens = map[string]string{} // as after a start
	s.settings.keychain = noReading{s.settings.keychain, t}
	got = s.Servers(t.Context(), false, true)
	if want := []string{"unreachable ", "works 1.0 in use", "works 1.2", "works 1.3", "other "}; !reflect.DeepEqual(states(got.Mouthpiece), want) {
		t.Errorf("quiet: got %q, want %q", states(got.Mouthpiece), want)
	}
	s.settings.keychain = s.settings.keychain.(noReading).Keychain
	fresh := serve("ok 2.0\n", never)
	s.finding.look = func(_ context.Context, kind string) ([]discover.Server, []discover.Record, error) {
		if kind == "earshot" {
			return nil, nil, errors.New("no network")
		}
		return []discover.Server{
			{Name: "Studio", URL: strings.ToUpper(works[:4]) + works[4:] + "/", Unable: true, Version: "1.2 (abc)"},
			{Name: "Den", URL: fresh, Token: true},
			{Name: "Gone", URL: closed.URL + "/other"},
			{Name: "Page", URL: serve("<html>", never)},
			{Name: "Bad", URL: "http://me:secret@den.local"},
		}, []discover.Record{{Service: "_mouthpiece._tcp", Name: "Den"}}, nil
	}
	got = s.Servers(t.Context(), true, false)
	want := []string{"unreachable ", "unable 1.0", "unable 1.2 (abc)", "token_refused 1.3", "other ", "found ", "unreachable ", "other "}
	if !reflect.DeepEqual(states(got.Mouthpiece), want) || got.Problem != "no network" {
		t.Errorf("got %q (%s), want %q", states(got.Mouthpiece), got.Problem, want)
	}
	if r := got.Mouthpiece[2]; r.Name != "Studio" || !r.Saved || !r.Found {
		t.Errorf("saved and found: got %+v", r)
	}
	if r := got.Mouthpiece[5]; r.Saved || !r.Token || r.InUse {
		t.Errorf("only found: got %+v", r)
	}
	if raw := s.FoundRecords(); len(raw) != 1 || raw[0].Name != "Den" {
		t.Errorf("records: got %+v", raw)
	}
}

func TestSame(t *testing.T) {
	const at = "http://m2.example.ts.net/earshot"
	for address, want := range map[string]bool{
		"https://m2.example.ts.net/earshot": true, "https://M2.example.ts.net:443/earshot/": true, "http://m2.example.ts.net:80/earshot": true,
		"https://m1.example.ts.net/earshot": false, "https://m2.example.ts.net/mouthpiece": false, "http://m2.example.ts.net:8090/earshot": false,
	} {
		if same(at, address) != want {
			t.Errorf("%s: got %v", address, !want)
		}
	}
	if same("http://a.local:8090", "https://a.local:8090") || same("http://a.local:8090", "http://a.local:8091") {
		t.Error("another port or protocol")
	}
	// What the person chose stays.
	rows := merge(t.Context(), []ServerRow{{URL: at, Saved: true, State: "works"}}, []discover.Server{{Name: "m2", URL: "https://m2.example.ts.net/earshot"}})
	if len(rows) != 1 || rows[0].URL != at || !rows[0].Found || rows[0].Name != "m2" {
		t.Errorf("got %+v", rows)
	}
}

func TestOpen(t *testing.T) {
	for address, want := range map[string]bool{
		"http://studio.local:8090": true, "http://192.168.1.5": true, "https://studio.local": false,
		"http://127.0.0.1:8090": false, "http://attic.example.ts.net:8090": false, "http://ts.net.example": true,
	} {
		if open(address) != want {
			t.Errorf("%s: got %v", address, !want)
		}
	}
}

// noReading is a keychain that would ask the person for permission.
type noReading struct {
	keychain.Keychain
	t *testing.T
}

func (k noReading) Get(string) (string, error) {
	k.t.Error("the keychain was read")
	return "", nil
}
