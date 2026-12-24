package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	c, err := Load(path)
	if err != nil || c.Earshot.URLs[0] != "http://127.0.0.1:8090" {
		t.Fatalf("missing file: got %+v, %v", c, err)
	}
	token := filepath.Join(dir, "token")
	os.WriteFile(token, []byte("secret\n"), 0o600)
	os.WriteFile(path, []byte(`{"earshot":{"urls":["http://a","http://b"],"token_file":"`+filepath.ToSlash(token)+`"}}`), 0o600)
	c, err = Load(path)
	if err != nil || len(c.Earshot.URLs) != 2 || c.Mouthpiece.URLs[0] != "http://127.0.0.1:8091" {
		t.Fatalf("got %+v, %v", c, err)
	}
	if got, err := c.Earshot.Token(); err != nil || got != "secret" {
		t.Fatalf("token: got %q, %v", got, err)
	}
	os.WriteFile(path, []byte("{"), 0o600)
	if _, err := Load(path); err == nil {
		t.Fatal("want an error for broken JSON")
	}
}
