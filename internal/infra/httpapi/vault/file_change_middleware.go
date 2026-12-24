package vaulthttp

import (
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"

	"github.com/samuraisatoshi/ukar/internal/domain/filemanager"
)

// statusRecorder captures the HTTP status code written by a handler.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	return r.ResponseWriter.Write(b)
}

// withRAGSync wraps an http.HandlerFunc: after a 2xx response, fires syncFn async.
// The request body is fully buffered so both the middleware and the underlying
// handler can read it; the handler sees an identical body via a restored reader.
func withRAGSync(
	h http.HandlerFunc,
	syncer filemanager.RAGSyncer,
	syncFn func(syncer filemanager.RAGSyncer, body []byte),
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		if _, err := io.Copy(&buf, r.Body); err != nil {
			httputil.WriteError(w, http.StatusBadRequest, "failed to read request body")
			return
		}
		bodyBytes := buf.Bytes()
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		h(rec, r)

		if rec.status >= 200 && rec.status < 300 {
			captured := make([]byte, len(bodyBytes))
			copy(captured, bodyBytes)
			go syncFn(syncer, captured)
		}
	}
}

// syncIndex extracts "path" from the body and calls IndexPath.
func syncIndex(basePath string) func(filemanager.RAGSyncer, []byte) {
	return func(syncer filemanager.RAGSyncer, body []byte) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(body, &req); err != nil || req.Path == "" {
			return
		}
		syncer.IndexPath(filepath.Join(basePath, req.Path))
	}
}

// syncDelete extracts "path" and calls DeletePath.
func syncDelete(basePath string) func(filemanager.RAGSyncer, []byte) {
	return func(syncer filemanager.RAGSyncer, body []byte) {
		var req struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(body, &req); err != nil || req.Path == "" {
			return
		}
		syncer.DeletePath(filepath.Join(basePath, req.Path))
	}
}

// syncMove extracts "from"/"to" and calls DeletePath(from) + IndexPath(to).
func syncMove(basePath string) func(filemanager.RAGSyncer, []byte) {
	return func(syncer filemanager.RAGSyncer, body []byte) {
		var req struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return
		}
		if req.From != "" {
			syncer.DeletePath(filepath.Join(basePath, req.From))
		}
		if req.To != "" {
			syncer.IndexPath(filepath.Join(basePath, req.To))
		}
	}
}

// syncFilePath extracts "file_path" and calls IndexPath.
// Used by format write handlers (json/yaml/toml/xml/plist set operations).
func syncFilePath(basePath string) func(filemanager.RAGSyncer, []byte) {
	return func(syncer filemanager.RAGSyncer, body []byte) {
		var req struct {
			FilePath string `json:"file_path"`
		}
		if err := json.Unmarshal(body, &req); err != nil || req.FilePath == "" {
			return
		}
		syncer.IndexPath(filepath.Join(basePath, req.FilePath))
	}
}
