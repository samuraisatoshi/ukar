package httpapi_test

// CD-722: grooming-validate cross-workspace classifier persist test.
// Verifies that when X-Ukar-Workspace: WS-B is sent, the SDD-TLA eval is
// persisted via the WS-B meta (not the boot workspace meta).

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// ── fakes ─────────────────────────────────────────────────────────────────────

// trackingMeta records every SetMetadata call so tests can assert which
// workspace's meta received the persist.
type trackingMeta struct {
	mu      sync.Mutex
	calls   []metaCall
	wsLabel string // human label for assertions
}

type metaCall struct {
	CardID string
	Key    string
}

func (m *trackingMeta) SetMetadata(_ context.Context, cardID, key, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, metaCall{CardID: cardID, Key: key})
	return nil
}

func (m *trackingMeta) GetMetadata(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

func (m *trackingMeta) calledWithKey(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.calls {
		if c.Key == key {
			return true
		}
	}
	return false
}

// deterministicInference returns a valid SDD-TLA JSON eval without calling
// any real LLM. Avoids Ollama dependency in unit tests (CD-722).
type deterministicInference struct {
	response string
}

func (d *deterministicInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return d.response, nil
}

// fakeClassifierInference returns requires_sdd_tla=false with all-none
// dimensions, so no sdd-tla gate is created and the handler returns 200.
func fakeClassifierInference() inference.LocalInference {
	return &deterministicInference{response: `{
		"requires_sdd_tla": false,
		"reason": "simple CRUD card",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency":    "none",
			"state_machine":  "none",
			"distribution":   "none",
			"security":       "none",
			"data_integrity": "none",
			"algorithmic":    "none"
		}
	}`}
}

// wsCardReaderFor returns a CardReader that has exactly one card with the
// given ID scoped to wsID.
func wsCardReaderFor(wsID, cardID string) kanban.CardReader {
	return &wsCardReader{
		workspaceID: wsID,
		card: kanban.Card{
			ID:          cardID,
			WorkspaceID: wsID,
			Title:       "cross-ws card",
			Description: "desc",
			Criteria:    []kanban.Criterion{{Description: "AC1"}},
		},
	}
}

// ── server builder ────────────────────────────────────────────────────────────

// buildClassifyWSServer creates a KanbanIntelHandlers server where:
//   - bootWS = "WS-BOOT" → has NO cards + bootMeta tracking
//   - "WS-B"             → has cardID    + wsBMeta  tracking
//
// The classifier is wired with a deterministic (fake) inference engine so no
// real Ollama call is made. Factories key meta tracking by workspace.
func buildClassifyWSServer(
	t *testing.T,
	cardID string,
	bootMeta, wsBMeta *trackingMeta,
) *httptest.Server {
	t.Helper()

	const (
		bootWS = "WS-BOOT"
		wsB    = "WS-B"
	)

	metas := map[string]*trackingMeta{
		bootWS: bootMeta,
		wsB:    wsBMeta,
	}
	readers := map[string]kanban.CardReader{
		wsB: wsCardReaderFor(wsB, cardID),
	}

	d := httpapi.KanbanIntelDeps{
		WorkspaceID: bootWS,
		Gates:       &stubGateRepo21{},
		Completer:   alwaysErrInference{},
		CardsFactory: func(ws string) kanban.CardReader {
			if r, ok := readers[ws]; ok {
				return r
			}
			// unknown workspace → empty reader (no cards)
			return &wsCardReader{workspaceID: ws}
		},
		MetaFactory: func(ws string) kanban.CardMetadataWriter {
			if m, ok := metas[ws]; ok {
				return m
			}
			return &stubCardMeta21{}
		},
	}

	h := httpapi.NewKanbanIntelHandlersWithClassifier(d, fakeClassifierInference())
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

// ── tests ─────────────────────────────────────────────────────────────────────

// TestGroomingValidate_ClassifierPersistsToEffectiveWS: when X-Ukar-Workspace=WS-B
// the classifier must persist the SDD-TLA eval to WS-B meta, NOT to boot meta.
func TestGroomingValidate_ClassifierPersistsToEffectiveWS(t *testing.T) {
	t.Parallel()

	const cardID = "CD-WB-722"

	bootMeta := &trackingMeta{wsLabel: "WS-BOOT"}
	wsBMeta := &trackingMeta{wsLabel: "WS-B"}

	srv := buildClassifyWSServer(t, cardID, bootMeta, wsBMeta)
	defer srv.Close()

	body := `{"card_id":"` + cardID + `"}`
	req, _ := http.NewRequest(http.MethodPost,
		srv.URL+"/tools/kanban.grooming-validate",
		bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", "WS-B")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	// The SDD-TLA eval key must have been persisted in WS-B meta.
	if !wsBMeta.calledWithKey(kanban.SddTlaMetaKey) {
		t.Errorf("WS-B meta was NOT called with key %q (eval not persisted to effective workspace)", kanban.SddTlaMetaKey)
	}
	// Boot meta must NOT have received the SDD-TLA eval persist.
	if bootMeta.calledWithKey(kanban.SddTlaMetaKey) {
		t.Errorf("boot meta (WS-BOOT) received SDD-TLA eval persist — cross-workspace leak!")
	}
}

// TestGroomingValidate_ClassifierPersistsToBootWS: without X-Ukar-Workspace
// header, effectiveWS falls back to boot → persist must go to boot meta.
func TestGroomingValidate_ClassifierPersistsToBootWS(t *testing.T) {
	t.Parallel()

	const cardID = "CD-BOOT-722"

	bootMeta := &trackingMeta{wsLabel: "WS-BOOT"}
	wsBMeta := &trackingMeta{wsLabel: "WS-B"}

	// Build server where boot workspace = WS-B (so the card is found without header).
	const wsB = "WS-B"
	d := httpapi.KanbanIntelDeps{
		WorkspaceID: wsB, // boot IS WS-B
		Gates:       &stubGateRepo21{},
		Completer:   alwaysErrInference{},
		CardsFactory: func(ws string) kanban.CardReader {
			if ws == wsB {
				return wsCardReaderFor(wsB, cardID)
			}
			return &wsCardReader{workspaceID: ws}
		},
		MetaFactory: func(ws string) kanban.CardMetadataWriter {
			switch ws {
			case "WS-BOOT":
				return bootMeta
			case wsB:
				return wsBMeta
			default:
				return &stubCardMeta21{}
			}
		},
	}
	h := httpapi.NewKanbanIntelHandlersWithClassifier(d, fakeClassifierInference())
	mux := http.NewServeMux()
	h.Register(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	body := `{"card_id":"` + cardID + `"}`
	req, _ := http.NewRequest(http.MethodPost,
		srv.URL+"/tools/kanban.grooming-validate",
		bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	// No X-Ukar-Workspace header → effectiveWS = bootWS = WS-B

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}

	// WS-B IS the boot workspace; persist must go there.
	if !wsBMeta.calledWithKey(kanban.SddTlaMetaKey) {
		t.Errorf("WS-B (boot) meta was NOT called with key %q", kanban.SddTlaMetaKey)
	}
}

// TestGroomingValidate_CrossWS_Returns200: end-to-end smoke — cross-workspace
// grooming-validate returns 200 (not 503 persist error) with fake inference.
func TestGroomingValidate_CrossWS_Returns200(t *testing.T) {
	t.Parallel()

	const cardID = "CD-WB-SMOKE"

	bootMeta := &trackingMeta{wsLabel: "WS-BOOT"}
	wsBMeta := &trackingMeta{wsLabel: "WS-B"}

	srv := buildClassifyWSServer(t, cardID, bootMeta, wsBMeta)
	defer srv.Close()

	body, _ := json.Marshal(map[string]string{"card_id": cardID})
	req, _ := http.NewRequest(http.MethodPost,
		srv.URL+"/tools/kanban.grooming-validate",
		bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Ukar-Workspace", "WS-B")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Errorf("want 200, got %d (cross-workspace grooming-validate must not fail with 503)", resp.StatusCode)
	}
}

// ── exported constructor (test seam) ─────────────────────────────────────────
// NewKanbanIntelHandlersWithClassifier is declared in kanbanintel.go to allow
// tests to inject a custom inference engine into the classifier.
// The _ below is just a compile-time check that the function exists and the
// classifier type is compatible.
var _ = kbapp.NewSddTlaClassifier
