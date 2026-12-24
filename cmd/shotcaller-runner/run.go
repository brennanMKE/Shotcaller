package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"slices"
	"time"

	"github.com/brennanMKE/Shotcaller/internal/logfile"
	"github.com/brennanMKE/Shotcaller/internal/pairing"
	"github.com/brennanMKE/Shotcaller/internal/private"
	"github.com/brennanMKE/Shotcaller/internal/runner"
	"github.com/brennanMKE/Shotcaller/internal/version"
)

const maxLog = 1 << 20 // bytes, and as many again for the file before

// How often to look for a change of the pairing, and how long to wait after the
// app has turned this runner away. Variables for tests.
var (
	lookEvery = 2 * time.Second
	againIn   = 10 * time.Minute
)

// status is what the running runner writes for the status command.
type status struct {
	Connected bool      `json:"connected"`
	Since     time.Time `json:"since"`
	Problem   string    `json:"problem"`
}

func (f folder) readStatus() (status, error) {
	var s status
	data, err := os.ReadFile(f.status())
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	return s, err
}

func (f folder) writeStatus(s status) {
	s.Since = time.Now()
	data, err := json.Marshal(s)
	if err == nil {
		err = private.WriteFile(f.status(), data)
	}
	if err != nil {
		log.Print("could not write the status: ", err)
	}
}

// run connects until ctx ends, and follows a new pairing or address. As a
// service it writes to its own log, which has a limited size.
func (f folder) run(ctx context.Context, asService bool) error {
	if asService {
		file, err := logfile.Open(f.log(), maxLog)
		if err != nil {
			return err
		}
		defer file.Close()
		log.SetOutput(file)
	}
	log.SetFlags(log.LstdFlags)
	log.Print("runner ", version.Version, " started")
	for ctx.Err() == nil {
		if err := f.runPaired(ctx); err != nil {
			log.Print("stopped: ", err) // main also says so, but a service's output is lost
			return err
		}
	}
	log.Print("runner stopped")
	return nil
}

// runPaired serves one pairing until it changes.
func (f folder) runPaired(ctx context.Context) error {
	c, err := f.credentials()
	if err != nil {
		return err
	}
	config, err := runner.LoadConfig(f.agents())
	if err != nil {
		return err
	}
	hide := []string{string(f)}
	for _, dir := range ownFolders() {
		if !slices.Contains(hide, dir) {
			hide = append(hide, dir)
		}
	}
	r, err := runner.New(config, f.state(c), hide)
	if err != nil {
		return err
	}
	defer r.Close()
	last := status{Problem: "starting"}
	f.writeStatus(status{})
	r.OnState = func(connected bool, why error) {
		s := status{Connected: connected}
		if why != nil {
			s.Problem = why.Error()
		}
		if s == last { // the app can be away for days
			return
		}
		last = s
		if connected {
			log.Print("connected to ", c.Address)
		}
		f.writeStatus(s)
	}
	for {
		next := f.connect(ctx, r, c)
		if ctx.Err() != nil || next.Fingerprint != c.Fingerprint || next.Key != c.Key {
			return nil
		}
		c = next // only the address or the name is new, so the agents work on
		log.Print("going to ", c.Address, " without a restart")
	}
}

// connect serves the app until ctx ends or the pairing changes. It returns the
// pairing as it is then.
func (f folder) connect(ctx context.Context, r *runner.Runner, c pairing.Credentials) pairing.Credentials {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	next := make(chan pairing.Credentials, 1)
	go f.watch(ctx, c, func(now pairing.Credentials) { next <- now; cancel() })
	for {
		err := r.Connect(ctx, runner.PairedApp(c))
		if ctx.Err() == nil {
			// The app turned this runner away. It may be updated, and a new
			// pairing ends ctx, so stay.
			log.Print(err)
			select {
			case <-ctx.Done():
			case <-time.After(againIn):
				continue
			}
		}
		select {
		case now := <-next:
			return now
		default:
			return c
		}
	}
}

// watch calls changed when the pairing file has something new.
func (f folder) watch(ctx context.Context, c pairing.Credentials, changed func(pairing.Credentials)) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if now, err := pairing.LoadCredentials(f.pairing()); err == nil && now != c {
			log.Print("the pairing has changed")
			changed(now)
			return
		}
	}
}
