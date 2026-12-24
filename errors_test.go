package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

func TestMarshalError(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{
		{hub.ErrOffline, "offline"},
		{fmt.Errorf("more: %w", hub.ErrInterrupted), "interrupted"},
		{&speech.Error{Status: 422, Code: "no_speech"}, "no_speech"},
		{errors.New("secret detail"), "failed"},
	} {
		if got := string(marshalError(c.err)); got != `{"code":"`+c.code+`"}` {
			t.Errorf("%v: got %s", c.err, got)
		}
	}
}
