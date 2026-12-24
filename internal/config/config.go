// Package config reads Shotcaller's settings file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Server says how to reach one kind of speech server.
type Server struct {
	// URLs are tried in order.
	URLs []string `json:"urls"`
	// TokenFile holds the bearer token, so the settings file has no secrets.
	TokenFile string `json:"token_file"`
}

// Agent is where older settings files name the one agent. It moves to the
// runner's settings file.
type Agent struct {
	Workspace string `json:"workspace"`
	Model     string `json:"model"` // empty for Claude Code's default
}

// Config is the content of the settings file.
type Config struct {
	Earshot    Server  `json:"earshot"`
	Mouthpiece Server  `json:"mouthpiece"`
	Agent      Agent   `json:"agent"`
	History    History `json:"history"`
}

// History says what the app stores of conversations.
type History struct {
	On   bool `json:"on"`
	Days int  `json:"days"` // how long it is kept; 0 for no limit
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
func Load(path string) (Config, error) {
	c := Config{
		Earshot:    Server{URLs: []string{"http://127.0.0.1:8090"}},
		Mouthpiece: Server{URLs: []string{"http://127.0.0.1:8091"}},
		History:    History{On: true},
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Token reads the server's token. It is empty when no file is configured.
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
