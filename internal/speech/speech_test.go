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
	got, err := NewClient("Earshot", []string{url + "/"}, "secret").Transcribe(context.Background(), []byte("RIFF"), "ko")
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
	got, err := NewClient("Mouthpiece", []string{url}, "").Speak(context.Background(), "Done.", "en")
	if err != nil || string(got) != "audio" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestFailover(t *testing.T) {
	closed := httptest.NewServer(nil)
	closed.Close()
	busy := serve(t, fail(503, "busy"))
	good := serve(t, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "{}") })
	if err := NewClient("Earshot", []string{closed.URL, busy, good}, "").Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	err := NewClient("Earshot", []string{closed.URL, busy}, "").Check(context.Background())
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "busy" {
		t.Fatalf("got %v", err)
	}
}

func TestNoFailoverOnOtherErrors(t *testing.T) {
	denied := serve(t, fail(401, "unauthorized"))
	next := serve(t, func(http.ResponseWriter, *http.Request) { t.Error("tried the next server after a 401") })
	err := NewClient("Earshot", []string{denied, next}, "secret").Check(context.Background())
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
	if err := NewClient("Earshot", nil, "").Check(context.Background()); err == nil {
		t.Fatal("want an error")
	}
}
