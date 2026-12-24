package vaultdedup

import (
	"context"
	"fmt"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

const (
	// DefaultSectionContainmentThreshold is the token-containment ratio (per
	// normalized section) above which two chunks are considered structurally
	// confirmed duplicates absent a shared card_id/doc_class. 0.85 was chosen
	// so a lightly-edited copy (renamed heading, one changed sentence) still
	// confirms, while two independently-written sections of similar length
	// and structure do not (see the sibling-cards fixture in engine_test.go).
	DefaultSectionContainmentThreshold = 0.85

	// nearDuplicateContainment escalates a merge suggestion to drop: at this
	// containment the two sections are effectively the same text.
	nearDuplicateContainment = 0.98

	// defaultCandidateK is the number of nearest chunks requested per seed,
	// before the doc_class post-filter narrows the pool.
	defaultCandidateK = 5

	// minCandidatePoolSize floors the ANN pool size (k*10) the same way
	// widenPoolForFilter does in internal/infra/httpapi/rag/metadata.go, so a
	// small k still leaves headroom for the doc_class post-filter.
	minCandidatePoolSize = 50

	// minEmbeddingScoreForJudgment is the floor below which a pool match that
	// fails structural confirmation is dropped as noise instead of surfaced
	// with NeedsJudgment=true.
	minEmbeddingScoreForJudgment = 0.75

	// minMatchingSectionRatio is the fraction of a pair's EVALUATED
	// non-trivial section matches (see minSubstantiveContentTokens) that
	// must individually clear containmentThreshold before content overlap
	// confirms whole-document duplication. A single high-containment
	// section is NOT sufficient on its own — two documents of the same
	// doc_class can legitimately share one boilerplate/template section (a
	// common footer, a shared intro sentence) while the rest of their
	// content is entirely distinct; requiring a majority prevents that one
	// outlier from promoting the whole pair to drop/merge (root cause of a
	// false-positive drop reported in production — see
	// TestEngine_SingleHighContainmentSectionAmongManyLowOnes_NotConfirmed).
	//
	// The denominator is minNonTrivialSectionCount, NOT the raw number of
	// section pairs the ANN search happened to surface (CT-DEDUPFIX-3): two
	// unrelated cards' scope docs sharing one trivial boilerplate section
	// (e.g. an empty "## Scope" heading) would otherwise show "2 of 2
	// matched sections" = 100% ratio purely because only 2 total candidates
	// were ever compared — see
	// TestEngine_TrivialHeadingOnlySections_DoNotConfirmDrop.
	minMatchingSectionRatio = 0.5

	// minAbsoluteConfirmedSections is the floor on nonTrivialHighContainmentCount
	// (CT-DEDUPFIX-3): even when minMatchingSectionRatio is arithmetically
	// satisfied, at least this many independent non-trivial section matches
	// must confirm containment before content overlap alone confirms a
	// mechanical drop/merge. This scopes ONLY the content-ratio
	// confirmation path — sameCardAndClass (a metadata-based signal, not a
	// content-evidence count) is unaffected and can still confirm a pair
	// from a single matched section, same as before.
	minAbsoluteConfirmedSections = 2
)

// Engine detects candidate duplicate documents in an indexed vault corpus.
type Engine struct {
	searcher             VaultSearcher
	containmentThreshold float64
	candidateK           int
}

// NewEngine constructs an Engine. containmentThreshold <= 0 falls back to
// DefaultSectionContainmentThreshold (0.85).
func NewEngine(searcher VaultSearcher, containmentThreshold float64) *Engine {
	if containmentThreshold <= 0 {
		containmentThreshold = DefaultSectionContainmentThreshold
	}
	return &Engine{searcher: searcher, containmentThreshold: containmentThreshold, candidateK: defaultCandidateK}
}

// pairKey canonically identifies an unordered document pair so the same pair
// found from either side (seed A -> candidate B, or later seed B -> candidate
// A) accumulates into one entry.
type pairKey string

func makePairKey(a, b string) pairKey {
	if a > b {
		a, b = b, a
	}
	return pairKey(a + "||" + b)
}

type pairAccumulator struct {
	docA, docB       string
	sourceA, sourceB string // vault-relative file paths, when known (chunk.Metadata["source"])
	sameCardAndClass bool
	sections         []SectionMatch
	bestContainment  float64
	bestScore        float32
	// bestSeedText/bestCandText hold the chunk texts of the highest-scoring
	// matched section — the excerpt shown to the LLM-judgment stage when the
	// pair ends up needs_judgment=true (see Engine.decide).
	bestSeedText, bestCandText string
	// nonTrivialHighContainmentCount counts matched section pairs where
	// NEITHER side is trivial (isTrivialSection) AND containment clears
	// containmentThreshold — the evidence unit minMatchingSectionRatio and
	// minAbsoluteConfirmedSections gate on (CT-DEDUPFIX-3).
	nonTrivialHighContainmentCount int
}

// docKey identifies the physical document a chunk belongs to: DocID,
// falling back to its vault source path, then its own chunk ID, so that
// multiple chunks/sections of the SAME file collapse into one candidate side
// of a pair. It deliberately does NOT use card_id/doc_class — two different
// files that happen to share a card_id (e.g. an accidentally re-indexed
// scope-doc under a new path) must still be compared as a genuine candidate
// pair, not treated as a self-match. card_id/doc_class equality is evaluated
// separately, as a structural confirmation signal (see Engine.decide).
func docKey(c domrag.Chunk) string {
	if c.DocID != "" {
		return "doc:" + c.DocID
	}
	if src := c.Metadata["source"]; src != "" {
		return "src:" + src
	}
	return "chunk:" + c.ID
}

// Propose scans seeds (chunks already indexed in the vault namespace of
// workspaceID) for near-duplicate candidates and returns one DedupProposal
// per confirmed or needs-judgment document pair.
//
// Candidate generation: each seed's own text is used as an ANN query against
// the same vault namespace/workspace it was indexed into — never a manual
// O(n^2) walk over the full embedding set. The pool is widened past k
// (mirrors widenPoolForFilter in internal/infra/httpapi/rag/metadata.go),
// then filtered to the seed's own doc_class, and grouped into physical
// documents via docKey so multiple sections of one file collapse into a
// single pair.
//
// Structural confirmation (the antithesis this card mandates): embedding
// similarity alone NEVER promotes a pair to a decided proposal. A pair is
// confirmed only when (a) at least one evaluated section pair shares card_id
// AND doc_class, or (b) a MAJORITY (>= minMatchingSectionRatio) of the
// pair's evaluated section matches individually clear
// e.containmentThreshold — a single high-containment outlier is not enough
// (see minMatchingSectionRatio's doc comment: a shared boilerplate/template
// section between two otherwise-distinct documents must not promote the
// whole pair). Pairs that only cleared the ANN pool are returned with
// NeedsJudgment=true instead of a decided action — deciding those is the
// LLM-judgment stage of a later cardtask, never this engine.
func (e *Engine) Propose(ctx context.Context, workspaceID string, seeds []domrag.Chunk) ([]DedupProposal, error) {
	acc := make(map[pairKey]*pairAccumulator)
	var order []pairKey // preserves first-seen order for deterministic output

	pool := e.candidateK * 10
	if pool < minCandidatePoolSize {
		pool = minCandidatePoolSize
	}

	// nonTrivialSectionCount is a document-wide total (over the FULL seed
	// corpus, not just what a given pair's ANN matches happened to surface)
	// of how many non-trivial sections each physical document has — the
	// minMatchingSectionRatio denominator (CT-DEDUPFIX-3). A pre-pass over
	// all seeds, independent of the ANN matching loop below.
	nonTrivialSectionCount := make(map[string]int)
	for _, s := range seeds {
		if s.Text == "" {
			continue
		}
		if !isTrivialSection(s.Text) {
			nonTrivialSectionCount[docKey(s)]++
		}
	}

	for _, seed := range seeds {
		if seed.Text == "" {
			continue
		}
		seedKey := docKey(seed)
		seedDocClass := seed.Metadata["doc_class"]
		seedCardID := seed.Metadata["card_id"]

		matches, err := e.searcher.SearchVault(ctx, workspaceID, seed.Text, pool)
		if err != nil {
			return nil, fmt.Errorf("vaultdedup: search candidates for seed %q: %w", seed.ID, err)
		}

		for _, m := range matches {
			cand := m.Chunk
			if cand.ID == seed.ID {
				continue // identical chunk, not a candidate
			}
			candKey := docKey(cand)
			if candKey == seedKey {
				continue // same physical document (DocID/source), not a candidate pair
			}
			candDocClass := cand.Metadata["doc_class"]
			if seedDocClass != "" && candDocClass != seedDocClass {
				continue // doc_class filter (AT1): only compare like with like
			}

			key := makePairKey(seedKey, candKey)
			a, ok := acc[key]
			if !ok {
				a = &pairAccumulator{
					docA:    seedKey,
					docB:    candKey,
					sourceA: seed.Metadata["source"],
					sourceB: cand.Metadata["source"],
				}
				acc[key] = a
				order = append(order, key)
			}
			// OR-accumulated across every matched section pair for this doc
			// pair, not just the first one seen — a card_id/doc_class match
			// on ANY evaluated section is enough, and fixing this at
			// creation-time only would silently miss it if the first
			// section pairing happened not to carry it.
			if seedCardID != "" && seedCardID == cand.Metadata["card_id"] && seedDocClass == candDocClass {
				a.sameCardAndClass = true
			}

			cont := containment(seed.Text, cand.Text)
			a.sections = append(a.sections, SectionMatch{
				SeedChunkID:      seed.ID,
				CandidateChunkID: cand.ID,
				Containment:      cont,
			})
			if cont > a.bestContainment {
				a.bestContainment = cont
			}
			if cont >= e.containmentThreshold && !isTrivialSection(seed.Text) && !isTrivialSection(cand.Text) {
				a.nonTrivialHighContainmentCount++
			}
			if m.Score > a.bestScore {
				a.bestScore = m.Score
				a.bestSeedText = seed.Text
				a.bestCandText = cand.Text
			}
		}
	}

	proposals := make([]DedupProposal, 0, len(order))
	for _, key := range order {
		a := acc[key]
		denom := nonTrivialSectionCount[a.docA]
		if other := nonTrivialSectionCount[a.docB]; other < denom {
			denom = other
		}
		if p, ok := e.decide(a, denom); ok {
			proposals = append(proposals, p)
		}
	}
	return proposals, nil
}

// decide applies the structural-confirmation gate to one accumulated pair.
// denom is the smaller side's total non-trivial section count
// (nonTrivialSectionCount[a.docA] vs [a.docB], computed once in Propose) —
// the minMatchingSectionRatio denominator (CT-DEDUPFIX-3), NOT the number of
// section pairs the ANN search happened to surface for this pair.
// ok=false means the pair is pure embedding noise (below
// minEmbeddingScoreForJudgment with no structural signal) and is dropped
// entirely — it is not returned even as a needs-judgment entry.
func (e *Engine) decide(a *pairAccumulator, denom int) (DedupProposal, bool) {
	// Content confirmation requires (a) at least minAbsoluteConfirmedSections
	// independent non-trivial section matches to clear containmentThreshold,
	// AND (b) that count to be a MAJORITY (>= minMatchingSectionRatio) of
	// the smaller document's total non-trivial sections. A lone
	// high-containment section — or two heading-only boilerplate sections
	// shared by unrelated documents — must never promote the whole pair on
	// its own (see minMatchingSectionRatio/minAbsoluteConfirmedSections doc
	// comments and TestEngine_TrivialHeadingOnlySections_DoNotConfirmDrop).
	contentConfirmed := denom > 0 &&
		a.nonTrivialHighContainmentCount >= minAbsoluteConfirmedSections &&
		float64(a.nonTrivialHighContainmentCount)/float64(denom) >= minMatchingSectionRatio
	confirmed := a.sameCardAndClass || contentConfirmed
	if !confirmed {
		if a.bestScore < minEmbeddingScoreForJudgment {
			return DedupProposal{}, false
		}
		return DedupProposal{
			DocA:               a.docA,
			DocB:               a.docB,
			SourceA:            a.sourceA,
			SourceB:            a.sourceB,
			ScoreEmbedding:     a.bestScore,
			SecoesCoincidentes: a.sections,
			Rationale: fmt.Sprintf(
				"candidato de embedding (score %.2f) sem confirmação estrutural (card_id/doc_class ou containment >= %.2f) — requer julgamento",
				a.bestScore, e.containmentThreshold),
			NeedsJudgment:    true,
			SeedExcerpt:      truncateExcerpt(a.bestSeedText),
			CandidateExcerpt: truncateExcerpt(a.bestCandText),
		}, true
	}

	p := DedupProposal{
		DocA:               a.docA,
		DocB:               a.docB,
		SourceA:            a.sourceA,
		SourceB:            a.sourceB,
		ScoreEmbedding:     a.bestScore,
		SecoesCoincidentes: a.sections,
	}
	switch {
	case a.bestContainment >= nearDuplicateContainment:
		p.SinalEstrutural = "content_overlap"
		p.AcaoSugerida = ActionDrop
		p.Rationale = fmt.Sprintf("seções quase idênticas (containment %.2f) — provável duplicata literal", a.bestContainment)
	case a.bestContainment >= e.containmentThreshold:
		p.SinalEstrutural = "content_overlap"
		p.AcaoSugerida = ActionMerge
		p.Rationale = fmt.Sprintf("sobreposição de conteúdo (containment %.2f >= limiar %.2f) — candidato a fusão", a.bestContainment, e.containmentThreshold)
	default: // sameCardAndClass only — content does not substantially overlap
		p.SinalEstrutural = "same_card_and_doc_class"
		p.AcaoSugerida = ActionKeep
		p.Rationale = "mesmo card_id e doc_class, mas conteúdo não coincide o suficiente — manter como seções distintas"
	}
	return p, true
}
