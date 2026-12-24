package webui

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
)

//go:embed guides
var guidesFS embed.FS

// guidesSub returns the embedded educational guides rooted at guides/
// (self-contained HTML files, no external CSS/JS/fonts -- openable offline).
// A missing embed is a fatal build misconfiguration, never a runtime condition.
func guidesSub() fs.FS {
	sub, err := fs.Sub(guidesFS, "guides")
	if err != nil {
		panic("webui: embed guides: " + err.Error())
	}
	return sub
}

// registerGuides serves the bundled educational guides under /web/guides/.
// The two curated pages are parsed as templates once. They take no data: the
// live ACVC Oracle excerpts went with the native acvc port (CD-ACVC-NATIVE-REMOVE).
// Any other embedded path is served as-is.
func registerGuides(mux *http.ServeMux) {
	sub := guidesSub()

	tmpl, err := template.ParseFS(sub, "quick-setup-guide.html", "full-detailed-guide.html")
	if err != nil {
		panic("webui: parse guide templates: " + err.Error())
	}

	serveTemplate := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if err := tmpl.ExecuteTemplate(w, name, nil); err != nil {
				http.Error(w, "render guide: "+err.Error(), http.StatusInternalServerError)
			}
		}
	}

	mux.HandleFunc("GET /web/guides/quick-setup-guide.html", serveTemplate("quick-setup-guide.html"))
	mux.HandleFunc("GET /web/guides/full-detailed-guide.html", serveTemplate("full-detailed-guide.html"))
	mux.Handle("GET /web/guides/", http.StripPrefix("/web/guides/", http.FileServerFS(sub)))
}
