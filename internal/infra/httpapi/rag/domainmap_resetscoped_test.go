package raghttp

// Rules under test: 12-Scope-Docs/CD-DOMAINMAP-RESET-SCOPED.md.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	dmapp "github.com/samuraisatoshi/ukar/internal/app/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

type pruneFakePurger struct {
	calls  int
	apply  bool
	report domainmap.VectorPurgeReport
	err    error
}

func (f *pruneFakePurger) PurgeGhostVectors(_ context.Context, ws string, apply bool) (domainmap.VectorPurgeReport, error) {
	f.calls, f.apply = f.calls+1, apply
	r := f.report
	r.WorkspaceID, r.Applied = ws, apply
	return r, f.err
}

func resetCall(t *testing.T, h *DomainMapTierBHandlers, body map[string]any) (code int, resp map[string]any, raw string) {
	t.Helper()
	w := serveTierB(t, h, "/tools/domainmap.reset", body)
	raw = w.Body.String()
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w.Code, resp, raw
}

func TestReset_FullResetAnswersWithTheVectorReport(t *testing.T) {
	iq, ci, co, rp, _, az, cr, vr := tbDefaults()
	rs := &tbFakeResetter{report: domainmap.VectorPurgeReport{EntityVectors: 3, CorpusVectors: 2}}
	h := buildTierB(iq, ci, co, rp, rs, az, cr, vr)

	code, resp, raw := resetCall(t, h, map[string]any{"workspace_id": "ws"})
	if code != http.StatusOK || !rs.called {
		t.Fatalf("status %d called=%v (body: %s)", code, rs.called, raw)
	}
	vectors, _ := resp["vectors"].(map[string]any)
	if resp["reset"] != true || vectors["entity_vectors"] != float64(3) || vectors["corpus_vectors"] != float64(2) || vectors["total"] != float64(5) {
		t.Errorf("resp = %v, want reset=true and the purge counts", resp)
	}
}

// The removal committed, so a purge failure is an explicit flag in a 200 (see purgeFailedNote).
func TestReset_PurgeFailureAfterTheRemovalIsAFlagNotAnError(t *testing.T) {
	iq, ci, co, rp, _, az, cr, vr := tbDefaults()
	rs := &tbFakeResetter{report: domainmap.VectorPurgeReport{EntityVectors: 1}, err: errors.Join(domainmap.ErrVectorPurgeFailed, errors.New("pq: secret-dsn-detail"))}
	h := buildTierB(iq, ci, co, rp, rs, az, cr, vr)

	code, resp, raw := resetCall(t, h, map[string]any{"workspace_id": "ws"})
	if code != http.StatusOK || resp["reset"] != true || resp["purge_failed"] != true {
		t.Fatalf("status %d (body: %s), want 200 with reset=true and purge_failed=true", code, raw)
	}
	if !strings.Contains(raw, "domainmap.purge-ghost-vectors") || strings.Contains(raw, "secret-dsn-detail") {
		t.Errorf("body = %s, want the follow-up tool named and no internal detail", raw)
	}
}

// The PRESENCE of a selector key decides, not its value: an empty string or apply=false (what an
// agent sends to "preview") must never fall through to a full reset.
func TestReset_AnySelectorKeyNeverFallsBackToAFullReset(t *testing.T) {
	bodies := map[string]map[string]any{
		"language":          {"workspace_id": "ws", "language": "go"},
		"empty language":    {"workspace_id": "ws", "language": ""},
		"empty root":        {"workspace_id": "ws", "root": ""},
		"empty root_name":   {"workspace_id": "ws", "root_name": ""},
		"empty mode":        {"workspace_id": "ws", "mode": ""},
		"apply false alone": {"workspace_id": "ws", "apply": false},
		"apply true alone":  {"workspace_id": "ws", "apply": true},
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			iq, ci, co, rp, _, az, cr, vr := tbDefaults()
			rs := &tbFakeResetter{}
			h := buildTierB(iq, ci, co, rp, rs, az, cr, vr)

			// Scoped reset not wired: refused, never a full reset.
			if code, _, raw := resetCall(t, h, body); code != http.StatusInternalServerError || rs.called {
				t.Fatalf("unwired: status %d called=%v (body: %s), want 500 and no reset", code, rs.called, raw)
			}

			// Wired: no root or root_name is an invalid selector, still not a full reset.
			h.SetScopedReset(NewDomainMapScopedResetHandlers(pruneStates(), dmapp.NewDomainRootService(newFakeDomainRootRepo()), &fakeWsRepo{dir: t.TempDir()}, &pruneFakePruner{}))
			if code, _, raw := resetCall(t, h, body); code != http.StatusBadRequest || rs.called {
				t.Fatalf("wired: status %d called=%v (body: %s), want 400 and no reset", code, rs.called, raw)
			}
		})
	}
}

// workspace_id alone keeps the documented full-reset behavior.
func TestReset_WorkspaceIDAloneStillResetsEverything(t *testing.T) {
	iq, ci, co, rp, _, az, cr, vr := tbDefaults()
	rs := &tbFakeResetter{}
	h := buildTierB(iq, ci, co, rp, rs, az, cr, vr)

	if code, _, raw := resetCall(t, h, map[string]any{"workspace_id": "ws"}); code != http.StatusOK || !rs.called {
		t.Fatalf("status %d called=%v (body: %s), want 200 and a full reset", code, rs.called, raw)
	}
}

// scopedFixture registers root "api" (go) and stores one layer for it plus one orphan layer.
func scopedFixture(t *testing.T, pruner *pruneFakePruner, purger *pruneFakePurger) (*DomainMapTierBHandlers, string) {
	t.Helper()
	api, other := t.TempDir(), t.TempDir()
	roots := dmapp.NewDomainRootService(newFakeDomainRootRepo())
	if _, err := roots.AddRoot(context.Background(), "ws", "api", api, "go"); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	canonAPI, err := canonicalDir(api)
	if err != nil {
		t.Fatal(err)
	}
	scoped := NewDomainMapScopedResetHandlers(pruneStates(canonAPI, other), roots, &fakeWsRepo{dir: t.TempDir()}, pruner)
	if purger != nil {
		scoped.SetVectorPurger(purger)
	}
	iq, ci, co, rp, rs, az, cr, vr := tbDefaults()
	h := buildTierB(iq, ci, co, rp, rs, az, cr, vr)
	h.SetScopedReset(scoped)
	return h, canonAPI
}

func TestScopedReset_PreviewIsTheDefaultAndOnlyTheSelectedRootIsSent(t *testing.T) {
	pruner := &pruneFakePruner{}
	h, canonAPI := scopedFixture(t, pruner, nil)

	code, resp, raw := resetCall(t, h, map[string]any{"workspace_id": "ws", "root_name": "api"})
	if code != http.StatusOK {
		t.Fatalf("status %d (body: %s)", code, raw)
	}
	if want := []string{pruneKey(canonAPI)}; !reflect.DeepEqual(pruner.keys, want) || pruner.apply {
		t.Fatalf("pruner keys=%v apply=%v, want only the api layer as a preview", pruner.keys, pruner.apply)
	}
	if resp["applied"] != false {
		t.Errorf("resp = %v, want a preview", resp)
	}
}

func TestScopedReset_ApplyReportsThePurgedVectors(t *testing.T) {
	pruner := &pruneFakePruner{}
	pruner.report.Layers = []domainmap.PrunedLayer{{Root: "/x", Language: "go", Mode: domainmap.ExtractModeSyntax, Entities: 4}}
	purger := &pruneFakePurger{report: domainmap.VectorPurgeReport{EntityVectors: 9}}
	h, _ := scopedFixture(t, pruner, purger)

	code, resp, raw := resetCall(t, h, map[string]any{"workspace_id": "ws", "root_name": "api", "apply": true})
	if code != http.StatusOK || !pruner.apply || purger.calls != 1 {
		t.Fatalf("status %d apply=%v purges=%d (body: %s), want one applied purge", code, pruner.apply, purger.calls, raw)
	}
	if vectors, _ := resp["vectors"].(map[string]any); vectors["entity_vectors"] != float64(9) {
		t.Errorf("resp = %v, want the purge counts attached", resp)
	}
}

func TestScopedReset_ErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		body       map[string]any
		pruneErr   error
		wantStatus int
		wantText   string
	}{
		{"unknown root name", map[string]any{"workspace_id": "ws", "root_name": "nope"}, nil, http.StatusNotFound, "prune-orphan-scopes"},
		{"unregistered path", map[string]any{"workspace_id": "ws", "root": "/never/registered"}, nil, http.StatusNotFound, "prune-orphan-scopes"},
		{"both root and name", map[string]any{"workspace_id": "ws", "root": "/x", "root_name": "api"}, nil, http.StatusBadRequest, "exactly one"},
		{"bad mode", map[string]any{"workspace_id": "ws", "root_name": "api", "mode": "deep"}, nil, http.StatusBadRequest, "syntax or type_check"},
		{"conflict", map[string]any{"workspace_id": "ws", "root_name": "api", "apply": true}, domainmap.ErrPruneConflict, http.StatusConflict, "retry"},
		{"unexpected failure", map[string]any{"workspace_id": "ws", "root_name": "api", "apply": true}, errors.New("pq: secret-dsn-detail"), http.StatusInternalServerError, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := scopedFixture(t, &pruneFakePruner{err: tc.pruneErr}, nil)
			code, _, raw := resetCall(t, h, tc.body)
			if code != tc.wantStatus || !strings.Contains(raw, tc.wantText) {
				t.Fatalf("status %d (body: %s), want %d containing %q", code, raw, tc.wantStatus, tc.wantText)
			}
			if strings.Contains(raw, "secret-dsn-detail") {
				t.Errorf("body leaks internal detail: %s", raw)
			}
		})
	}
}

// The removal committed, so a purge failure is an explicit flag in a 200 (a 5xx would invite
// a blind retry of a destructive call and its body is masked by the HTTP layer).
func TestScopedReset_PurgeFailureAfterTheRemovalIsAFlagNotAnError(t *testing.T) {
	pruner := &pruneFakePruner{}
	pruner.report.Layers = []domainmap.PrunedLayer{{Root: "/x", Entities: 4}}
	pruner.report.Entities = 4
	h, _ := scopedFixture(t, pruner, &pruneFakePurger{err: errors.New("pq: secret-dsn-detail")})

	code, resp, raw := resetCall(t, h, map[string]any{"workspace_id": "ws", "root_name": "api", "apply": true})
	if code != http.StatusOK || resp["purge_failed"] != true {
		t.Fatalf("status %d (body: %s), want 200 with purge_failed=true", code, raw)
	}
	totals, _ := resp["totals"].(map[string]any)
	if totals["entities"] != float64(4) || !strings.Contains(raw, "domainmap.purge-ghost-vectors") || strings.Contains(raw, "secret-dsn-detail") {
		t.Errorf("body = %s, want the removed count, the follow-up tool named and no internal detail", raw)
	}
}
