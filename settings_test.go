package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/keychain"
	"github.com/brennanMKE/Shotcaller/internal/runner"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

const testToken = "tok-3n-secret"

// noKeychain is a computer without one.
type noKeychain struct{ keychain.Memory }

func (*noKeychain) Available() bool { return false }

func settingsService(t *testing.T, path string, k keychain.Keychain) *Service {
	t.Helper()
	set, err := openSettings(path, k)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{settings: set,
		earshot:    speech.NewClient("Earshot", set.target("earshot", set.config.Earshot, "")),
		mouthpiece: speech.NewClient("Mouthpiece", set.target("mouthpiece", set.config.Mouthpiece, set.config.Voice))}
	s.history.path = filepath.Join(filepath.Dir(path), "history.db")
	if err := s.history.use(set.config.History); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.history.close)
	return s
}

// speechServer accepts one token, and answers a request to speak with the voice.
func speechServer(t *testing.T, token string) string {
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":{"code":"unauthorized","message":"not `+r.Header.Get("Authorization")+`"}}`)
			return
		}
		if r.URL.Path == "/v1/info" {
			io.WriteString(w, `{"voices":["female","male"]}`)
			return
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		io.WriteString(w, body["voice"])
	}))
	t.Cleanup(web.Close)
	return web.URL
}

func save(t *testing.T, s *Service, changes any) (Settings, error) {
	t.Helper()
	data, err := json.Marshal(changes)
	if err != nil {
		t.Fatal(err)
	}
	return s.SaveSettings(data)
}

type object map[string]any

func TestSaveSettings(t *testing.T) {
	path, k := filepath.Join(t.TempDir(), "config.json"), &keychain.Memory{}
	s := settingsService(t, path, k)
	if v := s.Settings(); v.SetupDone || !v.Keychain || v.Earshot.TokenIn != "" || v.PauseMS != 1200 {
		t.Errorf("first run: got %+v", v)
	}
	url := speechServer(t, testToken)
	v, err := save(t, s, object{"voice": "male", "history": object{"days": 30}, "setup_done": true,
		"mouthpiece": object{"urls": []string{" " + url + "/ ", ""}, "token": testToken + "\n"}})
	if err != nil {
		t.Fatal(err)
	}
	if v.Voice != "male" || !v.History.On || v.History.Days != 30 || !v.SetupDone || v.Language != "" ||
		v.Mouthpiece.TokenIn != "keychain" || !slices.Equal(v.Mouthpiece.URLs, []string{url}) {
		t.Errorf("got %+v", v)
	}
	// It is used at once, and nothing that is not secret has the token.
	if got, err := s.Speak(t.Context(), "Done.", "en"); err != nil || string(got) != "male" {
		t.Errorf("got %q, %v", got, err)
	}
	shown, _ := json.Marshal(v)
	file, _ := os.ReadFile(path)
	if strings.Contains(string(shown)+string(file), testToken) {
		t.Errorf("the token is in %s or %s", shown, file)
	}
	// After a restart, and with a change that does not mention the server.
	s = settingsService(t, path, k)
	if _, err := save(t, s, object{"voice": "female"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Speak(t.Context(), "Done.", "en"); err != nil || string(got) != "female" {
		t.Errorf("got %q, %v", got, err)
	}
	// Another settings file has no claim to the token.
	other := settingsService(t, filepath.Join(t.TempDir(), "config.json"), k)
	os.WriteFile(other.settings.path, file, 0o600)
	other = settingsService(t, other.settings.path, k)
	if _, err := other.Speak(t.Context(), "Done.", "en"); !errors.Is(err, keychain.ErrMissing) {
		t.Errorf("got %v", err)
	}

	for _, bad := range []object{{"voice": "robot"}, {"vioce": "male"}, {"pause_ms": "long"},
		{"earshot": object{"urls": []string{"mac.local"}}},
		{"earshot": object{"token": testToken + " x"}},
		{"earshot": object{"token": testToken, "token_file": path}},
		{"earshot": object{"token_file": filepath.Join(t.TempDir(), "missing")}},
		{"earshot": object{"token_file": "relative"}}} {
		before := s.Settings()
		v, err := save(t, s, bad)
		if err == nil || strings.Contains(err.Error(), testToken) || v.Earshot.TokenIn != before.Earshot.TokenIn || v.Voice != before.Voice {
			t.Errorf("%v: got %+v, %v", bad, v, err)
		}
	}
}

func TestTokenPlaces(t *testing.T) {
	dir, k := t.TempDir(), &keychain.Memory{}
	s := settingsService(t, filepath.Join(dir, "config.json"), k)
	name := s.settings.secret("mouthpiece")
	url := speechServer(t, testToken)
	if _, err := save(t, s, object{"mouthpiece": object{"urls": []string{url}, "token": testToken}}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "token")
	os.WriteFile(file, []byte(testToken+"\n"), 0o600)
	v, err := save(t, s, object{"mouthpiece": object{"token_file": file}})
	if err != nil || v.Mouthpiece.TokenIn != "file" || v.Mouthpiece.TokenFile != file {
		t.Errorf("got %+v, %v", v.Mouthpiece, err)
	}
	if _, err := k.Get(name); !errors.Is(err, keychain.ErrMissing) {
		t.Error("the old token is still in the keychain")
	}
	if _, err := s.Speak(t.Context(), "Done.", "en"); err != nil {
		t.Error(err)
	}
	if got := hide(dir, s.settings.config); !slices.Contains(got, file) {
		t.Errorf("agents can read the token file: %v", got)
	}
	if v, err := save(t, s, object{"mouthpiece": object{"token_file": ""}}); err != nil || v.Mouthpiece.TokenIn != "" {
		t.Errorf("got %+v, %v", v.Mouthpiece, err)
	}

	// Without a keychain, or when it refuses, nothing changes.
	k.Err = errors.New("denied")
	for _, k := range []keychain.Keychain{k, &noKeychain{}} {
		s := settingsService(t, filepath.Join(t.TempDir(), "config.json"), k)
		v, err := save(t, s, object{"voice": "male", "earshot": object{"token": testToken}})
		if err == nil || strings.Contains(err.Error(), testToken) || v.Voice != "female" || v.Earshot.TokenIn != "" {
			t.Errorf("got %+v, %v", v, err)
		}
	}
}

func TestBrokenSettings(t *testing.T) {
	path, k := filepath.Join(t.TempDir(), "config.json"), &keychain.Memory{}
	os.WriteFile(path, []byte("{broken"), 0o600)
	s := settingsService(t, path, k)
	if v := s.Settings(); v.Problem == "" || v.History.On {
		t.Errorf("got %+v", v)
	}
	if _, err := save(t, s, object{"earshot": object{"token": testToken}}); err == nil {
		t.Error("replaced a file it can't read")
	}
	if _, err := k.Get(s.settings.secret("earshot")); err == nil {
		t.Error("the token stayed in the keychain")
	}
	if data, _ := os.ReadFile(path + ".bak"); string(data) != "{broken" {
		t.Errorf("no copy of the file: %q", data)
	}
	os.WriteFile(path, []byte("{}"), 0o600)
	if v, err := save(t, s, object{"history": object{"on": true}}); err != nil || v.Problem != "" || !v.History.On {
		t.Errorf("got %+v, %v", v, err)
	}
	if _, err := os.Stat(s.history.path); err != nil {
		t.Error("history is not used at once")
	}
}

func TestTestServer(t *testing.T) {
	s := settingsService(t, filepath.Join(t.TempDir(), "config.json"), &keychain.Memory{})
	url, token, wrong := speechServer(t, testToken), testToken, "wrong-token"
	try := func(c ServerChange) error { return s.TestServer(t.Context(), "mouthpiece", c) }
	if err := try(ServerChange{URLs: []string{url}, Token: &token}); err != nil {
		t.Error(err)
	}
	if err := try(ServerChange{URLs: []string{url}, Token: &wrong}); err == nil || strings.Contains(err.Error(), wrong) {
		t.Errorf("got %v", err)
	}
	if v := s.Settings(); v.Mouthpiece.TokenIn != "" || slices.Contains(v.Mouthpiece.URLs, url) {
		t.Errorf("a test changed the settings: %+v", v)
	}
	if _, err := save(t, s, object{"mouthpiece": object{"token": token}}); err != nil {
		t.Fatal(err)
	}
	if err := try(ServerChange{URLs: []string{url}}); err != nil {
		t.Errorf("with the saved token: %v", err)
	}
	if err := s.TestServer(t.Context(), "earshot", ServerChange{URLs: []string{url}, Token: &token}); err == nil {
		t.Error("took Mouthpiece for Earshot")
	}
}

func TestEditAgents(t *testing.T) {
	a := testAgents(t, `{"agents":[]}`)
	s := settingsService(t, filepath.Join(filepath.Dir(a.settings), "config.json"), &keychain.Memory{})
	s.agents = a
	offers := func(want string) {
		t.Helper()
		waitUntil(t, a, want, func(st Status) bool {
			if len(st.Runners) != 1 || !st.Runners[0].Online {
				return false
			}
			names := []string{}
			for _, a := range st.Runners[0].Agents {
				names = append(names, a.Name+":"+a.CLI)
			}
			return strings.Join(names, " ") == want
		})
	}
	offers("")
	work := t.TempDir()
	v, err := s.SaveAgent("", runner.Agent{Name: " Elliot ", Workspace: work})
	if err != nil || len(v.Agents) != 1 || v.Runner != "This computer" || v.Problem != "" {
		t.Fatalf("got %+v, %v", v, err)
	}
	offers("Elliot:claude")
	if _, err := s.SaveAgent("", runner.Agent{Name: "Elliot", Workspace: work}); err == nil {
		t.Error("want an error for a second Elliot")
	}
	// A new model keeps the conversation. Another CLI can't continue it.
	id, err := s.history.begin(v.Runner, "Elliot", "1", "hello")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		agent runner.Agent
		same  bool
	}{
		{runner.Agent{Name: "Elliot", Workspace: work, Model: "haiku"}, true},
		{runner.Agent{Name: "Elliot", Workspace: work, CLI: "codex"}, false},
	} {
		if _, err := s.SaveAgent("Elliot", c.agent); err != nil {
			t.Fatal(err)
		}
		if now, err := s.CurrentConversation(v.Runner, "Elliot"); err != nil || (now != nil && now.ID == id) != c.same {
			t.Errorf("%+v: got %+v, %v", c.agent, now, err)
		}
	}
	offers("Elliot:codex")
	if v, err := s.RemoveAgent("Elliot"); err != nil || len(v.Agents) != 0 {
		t.Errorf("got %+v, %v", v, err)
	}
	offers("")
	a.close()
	if _, err := s.SaveAgent("", runner.Agent{Name: "Late", Workspace: work}); err != nil {
		t.Error(err)
	}
	if a.runner.Launch.Hide == nil {
		t.Error("the runner was not told what to hide")
	}
}
