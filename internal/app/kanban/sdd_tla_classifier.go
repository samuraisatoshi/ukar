package kbapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

// sddTlaSystem is the system prompt that constrains gpt-oss:20b to output a
// single JSON object classifying whether the card needs SDD+TLA+/TLC.
const sddTlaSystem = `You are a formal methods advisor. Classify a software card along 6 risk dimensions and determine whether it requires a formal specification (SDD + TLA+/TLC model checking) before implementation.

Output ONLY valid JSON with no markdown, no preamble, no trailing text:
{
  "requires_sdd_tla": <bool>,
  "reason": "<one sentence>",
  "risk_factors": ["<factor>", ...],
  "complexity_profile": {
    "concurrency": "<none|low|medium|high>",
    "state_machine": "<none|low|medium|high>",
    "distribution": "<none|low|medium|high>",
    "security": "<none|low|medium|high>",
    "data_integrity": "<none|low|medium|high>",
    "algorithmic": "<none|low|medium|high>"
  }
}

Dimension definitions:
- concurrency: shared mutable state, locks, goroutines, CAS, race conditions
- state_machine: FSM with non-trivial invariants, sagas, multi-step workflows
- distribution: consensus, replication, eventual consistency, network partitions
- security: auth/authz flows, cryptographic operations, PII, token management
- data_integrity: irreversible migrations, ACID constraints, schema invariants
- algorithmic: graph algorithms, ordering, reconciliation, mathematical correctness

Require SDD+TLA when ANY dimension is high OR multiple dimensions are medium.
Do NOT require SDD+TLA for: simple CRUD, UI changes, config updates, documentation, renaming.`

// SddTlaClassifierPorts groups the external dependencies of SddTlaClassifier.
type SddTlaClassifierPorts struct {
	// Inference must be wired with the reasoning model (gpt-oss:20b).
	Inference inference.LocalInference
	// Meta persists the evaluation result to the card's metadata JSONB.
	Meta kanban.CardMetadataWriter
}

// SddTlaClassifier evaluates whether a card requires a formal SDD+TLA+/TLC
// specification before it may advance to ready. The evaluation is performed by
// gpt-oss:20b via LocalInference and the result is saved to
// card.Metadata[kanban.SddTlaMetaKey] for governance auditability.
type SddTlaClassifier struct {
	ports SddTlaClassifierPorts
}

// NewSddTlaClassifier wires an SddTlaClassifier with its ports.
func NewSddTlaClassifier(ports SddTlaClassifierPorts) *SddTlaClassifier {
	return &SddTlaClassifier{ports: ports}
}

// Classify evaluates the card and returns a SddTlaEval. The result is
// persisted to card metadata via meta (the caller supplies the
// workspace-scoped writer) regardless of the classification outcome so that
// every grooming decision is auditable.
//
// Passing a non-nil meta overrides c.ports.Meta for this call only, which
// allows the HTTP handler to supply the per-request workspace meta (CD-722)
// while tests and other callers can supply their own writer. When meta is nil
// the classifier falls back to c.ports.Meta; if both are nil, persist is skipped.
//
// If the model response cannot be parsed, the classifier conservatively returns
// requires_sdd_tla=true to prevent under-specified cards from reaching ready.
func (c *SddTlaClassifier) Classify(ctx context.Context, card kanban.Card, meta kanban.CardMetadataWriter) (kanban.SddTlaEval, error) {
	// Resolve effective meta: caller-supplied takes precedence (per-request
	// workspace scoping, CD-722), fallback to construction-time ports.Meta.
	effectiveMeta := meta
	if effectiveMeta == nil {
		effectiveMeta = c.ports.Meta
	}

	// Persist-once: reuse the stored eval when the card content is unchanged.
	// This makes the classifier deterministic across re-runs — the same card
	// always yields the same verdict without re-invoking the LLM (CD-770).
	hash := kanban.CardContentHash(card)
	if effectiveMeta != nil {
		if cached, ok := loadCachedEval(ctx, effectiveMeta, card.ID, hash); ok {
			return cached, nil
		}
	}

	raw, err := c.ports.Inference.Complete(ctx, inference.CompletionRequest{
		System: sddTlaSystem,
		Prompt: buildClassifyPrompt(card),
		// 512 was too low for thinking models (gpt-oss:20b exhausts budget in
		// <thinking> and returns empty response). 5000 provides ample headroom
		// for deep reasoning (observed ~2400 thinking tokens) plus JSON output.
		// CD-652.
		MaxTokens: 5000,
		// Deterministic classification: temperature=0 + fixed seed so the first
		// (uncached) run, and any run after content changes, is reproducible
		// rather than varying between calls (CD-770). Backends that ignore these
		// (e.g. claude-cli) degrade to their default sampling.
		Temperature: ptrFloat64(0),
		Seed:        ptrInt(sddTlaSeed),
	})

	if err != nil {
		return kanban.SddTlaEval{}, fmt.Errorf("sdd-tla classify: inference: %w", err)
	}

	eval, parseErr := parseEvalResponse(raw)
	if parseErr != nil {
		eval = kanban.SddTlaEval{
			Requires:    true,
			Reason:      "classifier response unparseable — requiring SDD+TLA as safe default",
			RiskFactors: []string{"parse-error"},
		}
	}

	// Deterministic threshold override: any High dimension forces requires_sdd_tla=true
	// regardless of the LLM's binary output, preventing under-classification.
	if eval.ComplexityProfile.AnyHighDimension() && !eval.Requires {
		eval.Requires = true
		eval.Reason = "threshold override: high-risk dimension detected — " + eval.Reason
	}

	// Stamp the content hash only on a successfully-parsed eval so it becomes
	// reusable. Parse-error fallbacks keep an empty hash and are always
	// reclassified next run (a transient bad response must not get cached).
	if parseErr == nil {
		eval.ContentHash = hash
	}

	if effectiveMeta != nil {
		if perr := persistSddTlaEval(ctx, effectiveMeta, card.ID, eval); perr != nil {
			return eval, fmt.Errorf("sdd-tla classify: persist: %w", perr)
		}
	}
	return eval, nil
}

// sddTlaSeed is the fixed RNG seed sent to the classifier backend for
// reproducible output on uncached runs (CD-770).
const sddTlaSeed = 42

func ptrFloat64(v float64) *float64 { return &v }
func ptrInt(v int) *int             { return &v }

// loadCachedEval returns the persisted eval when its stored content hash matches
// the current card content, enabling persist-once reuse (CD-770). A read error,
// missing value, empty stored hash, or hash mismatch is treated as a cache miss
// so the caller reclassifies — the fallback recomputes the correct result rather
// than masking a failure.
func loadCachedEval(ctx context.Context, meta kanban.CardMetadataWriter, cardID, hash string) (kanban.SddTlaEval, bool) {
	stored, err := meta.GetMetadata(ctx, cardID, kanban.SddTlaMetaKey)
	if err != nil || strings.TrimSpace(stored) == "" {
		return kanban.SddTlaEval{}, false
	}
	eval, perr := kanban.ParseSddTlaEval(stored)
	if perr != nil || eval.ContentHash == "" || eval.ContentHash != hash {
		return kanban.SddTlaEval{}, false
	}
	return eval, true
}

// buildClassifyPrompt formats card fields into the user prompt.
func buildClassifyPrompt(card kanban.Card) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Title: %s\n", card.Title)
	fmt.Fprintf(&sb, "Description: %s\n", card.Description)
	sb.WriteString("Acceptance Criteria:\n")
	for i, ac := range card.Criteria {
		fmt.Fprintf(&sb, "  %d. %s\n", i+1, ac.Description)
	}
	return sb.String()
}

// parseEvalResponse strips optional markdown fences and unmarshals the JSON
// object from the model response.
func parseEvalResponse(raw string) (kanban.SddTlaEval, error) {
	s := strings.TrimSpace(raw)
	// Extract the JSON object even if the model added preamble or fences.
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return kanban.SddTlaEval{}, kanban.ErrSddTlaClassification
	}
	return kanban.ParseSddTlaEval(s[start : end+1])
}

// persistSddTlaEval serialises eval and writes it to card metadata.
func persistSddTlaEval(ctx context.Context, meta kanban.CardMetadataWriter, cardID string, eval kanban.SddTlaEval) error {
	encoded, err := kanban.EncodeSddTlaEval(eval)
	if err != nil {
		return err
	}
	return meta.SetMetadata(ctx, cardID, kanban.SddTlaMetaKey, encoded)
}
