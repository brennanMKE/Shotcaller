package speech

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func fail(status int, code string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, `{"error":{"code":"`+code+`","message":"no"}}`)
	}
}

func client(name string, urls []string, token string) *Client {
	return NewClient(name, Target{URLs: urls, Token: func() (string, error) { return token, nil }})
}

func TestTranscribe(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/transcribe" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("path %q, authorization %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := io.ReadAll(file)
		if string(data) != "RIFF" || header.Header.Get("Content-Type") != "audio/wav" || r.FormValue("language") != "ko" {
			t.Errorf("file %q, type %q, language %q", data, header.Header.Get("Content-Type"), r.FormValue("language"))
		}
		io.WriteString(w, `{"text":"안녕하세요.","language":"ko","language_probability":null,"duration_s":1.8,"elapsed_ms":15}`)
	})
	got, err := client("Earshot", []string{url + "/"}, "secret").Transcribe(context.Background(), []byte("RIFF"), "ko")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Transcript{"안녕하세요.", "ko", 1.8, 15}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSpeak(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["text"] != "Done." || body["language"] != "en" || body["format"] != "wav" {
			t.Errorf("body %v", body)
		}
		io.WriteString(w, "audio")
	})
	got, err := client("Mouthpiece", []string{url}, "").Speak(context.Background(), "Done.", "en")
	if err != nil || string(got) != "audio" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestFailover(t *testing.T) {
	closed := httptest.NewServer(nil)
	closed.Close()
	busy := serve(t, fail(503, "busy"))
	good := serve(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "{}") })
	if err := client("Earshot", []string{closed.URL, busy, good}, "").Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := client("Earshot", []string{closed.URL, busy}, "").Check(context.Background())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "busy" {
		t.Fatalf("got %v", err)
	}
}

func TestNoFailoverOnOtherErrors(t *testing.T) {
	denied := serve(t, fail(401, "unauthorized"))
	next := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("tried the next server after a 401") })
	err := client("Earshot", []string{denied, next}, "secret").Check(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unauthorized") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("got %v", err)
	}
}

func TestOnlyPrivate(t *testing.T) {
	for address, want := range map[string]bool{
		"127.0.0.1:80": true, "192.168.1.5:80": true, "100.100.1.1:80": true, "[fd7a:115c:a1e0::1]:80": true,
		"8.8.8.8:443": false, "[2001:4860:4860::8888]:443": false,
	} {
		if got := onlyPrivate("tcp", address, nil) == nil; got != want {
			t.Errorf("%s: got %v", address, got)
		}
	}
}

func TestNoServers(t *testing.T) {
	if err := client("Earshot", nil, "").Check(context.Background()); err == nil {
		t.Fatal("want an error")
	}
}

func TestUse(t *testing.T) {
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		io.WriteString(w, r.Header.Get("Authorization")+" "+body["voice"])
	})
	c := client("Mouthpiece", nil, "old")
	c.Use(Target{URLs: []string{url}, Token: func() (string, error) { return "new", nil }, Voice: "male"})
	if got, err := c.Speak(context.Background(), "Done.", "en"); err != nil || string(got) != "Bearer new male" {
		t.Errorf("got %q, %v", got, err)
	}
	c.Use(Target{URLs: []string{url}, Token: func() (string, error) { return "", errors.New("locked") }})
	if _, err := c.Speak(context.Background(), "Done.", "en"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("got %v", err)
	}
}

func TestErrorsHaveNoToken(t *testing.T) {
	repeats := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"code":"unauthorized","message":"not `+r.Header.Get("Authorization")+`"}}`)
	})
	for _, token := range []string{"secret", "secret\nsecond line"} {
		err := client("Earshot", []string{repeats}, token).Check(context.Background())
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("got %v", err)
		}
	}
}

func TestWrongKindOfServer(t *testing.T) {
	earshot := serve(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"model":"whisper"}`) })
	mouthpiece := serve(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"voices":["female","male"]}`) })
	page := serve(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `<html>`) })
	for _, c := range []struct {
		name, url string
		ok        bool
	}{
		{"Earshot", earshot, true}, {"Mouthpiece", mouthpiece, true},
		{"Earshot", mouthpiece, false}, {"Mouthpiece", earshot, false}, {"Earshot", page, false},
	} {
		if err := client(c.name, []string{c.url}, "").Check(context.Background()); (err == nil) != c.ok {
			t.Errorf("%s at %s: got %v", c.name, c.url, err)
		}
	}
}
