// Package logfile is a log of limited size.
package logfile

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
)

// File keeps at most two files of max bytes: path, and the one before it with
// .old added. What Go prints about a crash goes there too.
type File struct {
	path string
	max  int64

	mu   sync.Mutex
	f    *os.File
	size int64
}

// Open continues the log at path.
func Open(path string, max int64) (*File, error) {
	l := &File{path: path, max: max}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	return l, l.open()
}

func (l *File) open() error {
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, info.Size()
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
	return nil
}

func (l *File) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil || l.size > 0 && l.size+int64(len(p)) > l.max {
		if l.f != nil {
			_ = debug.SetCrashOutput(nil, debug.CrashOptions{}) // Windows can't rename an open file
			l.f.Close()
			l.f = nil
		}
		if err := os.Rename(l.path, l.path+".old"); err != nil && !os.IsNotExist(err) {
			return 0, err
		}
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// Close ends the log.
func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	if l.f == nil {
		return nil
	}
	return l.f.Close()
}
