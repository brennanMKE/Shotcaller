// Shotcaller-discover looks for Earshot and Mouthpiece on the local network and
// prints a config.json for Shotcaller. What a person should know goes to
// standard error, so the output can go to a file.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/discover"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: shotcaller-discover > config.json\n\nLooks for Earshot and Mouthpiece on the local network for two seconds, and prints settings for Shotcaller.")
	}
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, discover.Finder{}.Find, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type server struct {
	URLs []string `json:"urls"`
}

func run(ctx context.Context, find func(ctx context.Context, kind string) ([]discover.Server, error), out, notes io.Writer) error {
	kinds := []struct{ key, title, unable string }{
		{"earshot", "Earshot", "can't transcribe now"},
		{"mouthpiece", "Mouthpiece", "can't speak now"},
	}
	found := make([][]discover.Server, len(kinds))
	failed := make([]error, len(kinds))
	var wait sync.WaitGroup
	for i, k := range kinds {
		wait.Go(func() { found[i], failed[i] = find(ctx, k.key) })
	}
	wait.Wait()
	if err := errors.Join(failed...); err != nil {
		return err
	}
	settings := map[string]server{}
	for i, k := range kinds {
		if len(found[i]) == 0 {
			fmt.Fprintf(notes, "%s: none found. It must be on this network and announce itself. Over Tailscale, type its address.\n", k.title)
			continue
		}
		var urls []string
		for _, s := range found[i] {
			fmt.Fprintf(notes, "%s: %s at %s", k.title, s.Name, s.URL)
			for _, about := range []struct {
				is   bool
				text string
			}{{s.Version != "", "version " + s.Version}, {s.Token, "needs a token"}, {s.Unable, k.unable}} {
				if about.is {
					fmt.Fprint(notes, ", ", about.text)
				}
			}
			fmt.Fprintln(notes)
			urls = append(urls, s.URL)
		}
		if err := (config.Server{URLs: urls}).Check(); err != nil {
			return err
		}
		settings[k.key] = server{urls}
	}
	if len(settings) == 0 {
		return errors.New("nothing was found, so there are no settings to print")
	}
	fmt.Fprintln(notes, "\nAnyone on the network can announce a server. Remove the addresses you don't know: each one that stays gets your voice or your answers, and its token.\nAdd the tokens in Shotcaller's Settings.")
	e := json.NewEncoder(out)
	e.SetIndent("", "  ")
	return e.Encode(settings)
}
