// Shotcaller-runner runs coding agents on this computer for the Shotcaller app.
// The app starts it.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/brennanMKE/Shotcaller/internal/runner"
	"github.com/brennanMKE/Shotcaller/internal/version"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("shotcaller-runner", version.Version)
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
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
	r, err := runner.New(config, launch.State, launch.Hide)
	if err != nil {
		return err
	}
	defer r.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		_, _ = io.Copy(io.Discard, in)
		stop()
	}()
	return r.Connect(ctx, launch.URL, launch.Key)
}
