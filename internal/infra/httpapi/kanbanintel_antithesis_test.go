package httpapi_test

// CD-GROOMING-ANTITHESIS-GATE: HTTP-level tests proving the antithesis-reviewed
// gate is wired into kanban.grooming-validate — created when the card's
// complexity profile is medium+ (a lower bar than sdd-tla's high-only
// threshold), absent otherwise, and the adversarial verdict surfaces in the
// response.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// sequencedInference returns responses[i] for the i-th Complete call (0-indexed),
// repeating the last response once exhausted. Lets a test drive the classifier's
// call and the antithesis service's call — both fed the same injected reasoner
// in NewKanbanIntelHandlersWithClassifier — with distinct payloads.
type sequencedInference struct {
	mu        sync.Mutex
	responses []string
	calls     int
}

func (s *sequencedInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.calls
	if i >= len(s.responses) {
		i = len(s.responses) - 1
	}
	s.calls++
	return s.responses[i], nil
}

// recordingGateRepo captures every gate name passed to SaveGate, so tests can
// assert exactly which gate(s) fired without depending on gate_created's
// cumulative count across ac-completeness/sdd-tla/grooming-confidence/vault.
type recordingGateRepo struct {
	mu    sync.Mutex
	names []string
}

func (g *recordingGateRepo) SaveGate(_ context.Context, gate kanban.Gate) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.names = append(g.names, gate.Name)
	return nil
}
func (g *recordingGateRepo) ListGates(_ context.Context, _ string) ([]kanban.Gate, error) {
	return nil, nil
}
func (g *recordingGateRepo) ListGatesByPhase(_ context.Context, _, _ string) ([]kanban.Gate, error) {
	return nil, nil
}
func (g *recordingGateRepo) has(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, n := range g.names {
		if n == name {
			return true
		}
	}
	return false
}

// antithesisTestCardReader serves a single fixed card regardless of ID.
type antithesisTestCardReader struct {
	card kanban.Card
}

func (r antithesisTestCardReader) GetCard(_ context.Context, id string) (kanban.Card, error) {
	c := r.card
	c.ID = id
	return c, nil
}
func (r antithesisTestCardReader) ListCards(_ context.Context, _ kanban.CardFilter) ([]kanban.Card, error) {
	return []kanban.Card{r.card}, nil
}

func buildAntithesisServer(t *testing.T, reasoner inference.LocalInference, gates *recordingGateRepo) *httptest.Server {
	t.Helper()
	card := kanban.Card{
		Title:       "antithesis gate test card",
		Description: "a card used to exercise the antithesis-reviewed gate",
		Criteria: []kanban.Criterion{
			{Description: "system does X under condition Y"},
			{Description: "system rejects Z with an error"},
		},
	}
	d := httpapi.KanbanIntelDeps{
		WorkspaceID: "WS-BOOT",
		Gates:       gates,
		Completer:   alwaysErrInference{},
		CardsFactory: func(_ string) kanban.CardReader {
			return antithesisTestCardReader{card: card}
		},
		MetaFactory: func(_ string) kanban.CardMetadataWriter {
			return &stubCardMeta21{}
		},
	}
	h := httpapi.NewKanbanIntelHandlersWithClassifier(d, reasoner)
	mux := http.NewServeMux()
	h.Register(mux)
	return httptest.NewServer(mux)
}

func postGroomingValidate(t *testing.T, srv *httptest.Server, cardID string) *http.Response {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"card_id": cardID})
	req, _ := http.NewRequest(http.MethodPost,
		srv.URL+"/tools/kanban.grooming-validate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	return resp
}

// TestGroomingValidate_AntithesisGate_TriggersOnMediumDimension: a card whose
// classifier eval reports a medium (not high) dimension must still get the
// antithesis-reviewed gate — proving the new threshold is strictly lower than
// sdd-tla's high-only bar. The adversarial verdict (refuted=true) must surface
// in the response.
func TestGroomingValidate_AntithesisGate_TriggersOnMediumDimension(t *testing.T) {
	t.Parallel()

	classifierResp := `{
		"requires_sdd_tla": false,
		"reason": "moderate risk",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency": "none", "state_machine": "medium", "distribution": "none",
			"security": "none", "data_integrity": "none", "algorithmic": "none"
		}
	}`
	antithesisResp := `{"refuted":true,"findings":["premise already invalidated by existing work"],"confidence":0.8}`
	reasoner := &sequencedInference{responses: []string{classifierResp, antithesisResp}}
	gates := &recordingGateRepo{}
	srv := buildAntithesisServer(t, reasoner, gates)
	defer srv.Close()

	resp := postGroomingValidate(t, srv, "CD-ANTI-1")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got struct {
		GateCreated bool `json:"gate_created"`
		Blocked     bool `json:"blocked"`
		Antithesis  *struct {
			Refuted    bool     `json:"refuted"`
			Findings   []string `json:"findings"`
			Confidence float64  `json:"confidence"`
		} `json:"antithesis"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if !gates.has("antithesis-reviewed") {
		t.Error("antithesis-reviewed gate was not created for a medium-dimension card")
	}
	if !got.Blocked {
		t.Error("card must be blocked while the antithesis-reviewed gate is pending")
	}
	if got.Antithesis == nil {
		t.Fatal("response must carry the antithesis verdict when the gate triggers")
	}
	if !got.Antithesis.Refuted || len(got.Antithesis.Findings) != 1 || got.Antithesis.Confidence != 0.8 {
		t.Errorf("unexpected antithesis verdict in response: %+v", got.Antithesis)
	}
}

// TestGroomingValidate_AntithesisGate_NotTriggeredOnLowComplexity: an all-none
// complexity profile must never trigger the antithesis gate, and the response
// must carry no antithesis verdict at all — the pass never even runs.
func TestGroomingValidate_AntithesisGate_NotTriggeredOnLowComplexity(t *testing.T) {
	t.Parallel()

	classifierResp := `{
		"requires_sdd_tla": false,
		"reason": "simple CRUD card",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency": "none", "state_machine": "none", "distribution": "none",
			"security": "none", "data_integrity": "none", "algorithmic": "none"
		}
	}`
	// Only one response queued: if the antithesis pass ran anyway, it would
	// consume and misparse this classifier-shaped JSON as a (harmless but
	// revealing) all-false verdict — the gate assertion below is what actually
	// proves it never ran.
	reasoner := &sequencedInference{responses: []string{classifierResp}}
	gates := &recordingGateRepo{}
	srv := buildAntithesisServer(t, reasoner, gates)
	defer srv.Close()

	resp := postGroomingValidate(t, srv, "CD-ANTI-2")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var got struct {
		Antithesis json.RawMessage `json:"antithesis"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if gates.has("antithesis-reviewed") {
		t.Error("antithesis-reviewed gate must not be created for an all-none complexity profile")
	}
	if got.Antithesis != nil {
		t.Errorf("response must omit antithesis when the gate did not trigger, got: %s", got.Antithesis)
	}
}
