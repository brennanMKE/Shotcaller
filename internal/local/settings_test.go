package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/runner"
)

func TestAgentSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings", "runner.json")
	work := t.TempDir()
	names := func() string {
		c, err := Settings(path)
		if err != nil {
			t.Error(err)
		}
		out := []string{}
		for _, a := range c.Agents {
			out = append(out, a.Name+":"+a.CLI)
		}
		return strings.Join(out, " ")
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := names(); got != "" {
		t.Errorf("missing file: got %q", got)
	}
	do(SetAgent(path, "", runner.Agent{Name: "Elliot", Workspace: work}))
	do(SetAgent(path, "", runner.Agent{Name: "Nora", CLI: "codex", Workspace: work}))
	if got := names(); got != "Elliot:claude Nora:codex" {
		t.Errorf("got %q", got)
	}
	do(SetAgent(path, "Elliot", runner.Agent{Name: "Sam", Workspace: work, Instructions: "Be brief."}))
	for name, a := range map[string]runner.Agent{
		"":     {Name: "Nora", Workspace: work},
		"Nora": {Name: "Nora", Workspace: work, Access: "all"},
		"Sam":  {Name: "Sam", Workspace: filepath.Join(work, "missing")},
		"Bob":  {Name: "Bob", Workspace: work},
	} {
		if err := SetAgent(path, name, a); err == nil || strings.Contains(err.Error(), "runner.json") {
			t.Errorf("%q: got %v", name, err)
		}
	}
	if got := names(); got != "Sam:claude Nora:codex" {
		t.Errorf("got %q", got)
	}
	do(RemoveAgent(path, "Sam"))
	do(RemoveAgent(path, "Sam"))
	do(RemoveAgent(path, "Nora"))
	if got := names(); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestAgentSettingsKeepTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runner.json")
	write := func(s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := runner.Agent{Name: "Elliot", Workspace: t.TempDir()}
	write(`{"name":"desk","allow_unsandboxed":true,"agents":[{"name":"Elliot"}]}`)
	// The runner refuses this file, and the page can correct it.
	if c, err := Settings(path); err == nil || len(c.Agents) != 1 {
		t.Errorf("got %+v, %v", c, err)
	}
	if err := SetAgent(path, "Elliot", a); err != nil {
		t.Fatal(err)
	}
	if c, err := Settings(path); err != nil || c.Name != "desk" || !c.AllowUnsandboxed || c.Agents[0].Workspace != a.Workspace {
		t.Errorf("got %+v, %v", c, err)
	}
	for _, broken := range []string{`{`, `null`, `{"agents":[{"name":"Elliot","acess":"chat"}]}`} {
		write(broken)
		if err := SetAgent(path, "", a); err == nil {
			t.Errorf("%s: want an error", broken)
		}
		if data, _ := os.ReadFile(path); string(data) != broken {
			t.Errorf("changed %s to %s", broken, data)
		}
	}
}
