// Package pairing introduces a runner on another computer to the app. Both
// sides are here: the app's list of runners, and the runner's key file.
// docs/protocol.md explains why it is safe.
package pairing

import (
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"strings"
)

// Path is where the app exchanges a code for a key.
const Path = "/v1/pair"

const scheme = "shotcaller"

// Invite is what the owner copies from the app to the runner. It says where the
// app is, how to know it, and that the runner was invited.
type Invite struct {
	Address     string // host:port
	Code        string // works once
	Fingerprint string // of the app's certificate
}

// String returns the text to copy.
func (i Invite) String() string {
	return scheme + "://" + i.Address + "/pair#" + i.Code + "." + i.Fingerprint
}

var errInvite = errors.New("this is not a complete pairing text: copy all of it from the app")

// ParseInvite reads the text that the app showed.
func ParseInvite(s string) (Invite, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != scheme { // the error would repeat the code
		return Invite{}, errInvite
	}
	code, fingerprint, _ := strings.Cut(u.Fragment, ".")
	if CheckAddress(u.Host) != nil || code == "" || !validFingerprint(fingerprint) {
		return Invite{}, errInvite
	}
	return Invite{Address: u.Host, Code: code, Fingerprint: fingerprint}, nil
}

// CheckAddress says whether an address is a host and a port.
func CheckAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" || strings.ContainsAny(address, "/@?# \t") {
		return errors.New("the address must be a host and a port, such as 100.64.0.5:47800")
	}
	return nil
}

func validFingerprint(s string) bool {
	b, err := base64.RawURLEncoding.DecodeString(s)
	return err == nil && len(b) == 32
}
