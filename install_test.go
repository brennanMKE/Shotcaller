//go:build !windows

package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/keychain"
	"github.com/brennanMKE/Shotcaller/internal/setup"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// Both servers are installed by stand-ins for their programs, and the app then
// uses them with the tokens it was given.
func TestInstallServers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := settingsService(t, path, &keychain.Memory{})
	if s.InstallPlan(t.Context()).Available || s.Install() == nil {
		t.Error("installs without the programs")
	}
	program := func(kind, url string) setup.Program {
		file := filepath.Join(t.TempDir(), kind)
		script := `#!/bin/sh
case "$1 $2" in
"setup --plan") echo '{"event":"plan","steps":[{"id":"model","bytes":21}]}' ;;
"setup --json") echo '{"event":"done","url":"` + url + `"}' ;;
"token create") echo ` + testToken + ` > "$5"; echo "$3" > "$0.name" ;;
esac
`
		if err := os.WriteFile(file, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		return setup.Program{Kind: kind, Path: file}
	}
	mouth := speechServer(t, testToken)
	ear := program("earshot", mouth) // says that it has voices, so it is refused
	s.installing.programs = []setup.Program{ear, program("mouthpiece", mouth)}
	told := make(chan setup.Progress, 100)
	s.installing.tell = func(p setup.Progress) { told <- p }
	if plan := s.InstallPlan(t.Context()); !plan.Available || plan.Bytes != 42 || plan.Problem != "" {
		t.Errorf("plan: %+v", plan)
	}
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	var last setup.Progress
	for last.State != "failed" && last.State != "done" {
		select {
		case last = <-told:
		case <-time.After(10 * time.Second):
			t.Fatal("it does not end")
		}
	}
	if last.State != "failed" || !strings.Contains(last.Problem, "token") || s.InstallProgress().State != "failed" {
		t.Errorf("ended with %+v", last)
	}
	// The one that works is in use.
	if err := s.CheckMouthpiece(t.Context()); err != nil {
		t.Error(err)
	}
	if got := s.Settings(); got.Mouthpiece.URLs[0] != mouth || got.Mouthpiece.TokenIn != "file" || got.Earshot.TokenIn != "" {
		t.Errorf("settings: %+v", got)
	}
	name, _ := os.ReadFile(ear.Path + ".name")
	if !strings.HasPrefix(string(name), "Shotcaller on this Mac (") {
		t.Errorf("the token is called %q", name)
	}
	s.StopInstall() // nothing runs

	if !s.InstallPlan(t.Context()).Installed {
		t.Error("it doesn't know that it installed them")
	}
	if err := s.RemoveServers(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); got.Mouthpiece.TokenIn != "" || s.InstallPlan(t.Context()).Installed {
		t.Errorf("after removing them: %+v", got)
	}
	if s.RemoveServers(t.Context()) == nil {
		t.Error("removes what it hasn't installed")
	}
}

func TestLanguages(t *testing.T) {
	info := func(body string) *speech.Client {
		web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		t.Cleanup(web.Close)
		return speech.NewClient("x", speech.Target{URLs: []string{web.URL}})
	}
	s := &Service{earshot: info(`{"languages":["af","ko","en","de"]}`), mouthpiece: info(`{"languages":["en","de","ko","xx"]}`)}
	if got, err := s.Languages(t.Context()); err != nil || strings.Join(got, " ") != "de en ko" {
		t.Errorf("got %v, %v", got, err)
	}
}
