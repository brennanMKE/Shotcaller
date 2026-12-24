//go:build darwin || linux

package runner

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// ErrRunning means that another process uses the same folder.
var ErrRunning = errors.New("another runner is using this folder")

// Lock keeps a second runner out of a folder: with the same key, both would
// take the same requests. It waits for one that is stopping. The lock ends with
// the process.
func Lock(dir string, wait time.Duration) (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for start := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		if time.Since(start) > wait {
			f.Close()
			return nil, ErrRunning
		}
	}
}
