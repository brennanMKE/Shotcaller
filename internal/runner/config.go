// Package runner connects to the app and runs agents on this computer.
package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/Kolonnade/Karyatid/runtime"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

// Agent is one agent as this computer's owner set it up. The app sees its name,
// CLI and model, and can change nothing.
type Agent struct {
	Name         string `json:"name"`
	CLI          string `json:"cli"` // claude (default), codex or opencode
	Model        string `json:"model,omitempty"`
	Effort       string `json:"effort,omitempty"`
	Workspace    string `json:"workspace"`
	Access       string `json:"access,omitempty"` // workspace (default) or chat
	Instructions string `json:"instructions,omitempty"`
	// Network is empty, for the hosts of the CLI's provider only, or "ask", which
	// lets the person at the app allow others one by one.
	Network string `json:"network,omitempty"`

	bin string   // for tests
	env []string // for tests
}

// NetworkAsk is a value of Agent.Network.
const NetworkAsk = "ask"

// Config is the runner's settings file.
type Config struct {
	Name             string  `json:"name,omitempty"`
	AllowUnsandboxed bool    `json:"allow_unsandboxed,omitempty"`
	Agents           []Agent `json:"agents"`
}

// LoadConfig reads the settings. A missing file means no agents.
func LoadConfig(path string) (Config, error) {
	var c Config
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if err == nil {
		// A misspelled "access" must not quietly give the default.
		d := json.NewDecoder(bytes.NewReader(data))
		d.DisallowUnknownFields()
		if err := d.Decode(&c); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := c.check(); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

func (c *Config) check() error {
	if c.Name == "" {
		c.Name = "This computer"
	}
	if len(c.Name) > protocol.MaxName || len(c.Agents) > protocol.MaxList {
		return errors.New("the name is too long, or there are too many agents")
	}
	seen := map[string]bool{}
	for i := range c.Agents {
		a := &c.Agents[i]
		if a.CLI == "" {
			a.CLI = runtime.Claude
		}
		if a.Access == "" {
			a.Access = runtime.AccessWorkspace
		}
		switch {
		case a.Name == "" || len(a.Name) > protocol.MaxName || len(a.Model) > protocol.MaxName:
			return errors.New("every agent needs a name, and names have at most 100 bytes")
		case seen[a.Name]:
			return fmt.Errorf("two agents are named %q", a.Name)
		case !slices.Contains([]string{runtime.Claude, runtime.Codex, runtime.OpenCode}, a.CLI) && a.bin == "":
			return fmt.Errorf("%s: cli must be claude, codex or opencode", a.Name)
		case a.Access != runtime.AccessWorkspace && a.Access != runtime.AccessChat:
			return fmt.Errorf("%s: access must be workspace or chat", a.Name)
		case a.Network != "" && a.Network != NetworkAsk:
			return fmt.Errorf("%s: network must be ask, or left out", a.Name)
		case a.Workspace == "":
			return fmt.Errorf("%s: workspace is missing", a.Name)
		}
		seen[a.Name] = true
	}
	return nil
}
