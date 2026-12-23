package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type staticRoutes struct{ a *Agent }

func (h staticRoutes) register(mux *http.ServeMux) {
	a := h.a
	// Static SPA File Server
	fs := http.FileServer(http.Dir(a.life.cfg.StaticDir))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		clean := filepath.Clean(r.URL.Path)
		base := filepath.Base(clean)
		// Block hidden dotfiles / macOS AppleDouble artifacts (e.g. ._index.html)
		if strings.HasPrefix(base, ".") && base != "." {
			http.NotFound(w, r)
			return
		}
		full := filepath.Join(a.life.cfg.StaticDir, clean)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			if strings.HasPrefix(clean, "/assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			fs.ServeHTTP(w, r)
			return
		}
		// Never return index.html (200 text/html) for missing versioned asset bundles — forces clean 404 & vite:preloadError reload
		if strings.HasPrefix(clean, "/assets/") || strings.HasPrefix(clean, "/api/") {
			http.NotFound(w, r)
			return
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext == ".js" || ext == ".mjs" || ext == ".css" || ext == ".map" || ext == ".svg" || ext == ".png" || ext == ".jpg" || ext == ".webp" || ext == ".ico" || ext == ".woff2" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(a.life.cfg.StaticDir, "index.html"))
	})
}
