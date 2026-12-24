package pairing

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/brennanMKE/Shotcaller/internal/private"
)

// Credentials are what a paired runner needs to connect. They hold its key.
type Credentials struct {
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Key         string `json:"key"`
	Name        string `json:"name"` // as the app shows it
}

// String leaves out the key, so that printing credentials can't show it.
func (c Credentials) String() string { return c.Name + " at " + c.Address }

// Save writes the credentials to a file that only this user may read.
func (c Credentials) Save(path string) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return private.WriteFile(path, append(data, '\n'))
}

// LoadCredentials reads them, and refuses a file that others may read.
func LoadCredentials(path string) (Credentials, error) {
	var c Credentials
	info, err := os.Stat(path)
	if err != nil {
		return c, err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return c, fmt.Errorf("%s holds a key, but other users may read it: run chmod 600 on it", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil || c.Key == "" || !validFingerprint(c.Fingerprint) || CheckAddress(c.Address) != nil {
		return Credentials{}, errors.New(path + " is damaged: pair this computer again")
	}
	return c, nil
}
