package main

import (
	"encoding/json"
	"errors"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// errorCode names an error for the page, so it never has to read the message.
func errorCode(err error) string {
	var server *speech.Error
	switch {
	case errors.Is(err, hub.ErrOffline):
		return "offline"
	case errors.Is(err, hub.ErrInterrupted):
		return "interrupted"
	case errors.As(err, &server):
		return server.Code // as in the servers' contracts, such as no_speech
	}
	return "failed"
}

// marshalError becomes the cause of the error that the page gets from Wails.
func marshalError(err error) []byte {
	data, _ := json.Marshal(map[string]string{"code": errorCode(err)})
	return data
}
