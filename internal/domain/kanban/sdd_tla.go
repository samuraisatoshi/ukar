package kanban

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// SddTlaMetaKey is the card metadata key where the classifier result is stored.
const SddTlaMetaKey = "sdd_tla_eval"

// ErrSddTlaClassification is returned when the LLM response cannot be parsed
// as a valid SddTlaEval.
var ErrSddTlaClassification = errors.New("sdd-tla: classifier returned unparseable response")

// DimensionLevel classifies the severity of a single risk dimension.
type DimensionLevel string

const (
	DimensionNone   DimensionLevel = "none"
	DimensionLow    DimensionLevel = "low"
	DimensionMedium DimensionLevel = "medium"
	DimensionHigh   DimensionLevel = "high"
)

// ComplexityProfile captures the risk profile of a card across 6 dimensions.
// Any dimension rated High triggers requires_sdd_tla=true deterministically,
// regardless of the LLM's binary output.
type ComplexityProfile struct {
	Concurrency   DimensionLevel `json:"concurrency"`
	StateMachine  DimensionLevel `json:"state_machine"`
	Distribution  DimensionLevel `json:"distribution"`
	Security      DimensionLevel `json:"security"`
	DataIntegrity DimensionLevel `json:"data_integrity"`
	Algorithmic   DimensionLevel `json:"algorithmic"`
}

// AnyHighDimension returns true when at least one dimension is rated High.
func (p ComplexityProfile) AnyHighDimension() bool {
	return p.Concurrency == DimensionHigh ||
		p.StateMachine == DimensionHigh ||
		p.Distribution == DimensionHigh ||
		p.Security == DimensionHigh ||
		p.DataIntegrity == DimensionHigh ||
		p.Algorithmic == DimensionHigh
}

// AnyMediumPlusDimension returns true when at least one dimension is rated
// Medium or High. It is the deterministic threshold for the "antithesis-
// reviewed" gate (CD-GROOMING-ANTITHESIS-GATE) — a lower bar than
// AnyHighDimension, since an adversarial second opinion is cheap enough to
// run more often than a full SDD+TLA+ spec.
func (p ComplexityProfile) AnyMediumPlusDimension() bool {
	return p.AnyHighDimension() ||
		p.Concurrency == DimensionMedium ||
		p.StateMachine == DimensionMedium ||
		p.Distribution == DimensionMedium ||
		p.Security == DimensionMedium ||
		p.DataIntegrity == DimensionMedium ||
		p.Algorithmic == DimensionMedium
}

// SddTlaEval is the result of the automatic SDD+TLA+/TLC classification for a
// card produced during grooming. It determines whether a formal specification
// must be produced and validated before the card may move to ready.
type SddTlaEval struct {
	// Requires is true when the card's problem domain mandates a formal
	// SDD + TLA+/TLC model-checked specification before implementation.
	Requires bool `json:"requires_sdd_tla"`
	// Reason is a one-sentence justification for the classification.
	Reason string `json:"reason"`
	// RiskFactors lists the risk categories detected in the card.
	RiskFactors []string `json:"risk_factors"`
	// ComplexityProfile is the structured dimensional breakdown that drives
	// the automatic threshold override (any High → requires_sdd_tla=true).
	ComplexityProfile ComplexityProfile `json:"complexity_profile"`
	// ContentHash is the SHA-256 of the card content (description + ordered
	// criteria) that produced this eval. It keys the persist-once reuse: a
	// re-run of grooming-validate skips the LLM when the stored hash matches the
	// current content. Empty for evals produced before CD-770 or from an
	// unparseable response (those are never reused). omitempty keeps it out of
	// the LLM-facing schema (CD-770).
	ContentHash string `json:"content_hash,omitempty"`
}

// CardContentHash returns a stable SHA-256 over the card fields that affect
// classification (description + ordered criteria descriptions). It keys the
// persist-once grooming profile so re-runs reuse the stored eval unless content
// changed (CD-770). A NUL separator prevents boundary-collision between fields.
func CardContentHash(card Card) string {
	h := sha256.New()
	h.Write([]byte(card.Description))
	for _, c := range card.Criteria {
		h.Write([]byte{0})
		h.Write([]byte(c.Description))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ParseSddTlaEval deserialises a SddTlaEval from its raw JSON metadata value.
// Returns ErrSddTlaClassification when the input is not valid JSON.
func ParseSddTlaEval(raw string) (SddTlaEval, error) {
	var e SddTlaEval
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		return SddTlaEval{}, ErrSddTlaClassification
	}
	return e, nil
}

// EncodeSddTlaEval serialises a SddTlaEval to the JSON string stored in card
// metadata. It is the inverse of ParseSddTlaEval.
func EncodeSddTlaEval(e SddTlaEval) (string, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
