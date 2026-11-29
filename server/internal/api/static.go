package api

import (
	"io/fs"
	"net/http"
	"strings"
)

// static serves the embedded Vue SPA, falling back to index.html for client routes.
func (a *API) static() http.Handler {
	if a.web == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "web console not built (run `make web`)", 404)
		})
	}
	files := http.FileServer(http.FS(a.web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(a.web, p); err != nil {
			if strings.HasPrefix(p, "api/") || strings.HasPrefix(p, "ws/") {
				http.NotFound(w, r)
				return
			}
			r.URL.Path = "/"
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		// basic hardening headers
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "same-origin")
		files.ServeHTTP(w, r)
	})
}
