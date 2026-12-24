//go:build !darwin && !linux

package runner

import (
	"errors"
	"time"
)

// ErrRunning means that another process uses the same folder.
var ErrRunning = errors.New("another runner is using this folder")

// Lock does nothing here: only the app starts a runner on this system.
func Lock(string, time.Duration) (unlock func(), err error) { return func() {}, nil }
