package protocol

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestRoundTrip(t *testing.T) {
	cost := 0.01
	for _, m := range []Message{
		{Type: Hello, Version: Version, Runner: "this computer", Computer: "desk.local", Build: "v1", OS: "darwin/arm64", CLIs: []string{"claude"},
			Agents: []Agent{{Name: "Elliot", CLI: "claude", Model: "haiku"}}, Runs: []string{"1"}},
		{Type: Run, RunID: "1", Agent: "Elliot", Conversation: "c", Text: "안녕하세요"},
		{Type: Accepted, RunID: "1", Delivery: Queued},
		{Type: Step, RunID: "1", Text: "Running go test"},
		{Type: Finish, RunID: "1", Status: Completed, Spoken: "Done.", Full: "Done.", Usage: &Usage{InputTokens: 1, OutputTokens: 2, CostUSD: &cost}},
		{Type: FinishAck, RunID: "1"},
		{Type: Interrupt, RunID: "1"},
		{Type: Ping},
	} {
		data, err := Encode(m)
		if err != nil {
			t.Fatalf("%s: %v", m.Type, err)
		}
		got, err := Decode(data)
		if err != nil || !reflect.DeepEqual(got, m) {
			t.Errorf("%s: got %+v, %v", m.Type, got, err)
		}
	}
}

func TestDecodeRefuses(t *testing.T) {
	for name, in := range map[string]string{
		"not JSON":        `{`,
		"no type":         `{}`,
		"unknown type":    `{"type":"dance"}`,
		"no run id":       `{"type":"step","text":"x"}`,
		"no text":         `{"type":"run","run_id":"1","agent":"a","conversation":"c"}`,
		"unknown status":  `{"type":"finish","run_id":"1","status":"maybe"}`,
		"wrong kind":      `{"type":"run","run_id":1}`,
		"long step":       `{"type":"step","run_id":"1","text":"` + strings.Repeat("x", MaxStep+1) + `"}`,
		"long id":         `{"type":"interrupt","run_id":"` + strings.Repeat("x", MaxName+1) + `"}`,
		"nameless agent":  `{"type":"hello","version":1,"runner":"r","agents":[{"cli":"claude"}]}`,
		"oversized":       `{"type":"ping","x":"` + strings.Repeat("x", MaxMessage) + `"}`,
		"unknown version": `{"type":"hello","version":99,"runner":"r"}`,
	} {
		if _, err := Decode([]byte(in)); err == nil {
			t.Errorf("%s: accepted", name)
		} else if (name == "unknown version") != errors.Is(err, ErrVersion) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestUnknownFields(t *testing.T) {
	m, err := Decode([]byte(`{"type":"interrupt","run_id":"1","later":{"a":1}}`))
	if err != nil || m.RunID != "1" {
		t.Fatalf("got %+v, %v", m, err)
	}
}

// Control characters take six bytes each in JSON.
func TestLongestMessageFits(t *testing.T) {
	bad := func(n int) string { return strings.Repeat("\x01", n) }
	data, err := Encode(Message{Type: Finish, RunID: bad(MaxName), Status: Failed, Spoken: bad(MaxSpoken), Full: bad(MaxFull), Error: bad(MaxError)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(data); err != nil {
		t.Fatalf("%d bytes: %v", len(data), err)
	}
}

func TestClip(t *testing.T) {
	if got := Clip("short", 10); got != "short" {
		t.Errorf("got %q", got)
	}
	for max := 10; max < 16; max++ {
		if got := Clip(strings.Repeat("한", 20), max); len(got) > max || !utf8.ValidString(got) {
			t.Errorf("%d: got %q", max, got)
		}
	}
}

func TestClipBrokenText(t *testing.T) {
	m := Message{Type: Finish, RunID: "1", Status: Failed, Error: Clip(strings.Repeat("x", MaxError-10)+strings.Repeat("\xff.", 10), MaxError)}
	data, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(data); err != nil {
		t.Errorf("the other side refuses it: %v", err)
	}
}
