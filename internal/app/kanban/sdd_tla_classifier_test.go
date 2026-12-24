package kbapp_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	kbapp "github.com/samuraisatoshi/ukar/internal/app/kanban"
)

// ── fakes ─────────────────────────────────────────────────────────────────────

type stubInference struct{ response string }

func (s *stubInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	return s.response, nil
}

type stubMeta struct{}

func (s *stubMeta) SetMetadata(_ context.Context, _, _, _ string) error { return nil }
func (s *stubMeta) GetMetadata(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

func newClassifier(llmResponse string) *kbapp.SddTlaClassifier {
	return kbapp.NewSddTlaClassifier(kbapp.SddTlaClassifierPorts{
		Inference: &stubInference{response: llmResponse},
		Meta:      &stubMeta{},
	})
}

func stubCard() kanban.Card {
	return kanban.Card{
		ID:          "CD-TEST",
		Title:       "test card",
		Description: "does something",
		Criteria:    []kanban.Criterion{{Description: "AC1: something"}},
	}
}

// ── T03: threshold override ───────────────────────────────────────────────────

// TestClassifier_HighDimension_ForcesRequiresTrue: LLM says false but data_integrity=high
// → threshold override sets requires_sdd_tla=true.
func TestClassifier_HighDimension_ForcesRequiresTrue(t *testing.T) {
	llmResp := `{
		"requires_sdd_tla": false,
		"reason": "simple migration",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency": "none",
			"state_machine": "none",
			"distribution": "none",
			"security": "none",
			"data_integrity": "high",
			"algorithmic": "none"
		}
	}`
	c := newClassifier(llmResp)
	eval, err := c.Classify(context.Background(), stubCard(), &stubMeta{})
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if !eval.Requires {
		t.Error("want requires_sdd_tla=true (data_integrity=high threshold), got false")
	}
	if eval.ComplexityProfile.DataIntegrity != kanban.DimensionHigh {
		t.Errorf("DataIntegrity = %q, want high", eval.ComplexityProfile.DataIntegrity)
	}
}

// TestClassifier_AllLowDimensions_RespectsLLM: all dimensions low and LLM says false
// → no override, requires_sdd_tla remains false.
func TestClassifier_AllLowDimensions_RespectsLLM(t *testing.T) {
	llmResp := `{
		"requires_sdd_tla": false,
		"reason": "simple CRUD",
		"risk_factors": [],
		"complexity_profile": {
			"concurrency": "none",
			"state_machine": "low",
			"distribution": "none",
			"security": "none",
			"data_integrity": "none",
			"algorithmic": "none"
		}
	}`
	c := newClassifier(llmResp)
	eval, err := c.Classify(context.Background(), stubCard(), &stubMeta{})
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if eval.Requires {
		t.Error("want requires_sdd_tla=false (no high dimension, LLM says false)")
	}
}

// TestClassifier_Concurrency_High: concurrency=high triggers override.
func TestClassifier_Concurrency_High(t *testing.T) {
	llmResp := `{
		"requires_sdd_tla": false,
		"reason": "concurrent access",
		"risk_factors": ["concurrency"],
		"complexity_profile": {
			"concurrency": "high",
			"state_machine": "none",
			"distribution": "none",
			"security": "none",
			"data_integrity": "none",
			"algorithmic": "none"
		}
	}`
	eval, err := newClassifier(llmResp).Classify(context.Background(), stubCard(), &stubMeta{})
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	if !eval.Requires {
		t.Error("want requires_sdd_tla=true (concurrency=high)")
	}
}

// ── T02: profile parsing ──────────────────────────────────────────────────────

// TestClassifier_ParsesAllSixDimensions: verifies correct parsing of all 6 fields.
func TestClassifier_ParsesAllSixDimensions(t *testing.T) {
	llmResp := `{
		"requires_sdd_tla": true,
		"reason": "multiple risk dimensions",
		"risk_factors": ["concurrency","distribution"],
		"complexity_profile": {
			"concurrency": "high",
			"state_machine": "medium",
			"distribution": "high",
			"security": "low",
			"data_integrity": "medium",
			"algorithmic": "low"
		}
	}`
	eval, err := newClassifier(llmResp).Classify(context.Background(), stubCard(), &stubMeta{})
	if err != nil {
		t.Fatalf("Classify: %v", err)
	}
	p := eval.ComplexityProfile
	checks := map[string][2]kanban.DimensionLevel{
		"concurrency":    {p.Concurrency, kanban.DimensionHigh},
		"state_machine":  {p.StateMachine, kanban.DimensionMedium},
		"distribution":   {p.Distribution, kanban.DimensionHigh},
		"security":       {p.Security, kanban.DimensionLow},
		"data_integrity": {p.DataIntegrity, kanban.DimensionMedium},
		"algorithmic":    {p.Algorithmic, kanban.DimensionLow},
	}
	for dim, pair := range checks {
		if pair[0] != pair[1] {
			t.Errorf("%s = %q, want %q", dim, pair[0], pair[1])
		}
	}
}

// ── CD-770: persist-once determinism ──────────────────────────────────────────

// countingInference records how many times Complete is invoked so tests can
// assert the LLM is skipped on cache hits.
type countingInference struct {
	response string
	calls    int
}

func (c *countingInference) Complete(_ context.Context, _ inference.CompletionRequest) (string, error) {
	c.calls++
	return c.response, nil
}

// memMeta is a map-backed CardMetadataWriter so persist-once read-back works.
type memMeta struct{ store map[string]string }

func newMemMeta() *memMeta { return &memMeta{store: map[string]string{}} }

func (m *memMeta) SetMetadata(_ context.Context, cardID, key, value string) error {
	m.store[cardID+"\x00"+key] = value
	return nil
}

func (m *memMeta) GetMetadata(_ context.Context, cardID, key string) (string, error) {
	return m.store[cardID+"\x00"+key], nil
}

const lowProfileResp = `{
	"requires_sdd_tla": false,
	"reason": "simple CRUD",
	"risk_factors": [],
	"complexity_profile": {
		"concurrency": "none",
		"state_machine": "low",
		"distribution": "none",
		"security": "none",
		"data_integrity": "none",
		"algorithmic": "none"
	}
}`

// TestClassifier_PersistOnce_ReusesCachedEval: classifying the same card twice
// calls the LLM only once; the second run returns the persisted eval verbatim.
func TestClassifier_PersistOnce_ReusesCachedEval(t *testing.T) {
	inf := &countingInference{response: lowProfileResp}
	meta := newMemMeta()
	c := kbapp.NewSddTlaClassifier(kbapp.SddTlaClassifierPorts{Inference: inf, Meta: meta})
	card := stubCard()

	first, err := c.Classify(context.Background(), card, meta)
	if err != nil {
		t.Fatalf("first Classify: %v", err)
	}
	second, err := c.Classify(context.Background(), card, meta)
	if err != nil {
		t.Fatalf("second Classify: %v", err)
	}

	if inf.calls != 1 {
		t.Errorf("LLM calls = %d, want 1 (second run must reuse cache)", inf.calls)
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("verdict differs between runs:\n first=%+v\nsecond=%+v", first, second)
	}
	if first.ContentHash == "" {
		t.Error("ContentHash empty, want it stamped for persist-once reuse")
	}
}

// TestClassifier_ContentChanged_Reclassifies: changing the card content
// invalidates the cache and forces a fresh LLM classification.
func TestClassifier_ContentChanged_Reclassifies(t *testing.T) {
	inf := &countingInference{response: lowProfileResp}
	meta := newMemMeta()
	c := kbapp.NewSddTlaClassifier(kbapp.SddTlaClassifierPorts{Inference: inf, Meta: meta})

	card := stubCard()
	if _, err := c.Classify(context.Background(), card, meta); err != nil {
		t.Fatalf("Classify A: %v", err)
	}
	card.Description = "does something completely different now"
	if _, err := c.Classify(context.Background(), card, meta); err != nil {
		t.Fatalf("Classify B: %v", err)
	}

	if inf.calls != 2 {
		t.Errorf("LLM calls = %d, want 2 (content changed must reclassify)", inf.calls)
	}
}

// TestClassifier_Determinism_TruthTable: a fixed card content always yields the
// same verdict (idempotency by content-hash), the core property CD-770 enforces.
func TestClassifier_Determinism_TruthTable(t *testing.T) {
	cases := []struct {
		name     string
		response string
		wantReq  bool
	}{
		{"low_profile_no_tla", lowProfileResp, false},
		{"high_dimension_forces_tla", `{
			"requires_sdd_tla": false,
			"reason": "looks simple",
			"risk_factors": [],
			"complexity_profile": {
				"concurrency": "high", "state_machine": "none", "distribution": "none",
				"security": "none", "data_integrity": "none", "algorithmic": "none"
			}
		}`, true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			inf := &countingInference{response: tc.response}
			meta := newMemMeta()
			c := kbapp.NewSddTlaClassifier(kbapp.SddTlaClassifierPorts{Inference: inf, Meta: meta})
			card := stubCard()

			runs := make([]kanban.SddTlaEval, 3)
			for i := range runs {
				ev, err := c.Classify(context.Background(), card, meta)
				if err != nil {
					t.Fatalf("run %d: %v", i, err)
				}
				runs[i] = ev
			}
			for i := 1; i < len(runs); i++ {
				if !reflect.DeepEqual(runs[i], runs[0]) {
					t.Errorf("run %d differs from run 0:\n %+v\n %+v", i, runs[i], runs[0])
				}
			}
			if runs[0].Requires != tc.wantReq {
				t.Errorf("Requires = %v, want %v", runs[0].Requires, tc.wantReq)
			}
		})
	}
}
