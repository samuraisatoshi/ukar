package raghttp

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

func purgeCall(t *testing.T, h *DomainMapPurgeVectorsHandlers, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	h.Register(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tools/domainmap.purge-ghost-vectors", jsonBody(t, body)))
	return w
}

func TestPurgeGhostVectors_PreviewIsTheDefault(t *testing.T) {
	p := &pruneFakePurger{report: domainmap.VectorPurgeReport{EntityVectors: 86706, CorpusVectors: 9954}}
	h := NewDomainMapPurgeVectorsHandlers(p, &fakeWsRepo{dir: t.TempDir()})

	w := purgeCall(t, h, map[string]any{"workspace_id": "ws"})
	if w.Code != http.StatusOK || p.calls != 1 || p.apply {
		t.Fatalf("status %d calls=%d apply=%v (body: %s), want one preview call", w.Code, p.calls, p.apply, w.Body)
	}
	var resp purgeVectorsResp
	decodeBody(t, w, &resp)
	if resp.Applied || resp.EntityVectors != 86706 || resp.CorpusVectors != 9954 || resp.Total != 96660 || resp.More {
		t.Errorf("resp = %+v, want the preview counts and a total", resp)
	}
	if !strings.Contains(resp.Note, "Preview only") {
		t.Errorf("note = %q, want the preview note", resp.Note)
	}
}

func TestPurgeGhostVectors_ApplyIsExplicitAndMoreIsReported(t *testing.T) {
	p := &pruneFakePurger{report: domainmap.VectorPurgeReport{EntityVectors: 200000, More: true}}
	h := NewDomainMapPurgeVectorsHandlers(p, &fakeWsRepo{dir: t.TempDir()})

	w := purgeCall(t, h, map[string]any{"workspace_id": "ws", "apply": true})
	if w.Code != http.StatusOK || !p.apply {
		t.Fatalf("status %d apply=%v, want 200 and apply", w.Code, p.apply)
	}
	var resp purgeVectorsResp
	decodeBody(t, w, &resp)
	if !resp.Applied || !resp.More || !strings.Contains(resp.Note, "call again") || !strings.Contains(resp.Note, "never affected") {
		t.Errorf("resp = %+v, want applied, more, and the call-again note", resp)
	}
}

func TestPurgeGhostVectors_ErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		body       map[string]any
		build      func(t *testing.T) *DomainMapPurgeVectorsHandlers
		wantStatus int
	}{
		{"missing workspace_id", map[string]any{}, func(t *testing.T) *DomainMapPurgeVectorsHandlers {
			return NewDomainMapPurgeVectorsHandlers(&pruneFakePurger{}, nil)
		}, http.StatusBadRequest},
		{"workspace not found", map[string]any{"workspace_id": "nope"}, func(t *testing.T) *DomainMapPurgeVectorsHandlers {
			return NewDomainMapPurgeVectorsHandlers(&pruneFakePurger{}, &pruneNotFoundWsRepo{})
		}, http.StatusNotFound},
		{"purger not wired", map[string]any{"workspace_id": "ws"}, func(t *testing.T) *DomainMapPurgeVectorsHandlers {
			return NewDomainMapPurgeVectorsHandlers(nil, nil)
		}, http.StatusInternalServerError},
		{"purge failure", map[string]any{"workspace_id": "ws", "apply": true}, func(t *testing.T) *DomainMapPurgeVectorsHandlers {
			return NewDomainMapPurgeVectorsHandlers(&pruneFakePurger{err: errors.New("pq: secret-dsn-detail")}, nil)
		}, http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := purgeCall(t, tc.build(t), tc.body)
			if w.Code != tc.wantStatus {
				t.Fatalf("status %d, want %d (body: %s)", w.Code, tc.wantStatus, w.Body)
			}
			if strings.Contains(w.Body.String(), "secret-dsn-detail") {
				t.Errorf("body leaks internal detail: %s", w.Body)
			}
		})
	}
}

// A workspace lookup that fails for another reason than not-found must not read as 404.
func TestPurgeGhostVectors_LookupFailureIsNot404(t *testing.T) {
	h := NewDomainMapPurgeVectorsHandlers(&pruneFakePurger{}, &failingLookupWsRepo{})
	if w := purgeCall(t, h, map[string]any{"workspace_id": "ws"}); w.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500 (body: %s)", w.Code, w.Body)
	}
}

type failingLookupWsRepo struct{ fakeWsRepo }

func (failingLookupWsRepo) FindByID(_ context.Context, _ string) (*wsdomain.Workspace, error) {
	return nil, errors.New("pq: connection refused")
}
