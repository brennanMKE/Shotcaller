package keychain

import (
	"os"
	"testing"
	"time"
)

// Uses the computer's own keychain, for an item that it removes again.
func TestLive(t *testing.T) {
	if os.Getenv("SHOTCALLER_LIVE_KEYCHAIN") == "" {
		t.Skip("set SHOTCALLER_LIVE_KEYCHAIN=1 to run")
	}
	k := System()
	if !k.Available() {
		t.Fatal("not available")
	}
	name := "test " + time.Now().Format(time.RFC3339Nano)
	defer k.Delete(name)
	for _, value := range []string{"first", "second"} { // the second replaces the first
		if err := k.Set(name, value); err != nil {
			t.Fatal(err)
		}
		if got, err := k.Get(name); err != nil || got != value {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if err := k.Delete(name); err != nil {
		t.Fatal(err)
	}
	if got, err := k.Get(name); err == nil {
		t.Errorf("after deleting: %q", got)
	}
	if err := k.Delete(name); err != nil {
		t.Errorf("deleting what is gone: %v", err)
	}
}
