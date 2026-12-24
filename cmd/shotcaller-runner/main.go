// Shotcaller-runner runs coding agents on this computer for the Shotcaller app.
// The app starts the one that comes with it, without arguments. On another
// computer, docs/runner.md explains the commands.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/brennanMKE/Shotcaller/internal/runner"
)

func main() {
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if len(os.Args) > 1 {
		err = command(ctx, os.Args[1:], system{in: os.Stdin, out: os.Stdout, service: userService})
	} else if isTerminal(os.Stdin) {
		err = errors.New(usage)
	} else {
		err = local(ctx, stop)
	}
	if err != nil {
		stop()
		log.Fatal(err)
	}
}

// local runs for the app on this computer, which wrote the start message.
func local(ctx context.Context, stop func()) error {
	in := bufio.NewReader(io.LimitReader(os.Stdin, 1<<20))
	line, err := in.ReadBytes('\n')
	if err != nil {
		return errors.New("shotcaller-runner is started by the Shotcaller app")
	}
	var launch runner.Launch
	if err := json.Unmarshal(line, &launch); err != nil {
		return errors.New("the app sent an unreadable start message")
	}
	config, err := runner.LoadConfig(launch.Config)
	if err != nil {
		return err
	}
	r, err := runner.New(config, launch.State, append(launch.Hide, ownFolders()...))
	if err != nil {
		return err
	}
	defer r.Close()
	go func() {
		_, _ = io.Copy(io.Discard, in)
		stop()
	}()
	return r.Connect(ctx, runner.App{URL: launch.URL, Key: launch.Key})
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&fs.ModeCharDevice != 0
}

// defaultDir is the folder of a paired runner. It is not the app's, because a
// computer can have both.
func defaultDir() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "shotcaller-runner"), err
}

// ownFolders are the folders of the app and of a paired runner, where they
// exist. They hold keys, so no agent may read them.
func ownFolders() []string {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range []string{"Shotcaller", "shotcaller-runner"} {
		dir := filepath.Join(base, name)
		if _, err := os.Stat(dir); err == nil {
			out = append(out, dir)
		}
	}
	return out
}
