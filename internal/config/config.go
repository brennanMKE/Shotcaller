// Package config reads and writes Shotcaller's settings file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Server says how to reach one kind of speech server.
type Server struct {
	// URLs are tried in order.
	URLs []string `json:"urls"`
	// TokenFile holds the bearer token, so the settings file has no secrets.
	TokenFile string `json:"token_file"`
	// Keychain means the token is in the system's keychain. A file goes first.
	Keychain bool `json:"token_in_keychain"`
}

// Agent is where older settings files name the one agent. It moves to the
// runner's settings file.
type Agent struct {
	Workspace string `json:"workspace"`
	Model     string `json:"model"` // empty for Claude Code's default
}

// Config is the content of the settings file.
type Config struct {
	Earshot    Server `json:"earshot"`
	Mouthpiece Server `json:"mouthpiece"`
	Agent      Agent  `json:"agent,omitzero"`
	Options
}

// Options are the settings that are the page's to read and change.
type Options struct {
	Microphone string  `json:"microphone"` // the web view's device id; empty for the default
	Language   string  `json:"language"`   // what the person speaks, as a code such as en; empty for any
	Voice      string  `json:"voice"`      // female or male
	Listening  string  `json:"listening"`  // hands-free or push-to-talk
	Output     string  `json:"output"`     // speakers: ignore the microphone while speaking; headset: don't
	Automatic  bool    `json:"automatic"`  // a turn ends by itself; otherwise the person ends it with the button
	WaitMS     int     `json:"wait_ms"`    // how long a person can go on once their words are written
	Progress   bool    `json:"progress"`   // speak about progress during long work
	History    History `json:"history"`
	Theme      string  `json:"theme"`      // the colors: one of Themes
	Appearance string  `json:"appearance"` // system, light or dark
	Shortcut   bool    `json:"shortcut"`   // a system-wide key turns the microphone on and off
	Notify     bool    `json:"notify"`     // when long work ends
	SetupDone  bool    `json:"setup_done"` // the first-run guide is finished
	Discovery  bool    `json:"discovery"`  // Settings looks on the network; a person has asked for it once
}

// History says what the app stores of conversations.
type History struct {
	On   bool `json:"on"`
	Days int  `json:"days"` // how long it is kept; 0 for no limit
}

// Limits of the options.
const (
	MaxWaitMS = 10_000
	MaxDays   = 36_500
)

// Themes are the names of the colors in frontend/style.css. The first is the
// default.
var Themes = []string{"green", "gray", "blue", "plum", "contrast"}

func defaults() Options {
	return Options{Voice: "female", Listening: "hands-free", Output: "speakers", Automatic: true, WaitMS: 250, Progress: true, History: History{On: true},
		Theme: Themes[0], Appearance: "system"}
}

func (o Options) check() error { return o.repair() }

// repair gives every option with a value that can't be used its default, and
// says what was wrong.
func (o *Options) repair() error {
	var wrong error
	standard := defaults()
	for _, f := range []struct {
		name     string
		value    *string
		standard string
		allowed  []string
	}{
		{"voice", &o.Voice, standard.Voice, []string{"female", "male"}},
		{"listening", &o.Listening, standard.Listening, []string{"hands-free", "push-to-talk"}},
		{"output", &o.Output, standard.Output, []string{"speakers", "headset"}},
		{"theme", &o.Theme, standard.Theme, Themes},
		{"appearance", &o.Appearance, standard.Appearance, []string{"system", "light", "dark"}},
	} {
		if !slices.Contains(f.allowed, *f.value) {
			wrong = errors.Join(wrong, fmt.Errorf("%s can't be %q", f.name, *f.value))
			*f.value = f.standard
		}
	}
	// The servers say which languages there are.
	if len(o.Language) > 3 || strings.ContainsFunc(o.Language, func(r rune) bool { return r < 'a' || r > 'z' }) {
		wrong = errors.Join(wrong, fmt.Errorf("language can't be %q", o.Language))
		o.Language = standard.Language
	}
	if o.WaitMS < 0 || o.WaitMS > MaxWaitMS {
		wrong = errors.Join(wrong, fmt.Errorf("wait_ms must be from 0 to %d", MaxWaitMS))
		o.WaitMS = standard.WaitMS
	}
	if o.History.Days < 0 || o.History.Days > MaxDays {
		wrong = errors.Join(wrong, fmt.Errorf("history days must be from 0 to %d", MaxDays))
		o.History = History{}
	}
	return wrong
}

// Check reports what Save would refuse.
func (c Config) Check() error {
	return errors.Join(c.Options.check(), c.Earshot.Check(), c.Mouthpiece.Check())
}

// Check reports what is wrong with a server's addresses.
func (s Server) Check() error {
	for _, address := range s.URLs {
		u, err := url.Parse(address)
		switch {
		case err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "":
			return errors.New("a server's address must look like http://192.168.1.5:8090")
		case u.User != nil || u.RawQuery != "" || u.Fragment != "":
			return errors.New("a server's address must not contain a password, a question mark or a #")
		}
	}
	return nil
}

// Path returns the default location of the settings file.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Shotcaller", "config.json"), nil
}

// Load reads the settings file. A missing file means servers on this computer.
// After an error the result can still be used: what is wrong has its default, and
// history is off unless the file is clear about it.
func Load(path string) (Config, error) {
	c := Config{
		Earshot:    Server{URLs: []string{"http://127.0.0.1:8090"}},
		Mouthpiece: Server{URLs: []string{"http://127.0.0.1:8091"}},
		Options:    defaults(),
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	c.SetupDone = true // files from before the guide do not say
	if err != nil {
		c.History.On = false // the file may have turned it off
		return c, err
	}
	if err = json.Unmarshal(data, &c); err != nil {
		// The rest of the file counts, if only one value has the wrong type.
		var kind *json.UnmarshalTypeError
		var only struct{ History History }
		if !errors.As(err, &kind) || errors.As(json.Unmarshal(data, &only), &kind) {
			c.History.On = false
		}
	}
	if err = errors.Join(err, c.Options.repair()); err != nil {
		err = fmt.Errorf("%s: %w", path, err)
	}
	return c, err
}

// Save writes the settings file. What the file has that this version does not
// know stays in it. A file that can't be read is not replaced.
func Save(path string, c Config) error {
	if err := c.Check(); err != nil {
		return err
	}
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err == nil {
		data, err = merge(old, data)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", path, err)
	}
	return WriteFile(path, data)
}

// merge returns the old JSON object with the values of the new one, and does
// the same for the objects inside.
func merge(old, new json.RawMessage) (json.RawMessage, error) {
	var from, to map[string]json.RawMessage
	if err := json.Unmarshal(old, &to); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(new, &from); err != nil {
		return nil, err
	}
	if to == nil {
		to = map[string]json.RawMessage{}
	}
	for key, value := range from {
		if before := to[key]; strings.HasPrefix(string(before), "{") && value[0] == '{' {
			var err error
			if value, err = merge(before, value); err != nil {
				return nil, err
			}
		}
		to[key] = value
	}
	return json.Marshal(to)
}

// WriteFile replaces a file with indented JSON that only the user can read. If
// it fails, the old file is still whole.
func WriteFile(path string, data json.RawMessage) error {
	text, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.new") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing is there after success
	_, err = f.Write(append(text, '\n'))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	// Windows refuses for a moment while another program reads the file.
	for range 20 {
		if err = os.Rename(f.Name(), path); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return err
}

// Token reads the token file. It is empty when no file is configured.
func (s Server) Token() (string, error) {
	if s.TokenFile == "" {
		return "", nil
	}
	data, err := os.ReadFile(s.TokenFile)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
