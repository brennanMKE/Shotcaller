package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/brennanMKE/Shotcaller/internal/config"
)

const pageStart = `<html lang="en">`

// themed sends the pages with the saved colors already named in them, so that
// a window never shows other colors first. Everything else is next's.
func themed(assets fs.FS, options func() config.Options, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := map[string]string{"/": "index.html", "/index.html": "index.html", "/developer.html": "developer.html"}[r.URL.Path]
		page, err := fs.ReadFile(assets, name)
		if name == "" || err != nil || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		o := options() // only values that config allows, so they need no escaping
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(bytes.Replace(page, []byte(pageStart), fmt.Appendf(nil, `<html lang="en" data-theme="%s" data-mode="%s">`, o.Theme, o.Appearance), 1))
	})
}
