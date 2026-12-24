package raghttp

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-ORPHAN-SCOPE-GC.md.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	wsdomain "github.com/samuraisatoshi/ukar/internal/domain/workspace"
)

type pruneFakeScopes struct{ states []domainmap.ScopeState }

func (f *pruneFakeScopes) GetAll(context.Context, string) ([]domainmap.ScopeState, error) {
	return f.states, nil
}
func (f *pruneFakeScopes) Save(context.Context, domainmap.ScopeState) error { return nil }

type pruneFakePruner struct {
	called bool
	keys   []string
	apply  bool
	report domainmap.OrphanPruneReport
	err    error
}

func (f *pruneFakePruner) PruneOrphanScopes(_ context.Context, ws string, keys []string, apply bool) (domainmap.OrphanPruneReport, error) {
	f.called, f.keys, f.apply = true, keys, apply
	r := f.report
	r.WorkspaceID, r.Applied = ws, apply
	return r, f.err
}

type pruneNotFoundWsRepo struct{ fakeWsRepo }

func (pruneNotFoundWsRepo) FindByID(context.Context, string) (*wsdomain.Workspace, error) {
	return nil, wsdomain.ErrNotFound
}

func pruneKey(root string) string {
	return domainmap.ComputeScopeKey(root, "go", domainmap.ExtractModeSyntax)
}

func pruneStates(roots ...string) *pruneFakeScopes {
	fs := &pruneFakeScopes{}
	for _, r := range roots {
		fs.states = append(fs.states, domainmap.ScopeState{ScopeKey: pruneKey(r)})
	}
	return fs
}

func pruneCall(t *testing.T, h *DomainMapPruneScopesHandlers, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	h.Register(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/tools/domainmap.prune-orphan-scopes", jsonBody(t, body)))
	return w
}

func newPruneHandlers(t *testing.T, scopes *pruneFakeScopes, wsDir string, pruner *pruneFakePruner) *DomainMapPruneScopesHandlers {
	t.Helper()
	roots := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	return NewDomainMapPruneScopesHandlers(scopes, roots, &fakeWsRepo{dir: wsDir}, pruner)
}

func TestPruneOrphanScopes_PreviewIsTheDefault(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	pruner := &pruneFakePruner{report: domainmap.OrphanPruneReport{
		Layers: []domainmap.PrunedLayer{{ScopeKey: pruneKey(gone), Root: gone, Language: "go", Mode: domainmap.ExtractModeSyntax, Files: 2, Entities: 5, Relations: 3}},
		Files:  2, Entities: 5, Relations: 3,
	}}
	h := newPruneHandlers(t, pruneStates(gone), t.TempDir(), pruner)

	w := pruneCall(t, h, map[string]any{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	if !pruner.called || pruner.apply {
		t.Fatalf("called=%v apply=%v, want a preview call (apply must be explicit)", pruner.called, pruner.apply)
	}
	var resp pruneScopesResp
	decodeBody(t, w, &resp)
	if resp.Applied || resp.Totals != (pruneTotalsJSON{Layers: 1, Files: 2, Entities: 5, Relations: 3}) {
		t.Errorf("resp = %+v, want preview totals 1/2/5/3", resp)
	}
	if len(resp.Layers) != 1 || resp.Layers[0].Root != gone || resp.Layers[0].Language != "go" || resp.Layers[0].Mode != "syntax" {
		t.Errorf("layers = %+v", resp.Layers)
	}
	if !strings.Contains(resp.Note, "Preview only") {
		t.Errorf("note = %q, want the preview note", resp.Note)
	}
}

func TestPruneOrphanScopes_ApplyIsExplicit(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	pruner := &pruneFakePruner{}
	h := newPruneHandlers(t, pruneStates(gone), t.TempDir(), pruner)

	w := pruneCall(t, h, map[string]any{"workspace_id": "ws", "apply": true})
	if w.Code != http.StatusOK || !pruner.apply {
		t.Fatalf("status %d apply=%v, want 200 and apply", w.Code, pruner.apply)
	}
	var resp pruneScopesResp
	decodeBody(t, w, &resp)
	if !resp.Applied || !strings.Contains(resp.Note, "ghost vectors") {
		t.Errorf("resp = %+v, want applied with the ghost-vector note", resp)
	}
}

func TestPruneOrphanScopes_RegisteredSymlinkedAndWorkspaceLayersAreKept(t *testing.T) {
	base := t.TempDir()
	wsDir := filepath.Join(base, "ws")
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	gone := filepath.Join(base, "gone")
	for _, d := range []string{wsDir, real} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// Layer roots are stored resolved; the registered root keeps the link.
	canonReal, err := canonicalDir(real)
	if err != nil {
		t.Fatal(err)
	}
	canonWs, err := canonicalDir(wsDir)
	if err != nil {
		t.Fatal(err)
	}

	roots := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	if _, err := roots.AddRoot(context.Background(), "ws", "linked", link, "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	pruner := &pruneFakePruner{}
	h := NewDomainMapPruneScopesHandlers(pruneStates(canonReal, canonWs, gone), roots, &fakeWsRepo{dir: wsDir}, pruner)

	w := pruneCall(t, h, map[string]any{"workspace_id": "ws"})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	if want := []string{pruneKey(gone)}; !reflect.DeepEqual(pruner.keys, want) {
		t.Fatalf("keys = %v, want %v: a symlinked registered root and the workspace directory must be kept", pruner.keys, want)
	}
}

func TestPruneOrphanScopes_BlockedLayersNameTheRootsToReanalyze(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	live := filepath.Join(t.TempDir(), "live")
	pruner := &pruneFakePruner{report: domainmap.OrphanPruneReport{
		Blocked: []domainmap.BlockedLayer{{
			LayerRef:  domainmap.LayerRef{Root: gone, Language: "go", Mode: domainmap.ExtractModeSyntax},
			ScopeKey:  pruneKey(gone),
			Reanalyze: []domainmap.LayerRef{{Root: live, Language: "go", Mode: domainmap.ExtractModeSyntax}},
		}},
	}}
	h := newPruneHandlers(t, pruneStates(gone), t.TempDir(), pruner)

	w := pruneCall(t, h, map[string]any{"workspace_id": "ws", "apply": true})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", w.Code, w.Body)
	}
	var resp pruneScopesResp
	decodeBody(t, w, &resp)
	if len(resp.Layers) != 0 || len(resp.Blocked) != 1 || resp.Totals.Blocked != 1 {
		t.Fatalf("resp = %+v, want no removed layer and one blocked", resp)
	}
	b := resp.Blocked[0]
	if b.Root != gone || b.Language != "go" || len(b.Reanalyze) != 1 || b.Reanalyze[0].Root != live || b.Reanalyze[0].Mode != "syntax" {
		t.Errorf("blocked = %+v, want the layer and the root to re-analyze", b)
	}
	if !strings.Contains(resp.Note, "Re-analyze") || !strings.Contains(resp.Note, "Removed.") {
		t.Errorf("note = %q, want the applied note plus the re-analyze advice", resp.Note)
	}
}

func TestPruneOrphanScopes_ErrorMapping(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	cases := []struct {
		name       string
		body       map[string]any
		build      func(t *testing.T) *DomainMapPruneScopesHandlers
		wantStatus int
		wantLeak   string
	}{
		{"missing workspace_id", map[string]any{}, func(t *testing.T) *DomainMapPruneScopesHandlers {
			return newPruneHandlers(t, pruneStates(gone), "", &pruneFakePruner{})
		}, http.StatusBadRequest, ""},
		{"workspace not found", map[string]any{"workspace_id": "nope"}, func(t *testing.T) *DomainMapPruneScopesHandlers {
			roots := dmapp.NewDomainRootService(newFakeDomainRootRepo())
			return NewDomainMapPruneScopesHandlers(pruneStates(gone), roots, &pruneNotFoundWsRepo{}, &pruneFakePruner{})
		}, http.StatusNotFound, ""},
		{"conflict", map[string]any{"workspace_id": "ws", "apply": true}, func(t *testing.T) *DomainMapPruneScopesHandlers {
			return newPruneHandlers(t, pruneStates(gone), t.TempDir(), &pruneFakePruner{err: domainmap.ErrPruneConflict})
		}, http.StatusConflict, ""},
		{"unexpected failure", map[string]any{"workspace_id": "ws", "apply": true}, func(t *testing.T) *DomainMapPruneScopesHandlers {
			return newPruneHandlers(t, pruneStates(gone), t.TempDir(), &pruneFakePruner{err: errors.New("pq: secret-dsn-detail")})
		}, http.StatusInternalServerError, "secret-dsn-detail"},
		{"roots registry unavailable", map[string]any{"workspace_id": "ws"}, func(t *testing.T) *DomainMapPruneScopesHandlers {
			return NewDomainMapPruneScopesHandlers(pruneStates(gone), nil, &fakeWsRepo{dir: t.TempDir()}, &pruneFakePruner{})
		}, http.StatusInternalServerError, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := pruneCall(t, tc.build(t), tc.body)
			if w.Code != tc.wantStatus {
				t.Fatalf("status %d, want %d (body: %s)", w.Code, tc.wantStatus, w.Body)
			}
			if tc.wantLeak != "" && strings.Contains(w.Body.String(), tc.wantLeak) {
				t.Errorf("body leaks internal detail %q: %s", tc.wantLeak, w.Body)
			}
			if tc.wantStatus == http.StatusConflict && w.Header().Get("Retry-After") == "" {
				t.Error("a conflict must carry Retry-After")
			}
		})
	}
}
