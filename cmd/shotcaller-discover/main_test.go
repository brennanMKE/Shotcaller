package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/config"
	"github.com/brennanMKE/Shotcaller/internal/discover"
)

func TestRun(t *testing.T) {
	network := map[string][]discover.Server{
		"earshot":    {{Name: "Studio", URL: "http://studio.local:8090", Token: true, Version: "1.2"}, {Name: "Attic", URL: "http://attic.local:8090"}},
		"mouthpiece": {{Name: "Studio", URL: "http://studio.local:8091", Unable: true}},
	}
	find := func(_ context.Context, kind string) ([]discover.Server, error) { return network[kind], nil }
	var out, notes bytes.Buffer
	if err := run(t.Context(), find, &out, &notes); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Earshot: Studio at http://studio.local:8090, version 1.2, needs a token\n", "8091, can't speak now\n", "Remove the addresses you don't know"} {
		if !strings.Contains(notes.String(), want) {
			t.Errorf("%q is not in %s", want, &notes)
		}
	}
	path := filepath.Join(t.TempDir(), "config.json") // Shotcaller can read it
	if err := os.WriteFile(path, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil || !reflect.DeepEqual(c.Earshot.URLs, []string{"http://studio.local:8090", "http://attic.local:8090"}) || len(c.Mouthpiece.URLs) != 1 {
		t.Errorf("got %+v, %v", c, err)
	}

	delete(network, "mouthpiece")
	out.Reset()
	if err := run(t.Context(), find, &out, &notes); err != nil || strings.Contains(out.String(), "mouthpiece") || !strings.Contains(notes.String(), "Mouthpiece: none found") {
		t.Errorf("only one: got %s, %v", &out, err)
	}
	delete(network, "earshot")
	out.Reset()
	if err := run(t.Context(), find, &out, &notes); err == nil || out.Len() > 0 {
		t.Errorf("nothing: got %q, %v", &out, err)
	}
	broken := func(context.Context, string) ([]discover.Server, error) { return nil, errors.New("no network") }
	if err := run(t.Context(), broken, &out, &notes); err == nil || out.Len() > 0 {
		t.Errorf("no network: got %q, %v", &out, err)
	}
}
