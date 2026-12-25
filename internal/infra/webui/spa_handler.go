package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed spa
var spaFS embed.FS

// spaSub returns the embedded SPA rooted at spa/ (index.html + hashed assets/).
// A missing embed is a fatal build misconfiguration, never a runtime condition.
func spaSub() fs.FS {
	sub, err := fs.Sub(spaFS, "spa")
	if err != nil {
		panic("webui: embed spa: " + err.Error())
	}
	return sub
}

// registerSPA serves the compiled Lit SPA under /web/. Hashed assets come from the embedded FS;
// every other /web/* path returns index.html, so the SPA client router owns deep links.
func registerSPA(mux *http.ServeMux) {
	sub := spaSub()

	assets := http.StripPrefix("/web/", http.FileServerFS(sub))
	mux.Handle("GET /web/assets/", cacheImmutable(assets))
	mux.Handle("GET /web/favicon.svg", assets)

	index := mustIndex(sub)
	mux.HandleFunc("GET /web/", serveSPAIndex(index))
	// Redirect bare /web (no trailing slash) and / directly to /web/.
	mux.HandleFunc("GET /web", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/web/", http.StatusFound)
	})
	// SPA is the front door; /ui/* legacy UI stays reachable directly.
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/web/", http.StatusFound)
	})
}

// mustIndex reads spa/index.html at startup — absence is a fatal build error.
func mustIndex(sub fs.FS) []byte {
	b, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		panic("webui: read spa/index.html: " + err.Error())
	}
	return b
}

// cacheImmutable marks hashed asset responses cacheable forever.
func cacheImmutable(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		next.ServeHTTP(w, r)
	})
}

// serveSPAIndex serves index.html with security headers and no-store caching. The page never holds the API token:
// /web/ is open, so a token in it would be readable with no auth (CD-SEC-UI-ROUTES-TOKEN-BYPASS).
func serveSPAIndex(raw []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(raw)
	}
}
