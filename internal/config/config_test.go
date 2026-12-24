package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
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

func TestOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	c, err := Load(path)
	if err != nil || c.Options != defaults() || c.SetupDone {
		t.Errorf("missing file: got %+v, %v", c.Options, err)
	}
	// A file from before there were options.
	os.WriteFile(path, []byte(`{"agent":{"workspace":"/w"}}`), 0o600)
	c, err = Load(path)
	want := defaults()
	want.SetupDone = true
	if err != nil || c.Options != want || c.Agent.Workspace != "/w" {
		t.Errorf("old file: got %+v, %v", c, err)
	}
	// What is wrong gets its default. History stays off if the file isn't clear.
	for bad, history := range map[string]bool{`{"voice":"robot"}`: true, `{"language":"French"}`: true, `{"wait_ms":-5}`: true, `{"history":{"days":-1}}`: false,
		`{"history":"no"}`: false, `{"earshot":{"urls":"http://a"},"history":{"on":"no"}}`: false, `{`: false} {
		os.WriteFile(path, []byte(bad), 0o600)
		c, err := Load(path)
		if err == nil || c.Voice != "female" || c.WaitMS != 250 || c.Language != "" || c.History.On != history || !c.SetupDone {
			t.Errorf("%s: got %+v, %v", bad, c.Options, err)
		}
	}
	// Colors that this version doesn't have give the default ones, and the rest stays.
	for _, bad := range []string{`{"theme":"neon","appearance":"dark","voice":"male"}`, `{"theme":"blue","appearance":"dim","voice":"male"}`, `{"theme":7,"voice":"male"}`} {
		os.WriteFile(path, []byte(bad), 0o600)
		c, err := Load(path)
		if known := c.Theme == "blue" && c.Appearance == "system" || c.Theme == "green" && c.Appearance != "dim"; err == nil || !known || c.Voice != "male" {
			t.Errorf("%s: got %+v, %v", bad, c.Options, err)
		}
	}
	os.WriteFile(path, []byte(`{"theme":"plum","appearance":"dark"}`), 0o600)
	if c, err := Load(path); err != nil || c.Theme != "plum" || c.Appearance != "dark" {
		t.Errorf("chosen colors: got %+v, %v", c.Options, err)
	}
	os.WriteFile(path, []byte(`{"earshot":{"urls":"http://a"},"mouthpiece":{"urls":["http://m"]},"wait_ms":-5,"language":"ko","history":{"on":true,"days":30}}`), 0o600)
	c, err = Load(path)
	if err == nil || c.Mouthpiece.URLs[0] != "http://m" || c.Language != "ko" || c.WaitMS != 250 || c.History != (History{On: true, Days: 30}) {
		t.Errorf("the good values are gone: %+v, %v", c, err)
	}
}

func TestSave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new folder")
	path := filepath.Join(dir, "config.json")
	c, _ := Load(path)
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, c) {
		t.Errorf("got %+v, %v", got, err)
	}
	os.WriteFile(path, []byte(`{"future":[1.50],"earshot":{"urls":["http://a"],"weight":2},"history":{"color":"red"},"agent":{"workspace":"/w"}}`), 0o644)
	c, _ = Load(path)
	c.Voice, c.Earshot.URLs = "male", []string{"http://b"}
	c.Agent = Agent{}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var got struct {
		Future  json.RawMessage
		Voice   string
		Earshot struct {
			URLs   []string
			Weight int
		}
		History struct{ Color string }
		Agent   Agent
	}
	if err := json.Unmarshal(data, &got); err != nil || !strings.Contains(string(got.Future), "1.50") || got.Voice != "male" ||
		got.Earshot.URLs[0] != "http://b" || got.Earshot.Weight != 2 || got.History.Color != "red" || got.Agent.Workspace != "/w" {
		t.Errorf("got %s, %v", data, err)
	}
	info, _ := os.Stat(path)
	if files, _ := os.ReadDir(dir); len(files) != 1 || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("files %v, mode %v", files, info.Mode())
	}

	bad := c
	bad.Mouthpiece.URLs = []string{"http://name:secret@host"}
	if err := Save(path, bad); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("got %v", err)
	}
	os.WriteFile(path, []byte("{broken"), 0o600)
	if err := Save(path, c); err == nil {
		t.Error("replaced a file it can't read")
	}
	if data, _ := os.ReadFile(path); string(data) != "{broken" {
		t.Errorf("got %q", data)
	}
}

func TestServerCheck(t *testing.T) {
	for address, ok := range map[string]bool{
		"http://127.0.0.1:8090": true, "https://mac.local": true, "http://[::1]:80": true,
		"": false, "mac.local:8090": false, "ftp://a": false, "http://": false, "http://:80": false, "http://a?b": false, "http://a b": false,
	} {
		if err := (Server{URLs: []string{address}}).Check(); (err == nil) != ok {
			t.Errorf("%q: got %v", address, err)
		}
	}
}
