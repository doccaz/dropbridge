// Package ui serves the embedded web front-ends built from ./web.
package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// Handler serves the embedded build. Requests for "/" return entry
// (e.g. "index.html" or "admin.html"); everything else is looked up as a file.
func Handler(entry string) http.Handler { return handler(dist, "dist", entry) }

// HandlerFS is Handler over a custom filesystem (tests).
func HandlerFS(fsys fs.FS, entry string) http.Handler { return handler(fsys, "dist", entry) }

func handler(fsys fs.FS, root, entry string) http.Handler {
	sub, err := fs.Sub(fsys, root)
	if err != nil {
		panic(err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path)
		name := strings.TrimPrefix(p, "/")
		if name == "" {
			name = entry
		}
		// Each listener serves only its own entry page.
		if (name == "index.html" || name == "admin.html") && name != entry {
			http.NotFound(w, r)
			return
		}
		st, err := fs.Stat(sub, name)
		if err != nil || st.IsDir() || strings.HasPrefix(path.Base(name), ".") {
			if name == entry {
				http.Error(w, "web UI not built: run `make ui`", http.StatusServiceUnavailable)
				return
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		switch {
		case strings.HasPrefix(name, "assets/"):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		case w.Header().Get("Cache-Control") == "": // a caller (e.g. /s/<token>) may demand no-store
			w.Header().Set("Cache-Control", "no-cache")
		}
		http.ServeFileFS(w, r, sub, name)
	})
}
