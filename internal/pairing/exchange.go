package pairing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"

	"github.com/brennanMKE/Shotcaller/internal/protocol"
)

type request struct {
	Version int    `json:"version"`
	Code    string `json:"code"`
	About
}

type response struct {
	Key  string `json:"key"`
	Name string `json:"name"` // as the app shows it
}

// Handler accepts codes. Serve it only over TLS. paired is called after a
// success, and blocked when an address has sent too many wrong codes.
func (s *Store) Handler(paired func(Runner), blocked func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if len(r.Header.Values("Origin")) > 0 { // a web page
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var in request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			http.Error(w, "the request is not valid", http.StatusBadRequest)
			return
		}
		if in.Version != protocol.Version { // the code can be used after an update
			http.Error(w, protocol.Mismatch(protocol.Version, in.Version), http.StatusConflict)
			return
		}
		from, _, _ := net.SplitHostPort(r.RemoteAddr)
		key, runner, full, err := s.Redeem(from, in.Code, in.About)
		if full {
			blocked()
		}
		if errors.Is(err, ErrCode) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if err != nil {
			log.Print("could not save a paired runner: ", err)
			http.Error(w, "the app could not save this runner", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(response{Key: key, Name: runner.Name})
		paired(runner)
	})
}

// Pair uses an invite. The code is sent only once the app has shown the
// certificate that the invite names.
func Pair(ctx context.Context, invite Invite, about About) (Credentials, error) {
	body, err := json.Marshal(request{Version: protocol.Version, Code: invite.Code, About: about})
	if err != nil {
		return Credentials{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+invite.Address+Path, bytes.NewReader(body))
	if err != nil {
		return Credentials{}, errInvite
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := Client(invite.Fingerprint).Do(req)
	if err != nil {
		return Credentials{}, fmt.Errorf("could not reach the app: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return Credentials{}, err
	}
	if res.StatusCode != http.StatusOK {
		return Credentials{}, errors.New(strings.TrimSpace(string(data)))
	}
	var out response
	if err := json.Unmarshal(data, &out); err != nil || out.Key == "" {
		return Credentials{}, errors.New("the app's answer is not valid")
	}
	return Credentials{Address: invite.Address, Fingerprint: invite.Fingerprint, Key: out.Key, Name: out.Name}, nil
}
