package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Kolonnade/Karyatid/detect"

	"github.com/brennanMKE/Shotcaller/internal/agent"
	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/runner"
	"github.com/brennanMKE/Shotcaller/internal/service"
	"github.com/brennanMKE/Shotcaller/internal/version"
)

const usage = `Usage: shotcaller-runner <command> [--dir <folder>]

  pair       pair this computer with the app; reads the pairing text from standard input
  run        connect to the app and run agents until stopped
  status     show the pairing, the connection and the agents
  doctor     look for problems
  install    run at login, as a service of this user
  restart    restart the service, after a change to its settings or program
  remove     remove the service
  address    set the app's new host:port, without pairing again
  version    show the version`

// system is what commands use of the world outside their folder.
type system struct {
	in      io.Reader
	out     io.Writer
	service func(dir string) (*service.Service, error)
}

func userService(dir string) (*service.Service, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	bin, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &service.Service{OS: runtime.GOOS, Home: home, UID: os.Getuid(), Bin: bin, Dir: dir, Path: os.Getenv("PATH"),
		Run: func(name string, args ...string) error {
			out, err := exec.Command(name, args...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return nil
		}}, nil
}

// folder is where a paired runner keeps its files.
type folder string

func (f folder) pairing() string { return filepath.Join(string(f), "pairing.json") }
func (f folder) agents() string  { return filepath.Join(string(f), "runner.json") }
func (f folder) status() string  { return filepath.Join(string(f), "status.json") }
func (f folder) log() string     { return filepath.Join(string(f), "runner.log") }

// state is a folder for each app, so that one app never gets the answers meant
// for another.
func (f folder) state(c pairing.Credentials) string {
	return filepath.Join(string(f), "state", c.Fingerprint[:16])
}

func (f folder) credentials() (pairing.Credentials, error) {
	c, err := pairing.LoadCredentials(f.pairing())
	if errors.Is(err, fs.ErrNotExist) {
		err = errors.New("this computer is not paired: run shotcaller-runner pair")
	}
	return c, err
}

func command(ctx context.Context, args []string, sys system) error {
	name := args[0]
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dir := flags.String("dir", "", "")
	computer, _ := os.Hostname()
	computer, _, _ = strings.Cut(computer, ".")
	label := flags.String("name", computer, "")
	asService := flags.Bool("service", false, "")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(sys.out, usage)
			return nil
		}
		return errors.New("unknown option\n\n" + usage) // without repeating it: it could be a secret
	}
	if *dir == "" {
		var err error
		if *dir, err = defaultDir(); err != nil {
			return err
		}
	}
	full, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	f := folder(full)
	if name == "address" {
		return f.setAddress(flags.Args(), sys)
	}
	if flags.NArg() > 0 {
		if name == "pair" {
			return errors.New("the pairing text is a secret, so it is not an argument, which others on this computer could see: run pair and paste it")
		}
		return errors.New("too many arguments\n\n" + usage)
	}
	switch name {
	case "pair":
		return f.pair(ctx, *label, sys)
	case "run":
		return f.run(ctx, *asService)
	case "status":
		return f.showStatus(sys)
	case "doctor":
		return f.doctor(ctx, sys)
	case "install", "restart", "remove":
		return f.manage(name, sys)
	case "version", "--version":
		fmt.Fprintln(sys.out, "shotcaller-runner", version.Version)
		return nil
	case "help", "-h", "--help":
		fmt.Fprintln(sys.out, usage)
		return nil
	}
	return errors.New("unknown command\n\n" + usage)
}

func (f folder) pair(ctx context.Context, name string, sys system) error {
	if in, ok := sys.in.(*os.File); ok && isTerminal(in) {
		fmt.Fprintln(sys.out, "Paste the pairing text from the app, then press Return:")
	}
	line, err := bufio.NewReader(io.LimitReader(sys.in, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	invite, err := pairing.ParseInvite(line)
	if err != nil {
		return err
	}
	computer, _ := os.Hostname()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, err := pairing.Pair(ctx, invite, pairing.About{Name: name, Computer: computer, OS: runtime.GOOS + "/" + runtime.GOARCH, Build: version.Version})
	if err != nil {
		return err
	}
	if err := c.Save(f.pairing()); err != nil {
		return fmt.Errorf("could not save the key, so remove %q in the app and pair again: %w", c.Name, err)
	}
	fmt.Fprintf(sys.out, "Paired with the app at %s. It calls this computer %q.\n", c.Address, c.Name)
	if config, err := runner.LoadConfig(f.agents()); err != nil {
		fmt.Fprintln(sys.out, "The agents' settings have a problem:", err)
	} else if len(config.Agents) == 0 {
		fmt.Fprintln(sys.out, "Next, name your agents in", f.agents())
	}
	return nil
}

func (f folder) setAddress(args []string, sys system) error {
	if len(args) != 1 {
		return errors.New("give the app's address, such as: shotcaller-runner address 100.64.0.5:47800")
	}
	if err := pairing.CheckAddress(args[0]); err != nil {
		return err
	}
	c, err := f.credentials()
	if err != nil {
		return err
	}
	c.Address = args[0]
	if err := c.Save(f.pairing()); err != nil {
		return err
	}
	fmt.Fprintln(sys.out, "The runner now looks for the app at", c.Address)
	return nil
}

func (f folder) manage(name string, sys system) error {
	s, err := sys.service(string(f))
	if err != nil {
		return err
	}
	switch name {
	case "install":
		if _, err := f.credentials(); err != nil {
			return err
		}
		if _, err := runner.LoadConfig(f.agents()); err != nil {
			return err
		}
		if err := s.Install(); err != nil {
			return err
		}
		fmt.Fprintln(sys.out, "The runner is running, and starts when you sign in. Its log is", f.log())
		if s.OS == "linux" {
			fmt.Fprintln(sys.out, "To start it at boot, before you sign in: loginctl enable-linger")
		}
	case "restart":
		if err := s.Restart(); err != nil {
			return err
		}
		fmt.Fprintln(sys.out, "The runner was restarted.")
	case "remove":
		if err := s.Remove(); err != nil {
			return err
		}
		fmt.Fprintf(sys.out, "The service is removed. The pairing and settings are still in %s\n", f)
	}
	return nil
}

func (f folder) showStatus(sys system) error {
	say := func(name, format string, args ...any) {
		fmt.Fprintf(sys.out, "%-12s%s\n", name+":", fmt.Sprintf(format, args...))
	}
	say("Version", "%s", version.Version)
	say("Folder", "%s", f)
	c, err := f.credentials()
	if err != nil {
		say("Pairing", "%v", err)
	} else {
		say("Pairing", "%s", c)
		say("Runner", "%s", f.runnerState(c))
	}
	if s, err := sys.service(string(f)); err == nil {
		if _, err := s.File(); err != nil {
			say("Service", "%v", err)
		} else if s.Installed() {
			say("Service", "installed")
		} else {
			say("Service", "not installed")
		}
	}
	config, err := runner.LoadConfig(f.agents())
	if err != nil {
		say("Agents", "%v", err)
		return nil
	}
	if len(config.Agents) == 0 {
		say("Agents", "none in %s", f.agents())
	}
	for _, a := range config.Agents {
		say("Agent", "%s (%s, %s access) in %s", a.Name, a.CLI, a.Access, a.Workspace)
	}
	return nil
}

// runnerState says in words what the runner of this folder is doing.
func (f folder) runnerState(c pairing.Credentials) string {
	if !f.running(c) {
		return "not running"
	}
	s, err := f.readStatus()
	switch {
	case err != nil:
		return "running"
	case s.Connected:
		return "connected since " + s.Since.Format("2006-01-02 15:04")
	case s.Problem != "":
		return "not connected: " + s.Problem
	}
	return "connecting"
}

// running tries the lock that a runner holds. Without locks on this system, it
// believes a recent status.
func (f folder) running(c pairing.Credentials) bool {
	dir := f.state(c)
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	unlock, err := runner.Lock(dir, 0)
	if err != nil {
		return errors.Is(err, runner.ErrRunning)
	}
	unlock()
	return false
}

func (f folder) doctor(ctx context.Context, sys system) error {
	problems := 0
	check := func(what string, err error) {
		if err == nil {
			fmt.Fprintln(sys.out, "ok      ", what)
			return
		}
		problems++
		fmt.Fprintf(sys.out, "PROBLEM  %s: %v\n", what, err)
	}
	c, err := f.credentials()
	check("pairing", err)
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		check("the app at "+c.Address+" answers and knows this computer", runner.PairedApp(c).Check(ctx))
		var state error
		if s, err := f.readStatus(); !f.running(c) {
			state = errors.New("it is not running: use install, or run")
		} else if err == nil && !s.Connected {
			state = errors.New("it is not connected: " + s.Problem)
		}
		check("runner", state)
	}
	config, err := runner.LoadConfig(f.agents())
	if err == nil && len(config.Agents) == 0 {
		err = errors.New("there are none in " + f.agents())
	}
	check("agents", err)
	if err == nil && !config.AllowUnsandboxed {
		_, err := agent.Sandbox(ctx)
		check("sandbox", err)
	}
	for _, a := range config.Agents {
		var err error
		if info, e := os.Stat(a.Workspace); e != nil {
			err = e
		} else if !info.IsDir() {
			err = errors.New(a.Workspace + " is not a folder")
		} else if (&detect.Detector{Only: []string{a.CLI}}).Bin(a.CLI) == "" {
			err = errors.New(a.CLI + " is not installed")
		}
		check("agent "+a.Name, err)
	}
	if s, err := sys.service(string(f)); err == nil {
		if _, err := s.File(); err == nil && !s.Installed() {
			fmt.Fprintln(sys.out, "note     the service is not installed, so the runner does not start at login")
		}
	}
	if problems > 0 {
		return fmt.Errorf("problems found: %d", problems)
	}
	return nil
}
