package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/keychain"
)

// The pages arrive with the saved colors, also after a change and a restart.
func TestThemedPages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{"voice":"male"}`), 0o600) // from before there were themes
	s := settingsService(t, path, &keychain.Memory{})
	assets := os.DirFS("frontend")
	get := func(s *Service, url string) string {
		t.Helper()
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next "+r.URL.Path) })
		w := httptest.NewRecorder()
		themed(assets, func() config.Options { return s.Settings().Options }, next).ServeHTTP(w, httptest.NewRequest("GET", url, nil))
		return w.Body.String()
	}
	for _, url := range []string{"/", "/index.html", "/developer.html"} {
		if page := get(s, url); !strings.Contains(page, `<html lang="en" data-theme="green" data-mode="system">`) || !strings.Contains(page, "</html>") {
			t.Errorf("%s: got %.200s", url, page)
		}
	}
	if got := get(s, "/style.css"); got != "next /style.css" {
		t.Errorf("got %.200s", got)
	}

	v, err := save(t, s, object{"theme": "blue", "appearance": "dark"})
	if err != nil || v.Theme != "blue" || v.Appearance != "dark" || v.Voice != "male" {
		t.Fatalf("got %+v, %v", v, err)
	}
	for _, s := range []*Service{s, settingsService(t, path, &keychain.Memory{})} { // at once, and after a restart
		if page := get(s, "/"); !strings.Contains(page, `<html lang="en" data-theme="blue" data-mode="dark">`) {
			t.Errorf("got %.200s", page)
		}
	}
	// What is not a theme is refused, and the colors stay.
	for _, bad := range []object{{"theme": "neon"}, {"appearance": "dim"}, {"theme": `"><script>`}} {
		if v, err := save(t, s, bad); err == nil || v.Theme != "blue" || v.Appearance != "dark" {
			t.Errorf("%v: got %+v, %v", bad, v, err)
		}
	}
	// A file with a theme of another version opens with the default.
	os.WriteFile(path, []byte(`{"theme":"neon","appearance":"dark"}`), 0o600)
	if page := get(settingsService(t, path, &keychain.Memory{}), "/"); !strings.Contains(page, `data-theme="green" data-mode="dark"`) {
		t.Errorf("got %.200s", page)
	}
}

// Every page that themed changes starts as it expects.
func TestPagesStart(t *testing.T) {
	for _, name := range []string{"index.html", "developer.html"} {
		if page, err := os.ReadFile(filepath.Join("frontend", name)); err != nil || strings.Count(string(page), pageStart) != 1 {
			t.Errorf("%s: %v, or not exactly one %s", name, err, pageStart)
		}
	}
}
