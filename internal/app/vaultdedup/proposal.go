package vaultdedup

// Action is the suggested disposition for a confirmed duplicate candidate.
// The engine only ever suggests — a human or the LLM-judgment stage of a
// later cardtask makes the final call.
type Action string

const (
	ActionKeep  Action = "keep"
	ActionMerge Action = "merge"
	ActionDrop  Action = "drop"
)

// SectionMatch pairs one seed chunk with one candidate chunk that matched it
// during ANN candidate generation, along with the normalized-text token
// containment score computed between the two (see containment in text.go).
type SectionMatch struct {
	SeedChunkID      string  `json:"seed_chunk_id"`
	CandidateChunkID string  `json:"candidate_chunk_id"`
	Containment      float64 `json:"containment"`
}

// DedupProposal is one candidate duplicate document pair surfaced by
// Engine.Propose. DocA/DocB identify the two physical documents — the
// chunk's DocID, falling back to its source path or chunk ID (see docKey in
// engine.go). DocA is always the seed-side document, DocB the candidate-side
// document found via vector search. SourceA/SourceB carry the vault-relative
// file path (chunk.Metadata["source"], stamped by the vault indexer — see
// scripts/vault-index/main.go's buildDocument) when available: the
// vault.dedup-apply handler (CT-DEDUP-2) resolves these to locate the real
// files, since DocA/DocB alone are not guaranteed to be paths (docKey falls
// back to an opaque chunk ID when neither DocID nor source is set).
//
// When NeedsJudgment is true, SinalEstrutural/AcaoSugerida are left at their
// zero value and SeedExcerpt/CandidateExcerpt carry a truncated text snippet
// from each side (the highest-scoring matched section) as LLM-judgment
// input: the pair cleared the embedding-candidate pool but failed structural
// confirmation, so this engine deliberately does not decide it — that is the
// LLM-judgment stage's job (CT-DEDUP-2's Judge). Decided proposals leave
// these two fields empty to keep the mechanical output lean.
type DedupProposal struct {
	DocA               string         `json:"doc_a"`
	DocB               string         `json:"doc_b"`
	SourceA            string         `json:"source_a,omitempty"`
	SourceB            string         `json:"source_b,omitempty"`
	SinalEstrutural    string         `json:"sinal_estrutural,omitempty"`
	ScoreEmbedding     float32        `json:"score_embedding"`
	SecoesCoincidentes []SectionMatch `json:"secoes_coincidentes"`
	AcaoSugerida       Action         `json:"acao_sugerida,omitempty"`
	Rationale          string         `json:"rationale"`
	NeedsJudgment      bool           `json:"needs_judgment"`
	SeedExcerpt        string         `json:"seed_excerpt,omitempty"`
	CandidateExcerpt   string         `json:"candidate_excerpt,omitempty"`
}
