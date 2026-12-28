package portabilityhttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	portapp "github.com/samuraisatoshi/ukar/internal/app/portability"
	portdom "github.com/samuraisatoshi/ukar/internal/domain/portability"
	portabilityhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/portability"
)

type fakeExporter struct {
	res portapp.ExportResult
	err error
}

func (f fakeExporter) Export(_ context.Context, _ portapp.ExportRequest) (portapp.ExportResult, error) {
	return f.res, f.err
}

type fakeImporter struct {
	res portapp.ImportResult
	err error
}

func (f fakeImporter) Import(_ context.Context, _ portapp.ImportRequest) (portapp.ImportResult, error) {
	return f.res, f.err
}

func postJSONRoute(mux *http.ServeMux, path string, body map[string]any) *httptest.ResponseRecorder {
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestPortabilityHandlers_RoutesAndStatusMapping(t *testing.T) {
	mux := http.NewServeMux()
	portabilityhttp.NewHandlers(
		fakeExporter{res: portapp.ExportResult{WorkspaceID: "ws-1", ArchivePath: "/tmp/ws-1.tipiti", Profile: "balanced"}},
		fakeImporter{res: portapp.ImportResult{WorkspaceID: "ws-2", MountMode: "nfsv3-ro", ZeroExtract: true, Unmounted: true}},
		"1.19.2",
	).Register(mux)

	for _, p := range []string{"/tools/workspace.export", "/api/workspace/export"} {
		rec := postJSONRoute(mux, p, map[string]any{"workspace_id": "ws-1", "output_path": "/tmp/ws-1.tipiti"})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: got %d (%s), want 200", p, rec.Code, rec.Body.String())
		}
	}
	for _, p := range []string{"/tools/workspace.import", "/api/workspace/import"} {
		rec := postJSONRoute(mux, p, map[string]any{"archive_path": "/tmp/ws-1.tipiti", "target_dir": "/tmp/ws-2"})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: got %d (%s), want 200", p, rec.Code, rec.Body.String())
		}
	}

	errCases := []struct {
		err  error
		want int
	}{
		{portdom.ErrWorkspaceCollision, http.StatusConflict},
		{portdom.ErrCorruptArchive, http.StatusUnprocessableEntity},
		{portdom.ErrTipitiNotFound, http.StatusServiceUnavailable},
		{portdom.ErrPathTraversal, http.StatusBadRequest},
		{portdom.ErrWorkspaceNotFound, http.StatusNotFound},
		{portdom.ErrImportLoadFailed, http.StatusUnprocessableEntity},
	}
	for _, tc := range errCases {
		m := http.NewServeMux()
		portabilityhttp.NewHandlers(fakeExporter{}, fakeImporter{err: tc.err}, "1.19.2").Register(m)
		rec := postJSONRoute(m, "/tools/workspace.import", map[string]any{"archive_path": "/tmp/a.tipiti", "target_dir": "/tmp/d"})
		if rec.Code != tc.want {
			t.Errorf("err %v: got %d, want %d", tc.err, rec.Code, tc.want)
		}
	}

	// Verify sanitized diagnostic detail crosses the wire on ErrImportLoadFailed (Issue #17).
	diagMsg := "portability: import table load failed: table=dm_entities row=1 sqlstate=23503 constraint=dm_entities_embedding_id_fkey"
	m := http.NewServeMux()
	portabilityhttp.NewHandlers(fakeExporter{}, fakeImporter{err: errors.Join(portdom.ErrImportLoadFailed, errors.New(diagMsg))}, "1.19.2").Register(m)
	rec := postJSONRoute(m, "/tools/workspace.import", map[string]any{"archive_path": "/tmp/a.tipiti", "target_dir": "/tmp/d"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("diag status: got %d, want 422", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	if !strings.Contains(body["error"], "sqlstate=23503") || !strings.Contains(body["error"], "table=dm_entities") {
		t.Fatalf("expected sanitized diagnostic in body, got %q", body["error"])
	}
}
