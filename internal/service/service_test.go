package service

import (
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// recorder stands in for launchctl and systemctl. It fails the commands whose
// beginning is in fail, as often as it says.
type recorder struct {
	ran  []string
	fail map[string]int
}

func (r *recorder) run(name string, args ...string) error {
	line := strings.Join(append([]string{name}, args...), " ")
	r.ran = append(r.ran, line)
	for start, n := range r.fail {
		if strings.HasPrefix(line, start) && n > 0 {
			r.fail[start]--
			return errors.New("failed")
		}
	}
	return nil
}

func newService(t *testing.T, system string) (*Service, *recorder) {
	t.Helper()
	if !filepath.IsAbs("/x") {
		t.Skip("the paths are for Unix")
	}
	r := &recorder{fail: map[string]int{}}
	return &Service{OS: system, Home: t.TempDir(), UID: 501, Bin: `/opt/a & "b"/50%/$x/shotcaller-runner`, Dir: "/home/me/my runner", Path: "/usr/bin:/bin",
		Run: r.run, wait: time.Millisecond}, r
}

func (r *recorder) want(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(r.ran, want) {
		t.Errorf("ran:\n%s\nwant:\n%s", strings.Join(r.ran, "\n"), strings.Join(want, "\n"))
	}
	r.ran = nil
}

func TestLaunchAgent(t *testing.T) {
	s, r := newService(t, "darwin")
	file := filepath.Join(s.Home, "Library", "LaunchAgents", "co.sstools.shotcaller-runner.plist")
	if s.Installed() || s.Remove() == nil || s.Restart() == nil {
		t.Error("it seems to be installed")
	}
	r.want(t)

	r.fail["launchctl print"] = 1 // not loaded
	r.fail["launchctl bootstrap"] = 1
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	r.want(t, "launchctl print gui/501/co.sstools.shotcaller-runner", "launchctl enable gui/501/co.sstools.shotcaller-runner",
		"launchctl bootstrap gui/501 "+file, "launchctl bootstrap gui/501 "+file)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for d := xml.NewDecoder(strings.NewReader(string(data))); ; {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if c, ok := token.(xml.CharData); ok && strings.TrimSpace(string(c)) != "" {
			texts = append(texts, string(c))
		}
	}
	i := slices.Index(texts, "ProgramArguments")
	if i < 0 || !slices.Equal(texts[i+1:i+6], []string{s.Bin, "run", "--service", "--dir", s.Dir}) {
		t.Errorf("got %q", texts)
	}
	if plutil, err := exec.LookPath("plutil"); err == nil {
		if out, err := exec.Command(plutil, "-lint", file).CombinedOutput(); err != nil {
			t.Errorf("plutil: %s", out)
		}
	}

	// Installing again replaces the one that runs.
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r.ran, "launchctl bootout gui/501/co.sstools.shotcaller-runner") {
		t.Errorf("ran %q", r.ran)
	}
	r.fail["launchctl bootout"] = 1 // still in progress, and then gone
	s.Run = func(name string, args ...string) error {
		if slices.Contains(r.ran, "launchctl bootout gui/501/co.sstools.shotcaller-runner") && args[0] == "print" {
			return errors.New("gone")
		}
		return r.run(name, args...)
	}
	r.ran = nil
	if err := s.Install(); err != nil || !strings.HasPrefix(r.ran[len(r.ran)-1], "launchctl bootstrap") {
		t.Errorf("a busy runner: %v, ran %q", err, r.ran)
	}
	s.Run = r.run
	r.ran = nil
	if err := s.Restart(); err != nil {
		t.Fatal(err)
	}
	r.want(t, "launchctl kickstart -k gui/501/co.sstools.shotcaller-runner")
	if err := s.Remove(); err != nil || s.Installed() {
		t.Errorf("still installed: %v", err)
	}
	r.want(t, "launchctl print gui/501/co.sstools.shotcaller-runner", "launchctl bootout gui/501/co.sstools.shotcaller-runner")
}

func TestSystemd(t *testing.T) {
	s, r := newService(t, "linux")
	if err := s.Install(); err != nil {
		t.Fatal(err)
	}
	r.want(t, "systemctl --user daemon-reload", "systemctl --user enable shotcaller-runner.service", "systemctl --user restart shotcaller-runner.service")
	data, err := os.ReadFile(filepath.Join(s.Home, ".config", "systemd", "user", "shotcaller-runner.service"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`ExecStart="/opt/a & \"b\"/50%%/$$x/shotcaller-runner" run --service --dir "/home/me/my runner"`,
		`ConditionPathExists=/opt/a & "b"/50%%/$x/shotcaller-runner`,
		`Environment="PATH=/usr/bin:/bin"`, "Restart=always", "WantedBy=default.target",
	} {
		if !slices.Contains(strings.Split(string(data), "\n"), line) {
			t.Errorf("no line %s in\n%s", line, data)
		}
	}
	r.fail["systemctl --user disable"] = 1
	if err := s.Remove(); err == nil || !s.Installed() {
		t.Error("the file is gone, but the service may be running")
	}
	r.ran = nil
	if err := s.Remove(); err != nil || s.Installed() {
		t.Errorf("still installed: %v", err)
	}
	r.want(t, "systemctl --user disable --now shotcaller-runner.service", "systemctl --user daemon-reload")
}

func TestRefuses(t *testing.T) {
	s, r := newService(t, "windows")
	if err := s.Install(); !errors.Is(err, ErrSystem) || s.Installed() {
		t.Errorf("Windows: got %v", err)
	}
	s, r = newService(t, "darwin")
	s.UID = 0
	if err := s.Install(); err == nil || s.Installed() {
		t.Error("root: accepted")
	}
	s.UID, s.Bin = 501, "shotcaller-runner"
	if err := s.Install(); err == nil || s.Installed() {
		t.Error("a relative path: accepted")
	}
	r.want(t)
}
