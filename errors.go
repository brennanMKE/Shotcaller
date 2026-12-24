package main

import (
	"encoding/json"
	"errors"
	"net"

	"github.com/brennanMKE/Shotcaller/internal/hub"
	"github.com/brennanMKE/Shotcaller/internal/listener"
	"github.com/brennanMKE/Shotcaller/internal/speech"
)

// errorCode names an error for the page, so it never has to read the message.
func errorCode(err error) string {
	var server *speech.Error
	var request *hub.Error
	var connection *net.OpError
	switch {
	case errors.As(err, &request):
		return request.Code // such as offline, interrupted, away or unknown
	case errors.Is(err, errNoRemote):
		return "no_remote"
	case errors.Is(err, listener.ErrPort):
		return "bad_port"
	case errors.Is(err, listener.ErrAddress):
		return "bad_address"
	case errors.Is(err, listener.ErrEvery):
		return "every_interface"
	case errors.Is(err, listener.ErrListen):
		return "cannot_listen"
	case errors.Is(err, listener.ErrOff):
		return "not_listening"
	case errors.Is(err, listener.ErrNetwork):
		return "no_network"
	case errors.As(err, &server):
		return server.Code // as in the servers' contracts, such as no_speech
	case errors.As(err, &connection) && !connection.Timeout():
		return "network" // may work in a moment
	}
	return "failed"
}

// marshalError becomes the cause of the error that the page gets from Wails.
func marshalError(err error) []byte {
	data, _ := json.Marshal(map[string]string{"code": errorCode(err)})
	return data
}
