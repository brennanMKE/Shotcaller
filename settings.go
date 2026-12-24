package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/discover"
	"github.com/brennanMKE/Shotcaller/internal/keychain"
	"github.com/brennanMKE/Shotcaller/internal/local"
	"github.com/brennanMKE/Shotcaller/internal/private"
	"github.com/brennanMKE/Shotcaller/internal/runner"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

const maxToken = 2000 // Windows keeps at most 2560 bytes

// settings is the settings file and the tokens in the keychain.
type settings struct {
	path     string // absolute
	keychain keychain.Keychain

	saving  sync.Mutex // held until a change is in use, so they are used in order
	mu      sync.Mutex // held during a whole change
	config  config.Config
	problem string // why the file could not be used

	tokenMu sync.Mutex        // held while the keychain asks the person
	tokens  map[string]string // from the keychain, by server
}

func openSettings(path string, k keychain.Keychain) (*settings, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	s := &settings{path: path, keychain: k, tokens: map[string]string{}}
	if s.config, err = config.Load(path); err != nil {
		s.problem = err.Error()
	}
	return s, nil
}

func (s *settings) dir() string { return filepath.Dir(s.path) }

// check returns everything that is wrong at the start. It leaves the keychain
// alone, because that could ask the person something before the window opens.
func (s *settings) check() error {
	var problems []error
	if s.problem != "" {
		problems = append(problems, errors.New(s.problem))
	}
	for _, server := range []config.Server{s.config.Earshot, s.config.Mouthpiece} {
		if _, err := server.Token(); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// hide lists what agents must not read.
func hide(dir string, c config.Config) []string {
	out := []string{dir}
	for _, file := range []string{c.Earshot.TokenFile, c.Mouthpiece.TokenFile} {
		if file != "" {
			out = append(out, file)
		}
	}
	return out
}

// secret names a server's token in the keychain. The path is part of it, so the
// app never sends a token to servers from another settings file, which an agent
// could have written.
func (s *settings) secret(server string) string { return server + " " + s.path }

// target returns where a server's client sends requests.
func (s *settings) target(name string, server config.Server, voice string) speech.Target {
	return speech.Target{URLs: server.URLs, Voice: voice, Token: func() (string, error) { return s.token(name, server) }}
}

func (s *settings) token(name string, server config.Server) (string, error) {
	if server.TokenFile != "" || !server.Keychain {
		return server.Token()
	}
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if token, ok := s.tokens[name]; ok {
		return token, nil
	}
	token, err := s.keychain.Get(s.secret(name))
	if err == nil {
		s.tokens[name] = token
	}
	return token, err
}

func (s *settings) setToken(name, token string) error {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if !s.keychain.Available() {
		return errors.New("this computer has no keychain that can be used: choose a token file instead")
	}
	if err := s.keychain.Set(s.secret(name), token); err != nil {
		return fmt.Errorf("the token could not be saved in the keychain: %w", err)
	}
	s.tokens[name] = token
	return nil
}

func (s *settings) deleteToken(name string) error {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	delete(s.tokens, name)
	if err := s.keychain.Delete(s.secret(name)); err != nil {
		return fmt.Errorf("the settings are saved, but the old token is still in the keychain: %w", err)
	}
	return nil
}

// ServerView is what the page sees of a speech server. TokenIn is "file",
// "keychain", or empty for no token.
type ServerView struct {
	URLs      []string `json:"urls"`
	TokenFile string   `json:"token_file"`
	TokenIn   string   `json:"token_in"`
}

func viewServer(s config.Server) ServerView {
	v := ServerView{URLs: append([]string{}, s.URLs...), TokenFile: s.TokenFile}
	switch {
	case s.TokenFile != "":
		v.TokenIn = "file"
	case s.Keychain:
		v.TokenIn = "keychain"
	}
	return v
}

// Settings is what the page sees.
type Settings struct {
	Earshot    ServerView `json:"earshot"`
	Mouthpiece ServerView `json:"mouthpiece"`
	config.Options
	Keychain bool   `json:"keychain"` // tokens can be saved in one
	File     string `json:"file"`
	Problem  string `json:"problem"` // the file has a mistake; if it is not JSON, saving fails too
}

// ServerChange has the new values for a speech server. Fields left out stay as
// they are. A token that is not empty goes to the keychain and replaces the
// file; an empty one is removed from the keychain.
type ServerChange struct {
	URLs      []string `json:"urls"`
	TokenFile *string  `json:"token_file"`
	Token     *string  `json:"token"`
}

// change is what the page sends. Fields left out stay as they are.
type change struct {
	Earshot    *ServerChange `json:"earshot"`
	Mouthpiece *ServerChange `json:"mouthpiece"`
	config.Options
}

// apply returns the changed server, and the token to save, if there is one.
func (c *ServerChange) apply(s config.Server) (config.Server, string, error) {
	if c == nil {
		return s, "", nil
	}
	if c.URLs != nil {
		s.URLs = []string{}
		for _, u := range c.URLs {
			if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" {
				s.URLs = append(s.URLs, u)
			}
		}
		if err := s.Check(); err != nil {
			return s, "", err
		}
	}
	token := ""
	if c.Token != nil {
		token = strings.TrimSpace(*c.Token)
		if s.Keychain = token != ""; s.Keychain {
			s.TokenFile = ""
		}
	}
	if c.TokenFile != nil {
		file := strings.TrimSpace(*c.TokenFile)
		if file != "" && token != "" {
			return s, "", errors.New("give a token or a token file, not both")
		}
		if file != "" && !filepath.IsAbs(file) {
			return s, "", errors.New("the token file needs its whole path")
		}
		if s.TokenFile = file; file != "" {
			s.Keychain = false
			var err error
			if token, err = s.Token(); err != nil {
				return s, "", err
			}
		}
	}
	bad := func(r rune) bool { return r <= ' ' || r > '~' }
	if len(token) > maxToken || strings.ContainsFunc(token, bad) {
		return s, "", errors.New("that is not a token: it is too long, or has a space or an unusual character")
	}
	if s.TokenFile != "" {
		token = ""
	}
	return s, token, nil
}

// change saves what the page sent, and returns the settings before and after.
func (s *settings) change(data json.RawMessage) (before, after config.Config, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before = s.config
	c := change{Options: before.Options}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return before, before, fmt.Errorf("the page sent settings that can't be used: %w", err)
	}
	after = before
	after.Options = c.Options
	servers := []struct {
		name   string
		change *ServerChange
		from   config.Server
		to     *config.Server
		token  string
	}{
		{name: "earshot", change: c.Earshot, from: before.Earshot, to: &after.Earshot},
		{name: "mouthpiece", change: c.Mouthpiece, from: before.Mouthpiece, to: &after.Mouthpiece},
	}
	for i := range servers {
		v := &servers[i]
		if *v.to, v.token, err = v.change.apply(v.from); err != nil {
			return before, before, fmt.Errorf("%s: %w", v.name, err)
		}
	}
	if err := after.Check(); err != nil {
		return before, before, err
	}
	if s.problem != "" { // saving replaces what could not be read
		if data, err := os.ReadFile(s.path); err == nil {
			if err := private.WriteFile(s.path+".bak", data); err != nil {
				return before, before, err
			}
		}
	}
	for _, v := range servers {
		if v.token != "" {
			if err := s.setToken(v.name, v.token); err != nil {
				return before, before, err
			}
		}
	}
	if err := config.Save(s.path, after); err != nil {
		for _, v := range servers {
			if v.token != "" && !v.from.Keychain {
				_ = s.deleteToken(v.name)
			}
		}
		return before, before, err
	}
	s.config, s.problem = after, ""
	for _, v := range servers {
		if v.from.Keychain && !v.to.Keychain {
			err = errors.Join(err, s.deleteToken(v.name))
		}
	}
	return before, after, err
}

func (s *settings) view() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Settings{Earshot: viewServer(s.config.Earshot), Mouthpiece: viewServer(s.config.Mouthpiece),
		Options: s.config.Options, Keychain: s.keychain.Available(), File: s.path, Problem: s.problem}
}

// Settings returns the settings, without tokens.
func (s *Service) Settings() Settings { return s.settings.view() }

// SaveSettings changes the settings that are in the object, and uses them at
// once. See change for its fields.
func (s *Service) SaveSettings(changes json.RawMessage) (Settings, error) {
	s.settings.saving.Lock()
	defer s.settings.saving.Unlock()
	before, after, err := s.settings.change(changes)
	s.earshot.Use(s.settings.target("earshot", after.Earshot, ""))
	s.mouthpiece.Use(s.settings.target("mouthpiece", after.Mouthpiece, after.Voice))
	if after.History != before.History {
		err = errors.Join(err, s.history.use(after.History))
	}
	dir := s.settings.dir()
	if now := hide(dir, after); s.agents != nil && !slices.Equal(now, hide(dir, before)) {
		s.agents.restart(now)
	}
	return s.settings.view(), err
}

// TestServer tries to reach "earshot" or "mouthpiece" with values that are not
// saved. Without a token or a token file it uses the saved one.
func (s *Service) TestServer(ctx context.Context, name string, c ServerChange) error {
	s.settings.mu.Lock()
	now := s.settings.config
	s.settings.mu.Unlock()
	saved, label := now.Earshot, "Earshot"
	switch name {
	case "earshot":
	case "mouthpiece":
		saved, label = now.Mouthpiece, "Mouthpiece"
	default:
		return errors.New("there is no such server")
	}
	server, token, err := c.apply(saved)
	if err != nil {
		return err
	}
	to := s.settings.target(name, server, "")
	if token != "" {
		to.Token = func() (string, error) { return token, nil }
	}
	return speech.NewClient(label, to).Check(ctx)
}

// FindServers looks for "earshot" or "mouthpiece" on the local network. Call it
// only when a person asks for it: macOS may then ask them for permission.
func (s *Service) FindServers(ctx context.Context, name string) ([]discover.Server, error) {
	if name != "earshot" && name != "mouthpiece" {
		return nil, errors.New("there is no such server")
	}
	return discover.Finder{}.Find(ctx, name)
}

// LocalAgents are the agents on this computer, as its owner set them up.
type LocalAgents struct {
	Runner  string         `json:"runner"`
	Agents  []runner.Agent `json:"agents"`
	File    string         `json:"file"`
	Problem string         `json:"problem"` // why the runner refuses the file
}

func (s *settings) runnerFile() string { return filepath.Join(s.dir(), "runner.json") }

// LocalAgents returns the agents that the page can edit.
func (s *Service) LocalAgents() LocalAgents {
	file := s.settings.runnerFile()
	c, err := local.Settings(file)
	out := LocalAgents{Runner: c.Name, Agents: append([]runner.Agent{}, c.Agents...), File: file}
	if err != nil {
		out.Problem = err.Error()
	}
	return out
}

// SaveAgent replaces the agent called name, or adds one if name is empty. The
// runner restarts, which ends the requests it has.
func (s *Service) SaveAgent(name string, agent runner.Agent) (LocalAgents, error) {
	agent.Name = strings.TrimSpace(agent.Name)
	return s.changeAgents(name, func(file string) error { return local.SetAgent(file, name, agent) })
}

// RemoveAgent removes an agent. The runner restarts, as after SaveAgent.
func (s *Service) RemoveAgent(name string) (LocalAgents, error) {
	return s.changeAgents(name, func(file string) error { return local.RemoveAgent(file, name) })
}

func (s *Service) changeAgents(name string, change func(file string) error) (LocalAgents, error) {
	s.settings.mu.Lock()
	defer s.settings.mu.Unlock()
	before := s.LocalAgents()
	if err := change(before.File); err != nil {
		return before, err
	}
	after := s.LocalAgents()
	// The CLI's session belongs to one CLI and one workspace.
	place := func(l LocalAgents) (cli, workspace string) {
		for _, a := range l.Agents {
			if a.Name == name {
				return a.CLI, a.Workspace
			}
		}
		return "", ""
	}
	cli, workspace := place(before)
	if newCLI, newWorkspace := place(after); cli != newCLI || workspace != newWorkspace {
		s.history.failed(s.history.leave(after.Runner, name))
	}
	if s.agents != nil {
		s.agents.restart(hide(s.settings.dir(), s.settings.config))
	}
	return after, nil
}

// ChooseFolder asks for a workspace in the system's own dialog. It returns an
// empty path if the person cancels.
func (s *Service) ChooseFolder(from string) (string, error) {
	return choose("Choose the agent's workspace", from, true)
}

// ChooseTokenFile asks for a token file, as ChooseFolder does.
func (s *Service) ChooseTokenFile() (string, error) { return choose("Choose a token file", "", false) }

func choose(title, from string, folder bool) (string, error) {
	dialog := application.Get().Dialog.OpenFile().SetTitle(title).
		CanChooseDirectories(folder).CanCreateDirectories(folder).CanChooseFiles(!folder).ShowHiddenFiles(!folder)
	if info, err := os.Stat(from); err == nil && info.IsDir() {
		dialog.SetDirectory(from)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil && strings.Contains(err.Error(), "cancelled by user") { // on Windows
		return "", nil
	}
	return path, err
}
