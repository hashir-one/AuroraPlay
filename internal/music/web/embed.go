package musicweb

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler returns an HTTP handler serving the Aurora Music Web PWA SPA and its static assets
// from embedded files. It strips an optional mountPrefix (e.g. "/music") cleanly so it works identically
// mounted at "/" in cmd/music sandbox or "/music/" inside TG-DIRL.
func Handler(mountPrefix string) http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	mountPrefix = strings.TrimRight(strings.TrimSpace(mountPrefix), "/")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if mountPrefix != "" && strings.HasPrefix(p, mountPrefix) {
			p = strings.TrimPrefix(p, mountPrefix)
		}
		clean := strings.TrimPrefix(path.Clean("/"+p), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}

		// Try serving an exact static asset first (assets/*, sw.js, manifest.webmanifest, etc.).
		if data, readErr := fs.ReadFile(sub, clean); readErr == nil {
			serveEmbeddedBytes(w, clean, data)
			return
		}

		// Never fall back to HTML for missing /assets/ or /api/ paths.
		if strings.HasPrefix(clean, "assets/") || strings.HasPrefix(clean, "api/") {
			http.NotFound(w, r)
			return
		}

		// SPA fallback to index.html for client-side navigation routes.
		idx, idxErr := fs.ReadFile(sub, "index.html")
		if idxErr != nil {
			http.NotFound(w, r)
			return
		}
		serveEmbeddedBytes(w, "index.html", idx)
	})
}

func serveEmbeddedBytes(w http.ResponseWriter, name string, data []byte) {
	ext := strings.ToLower(filepath.Ext(name))
	ct := mime.TypeByExtension(ext)
	switch ext {
	case ".js", ".mjs":
		ct = "application/javascript; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".html":
		ct = "text/html; charset=utf-8"
	case ".json", ".webmanifest":
		ct = "application/json; charset=utf-8"
	case ".svg":
		ct = "image/svg+xml"
	case ".png":
		ct = "image/png"
	case ".ico":
		ct = "image/x-icon"
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
