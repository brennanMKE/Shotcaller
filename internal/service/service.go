// Package service starts the runner at login: with launchd on macOS, and with
// systemd on Linux. It is a service of the user, not of the system, because the
// agent CLIs keep their sign-in with the user.
package service

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	label = "co.sstools.shotcaller-runner"
	unit  = "shotcaller-runner.service"
)

// ErrSystem means that this operating system has no service here.
var ErrSystem = errors.New("the runner can be a service only on macOS and Linux")

// Service is the runner as a service of one user.
type Service struct {
	OS   string // as runtime.GOOS
	Home string
	UID  int
	Bin  string // the runner program
	Dir  string // its folder
	Path string // PATH for the agents and what they run
	Run  func(name string, args ...string) error

	wait time.Duration // before trying launchctl again; for tests
}

// File is where the system looks for the service.
func (s *Service) File() (string, error) {
	switch s.OS {
	case "darwin":
		return filepath.Join(s.Home, "Library", "LaunchAgents", label+".plist"), nil
	case "linux":
		return filepath.Join(s.Home, ".config", "systemd", "user", unit), nil
	}
	return "", ErrSystem
}

// Installed says whether the file is there.
func (s *Service) Installed() bool {
	file, err := s.File()
	if err != nil {
		return false
	}
	_, err = os.Stat(file)
	return err == nil
}

func (s *Service) content() string {
	if s.OS == "darwin" {
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>run</string>
		<string>--service</string>
		<string>--dir</string>
		<string>%s</string>
	</array>
	<key>EnvironmentVariables</key><dict><key>PATH</key><string>%s</string></dict>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ThrottleInterval</key><integer>10</integer>
	<key>ExitTimeOut</key><integer>20</integer>
</dict>
</plist>
`, label, inXML(s.Bin), inXML(s.Dir), inXML(s.Path))
	}
	return fmt.Sprintf(`[Unit]
Description=Shotcaller runner
ConditionPathExists=%s
StartLimitIntervalSec=0

[Service]
ExecStart=%s run --service --dir %s
Environment=%s
Restart=always
RestartSec=10
KillMode=mixed
TimeoutStopSec=20

[Install]
WantedBy=default.target
`, strings.ReplaceAll(s.Bin, "%", "%%"), inExec(s.Bin), inExec(s.Dir), inUnit("PATH="+s.Path))
}

func inXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// inUnit quotes a word for a systemd file.
func inUnit(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`).Replace(s) + `"`
}

// inExec does it for a command line, where systemd also expands variables.
func inExec(s string) string { return strings.ReplaceAll(inUnit(s), "$", "$$") }

func (s *Service) target() string { return fmt.Sprintf("gui/%d/%s", s.UID, label) }

// Install writes the file and starts the service, or starts it again with the
// present program and settings.
func (s *Service) Install() error {
	file, err := s.File()
	if err != nil {
		return err
	}
	if s.UID == 0 {
		return errors.New("install it as the user who is signed in to the agent CLIs, not as root")
	}
	for _, p := range []string{s.Bin, s.Dir} {
		if !filepath.IsAbs(p) || strings.ContainsAny(p, "\n\r") {
			return fmt.Errorf("%q can't be used in a service", p)
		}
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file, []byte(s.content()), 0o644); err != nil {
		return err
	}
	if s.OS == "linux" {
		return errors.Join(s.Run("systemctl", "--user", "daemon-reload"), s.Run("systemctl", "--user", "enable", unit), s.Run("systemctl", "--user", "restart", unit))
	}
	if err := s.unload(); err != nil {
		return err
	}
	if err := s.Run("launchctl", "enable", s.target()); err != nil {
		return err
	}
	// launchd may still be busy with the one that was unloaded.
	for range 10 {
		if err = s.Run("launchctl", "bootstrap", fmt.Sprintf("gui/%d", s.UID), file); err == nil {
			return nil
		}
		s.pause()
	}
	return err
}

func (s *Service) pause() {
	if s.wait == 0 {
		s.wait = time.Second
	}
	time.Sleep(s.wait)
}

// unload stops the LaunchAgent if launchd has it.
func (s *Service) unload() error {
	if s.Run("launchctl", "print", s.target()) != nil {
		return nil
	}
	err := s.Run("launchctl", "bootout", s.target())
	// It can say that it is still in progress while a busy runner stops.
	for i := 0; err != nil && i < 20; i++ {
		if s.Run("launchctl", "print", s.target()) != nil {
			return nil
		}
		s.pause()
	}
	return err
}

// Remove stops the service and deletes its file. The runner's own folder stays.
func (s *Service) Remove() error {
	file, err := s.File()
	if err != nil {
		return err
	}
	if !s.Installed() {
		return errors.New("the service is not installed")
	}
	if s.OS == "linux" {
		err = s.Run("systemctl", "--user", "disable", "--now", unit)
	} else {
		err = s.unload()
	}
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil {
		return err
	}
	if s.OS == "linux" {
		return s.Run("systemctl", "--user", "daemon-reload")
	}
	return nil
}

// Restart starts the service again, for new agents or a new program.
func (s *Service) Restart() error {
	if _, err := s.File(); err != nil {
		return err
	}
	if !s.Installed() {
		return errors.New("the service is not installed")
	}
	if s.OS == "linux" {
		return s.Run("systemctl", "--user", "restart", unit)
	}
	return s.Run("launchctl", "kickstart", "-k", s.target())
}
