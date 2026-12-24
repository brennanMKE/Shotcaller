package main

import (
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/listener"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

func TestMarshalError(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{
		{hub.ErrOffline, "offline"},
		{fmt.Errorf("more: %w", hub.ErrInterrupted), "interrupted"},
		{&hub.Error{Code: "failed", Message: "the agent could not finish: x"}, "failed"},
		{hub.ErrAway, "away"},
		{hub.ErrUnknown, "unknown"},
		{fmt.Errorf("%w: in use", listener.ErrListen), "cannot_listen"},
		{listener.ErrOff, "not_listening"},
		{fmt.Errorf("%w: why", errNoRemote), "no_remote"},
		{&speech.Error{Status: 422, Code: "no_speech"}, "no_speech"},
		{fmt.Errorf("Earshot: %w", &net.OpError{Op: "dial", Err: errors.New("refused")}), "network"},
		{errors.New("secret detail"), "failed"},
	} {
		if got := string(marshalError(c.err)); got != `{"code":"`+c.code+`"}` {
			t.Errorf("%v: got %s", c.err, got)
		}
	}
}
