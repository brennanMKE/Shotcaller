package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log", "runner.log")
	for range 2 { // the second continues the first one's files
		l, err := Open(path, 100)
		if err != nil {
			t.Fatal(err)
		}
		for range 50 {
			if _, err := l.Write([]byte("nine bytes\n")); err != nil {
				t.Fatal(err)
			}
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := os.ReadDir(filepath.Dir(path))
	if len(files) != 2 {
		t.Errorf("got %v", files)
	}
	for _, f := range files {
		data, _ := os.ReadFile(filepath.Join(filepath.Dir(path), f.Name()))
		if len(data) > 100 || !strings.HasPrefix(string(data), "nine bytes\n") {
			t.Errorf("%s: %d bytes", f.Name(), len(data))
		}
	}
}
