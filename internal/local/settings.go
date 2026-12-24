package local

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Kolonnade/Karyatid/confine"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/runner"
)

// Settings reads the runner's settings file. If the runner would refuse it, the
// result has what could be read, so that it can be corrected.
func Settings(path string) (runner.Config, error) {
	c, err := runner.LoadConfig(path)
	if err != nil {
		if _, agents, readErr := read(path); readErr == nil {
			c.Agents = agents
		}
	}
	return c, err
}

// SetAgent replaces the agent called name, or adds one if name is empty.
func SetAgent(path, name string, a runner.Agent) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if _, err := confine.CheckWorkspace(a.Workspace, home); err != nil {
		return err
	}
	return change(path, func(agents []runner.Agent) ([]runner.Agent, error) {
		if name == "" {
			return append(agents, a), nil
		}
		i := find(agents, name)
		if i < 0 {
			return nil, fmt.Errorf("there is no agent named %q", name)
		}
		agents[i] = a
		return agents, nil
	})
}

// RemoveAgent removes the agent called name, if there is one.
func RemoveAgent(path, name string) error {
	return change(path, func(agents []runner.Agent) ([]runner.Agent, error) {
		if i := find(agents, name); i >= 0 {
			agents = slices.Delete(agents, i, i+1)
		}
		return agents, nil
	})
}

func find(agents []runner.Agent, name string) int {
	return slices.IndexFunc(agents, func(a runner.Agent) bool { return a.Name == name })
}

// read returns the file's fields, and its agents without the runner's checks.
func read(path string) (map[string]json.RawMessage, []runner.Agent, error) {
	fields := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fields, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	if fields == nil {
		return nil, nil, fmt.Errorf("%s: it has no settings", path)
	}
	var agents []runner.Agent
	if fields["agents"] != nil {
		d := json.NewDecoder(bytes.NewReader(fields["agents"]))
		d.DisallowUnknownFields() // they would be lost
		if err := d.Decode(&agents); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return fields, agents, nil
}

// change rewrites the agents. The runner's own check must accept the result
// before it replaces the file.
func change(path string, f func([]runner.Agent) ([]runner.Agent, error)) error {
	fields, agents, err := read(path)
	if err != nil {
		return err
	}
	if agents, err = f(agents); err != nil {
		return err
	}
	if agents == nil {
		agents = []runner.Agent{}
	}
	if fields["agents"], err = json.Marshal(agents); err != nil {
		return err
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	trial, err := os.MkdirTemp("", "shotcaller-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(trial)
	file := filepath.Join(trial, "runner.json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		return err
	}
	if _, err := runner.LoadConfig(file); err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), file+": "))
	}
	return config.WriteFile(path, data)
}
