package vaultdedup

import (
	"context"
	"errors"
	"fmt"
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// fakeSearcher is the VaultSearcher test double: it returns canned matches
// keyed by the exact query text (== the seed chunk's Text), and records the
// k requested for the last call so pool-sizing can be asserted.
type fakeSearcher struct {
	byQuery map[string][]domrag.Result
	err     error
	lastK   int
}

func (f *fakeSearcher) SearchVault(_ context.Context, _ string, query string, k int) ([]domrag.Result, error) {
	f.lastK = k
	if f.err != nil {
		return nil, f.err
	}
	return f.byQuery[query], nil
}

const workspaceID = "UKAR"

func TestNewEngine_NonPositiveThreshold_FallsBackToDefault(t *testing.T) {
	e := NewEngine(&fakeSearcher{}, 0)
	if e.containmentThreshold != DefaultSectionContainmentThreshold {
		t.Fatalf("containmentThreshold = %v, want default %v", e.containmentThreshold, DefaultSectionContainmentThreshold)
	}
	e2 := NewEngine(&fakeSearcher{}, -0.5)
	if e2.containmentThreshold != DefaultSectionContainmentThreshold {
		t.Fatalf("negative threshold not defaulted: got %v", e2.containmentThreshold)
	}
}

func TestEngine_RequestsWidenedPool(t *testing.T) {
	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{}}
	e := NewEngine(fs, 0.85)
	seed := domrag.Chunk{ID: "a#0", DocID: "docA", Text: "algum texto", Metadata: map[string]string{}}
	if _, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed}); err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if fs.lastK != minCandidatePoolSize {
		t.Fatalf("pool size = %d, want %d (defaultCandidateK*10 floored to minCandidatePoolSize)", fs.lastK, minCandidatePoolSize)
	}
}

func TestEngine_SameCardAndClass_NearIdenticalContent_ProposesDrop(t *testing.T) {
	seedText := "Objetivo do card CD-100: consolidar o fluxo de dedup do vault."
	candText := "objetivo do card cd-100:   consolidar o fluxo de dedup do vault.\n"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-100", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: candText,
		Metadata: map[string]string{"card_id": "CD-100", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: cand, Score: 0.95}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	p := got[0]
	if p.DocA != "doc:docA" || p.DocB != "doc:docB" {
		t.Fatalf("doc_a/doc_b = %q/%q, want doc:docA/doc:docB", p.DocA, p.DocB)
	}
	if p.AcaoSugerida != ActionDrop {
		t.Fatalf("acao_sugerida = %q, want %q", p.AcaoSugerida, ActionDrop)
	}
	if p.NeedsJudgment {
		t.Fatalf("needs_judgment = true, want false (structurally confirmed)")
	}
	if p.SinalEstrutural == "" || p.Rationale == "" {
		t.Fatalf("sinal_estrutural/rationale must be populated, got %+v", p)
	}
}

func TestEngine_SameCardAndClass_LowContainment_ProposesKeep(t *testing.T) {
	seedText := "criterios de aceite do card setecentos sobre login"
	candText := "notas de reuniao sobre arquitetura tecnica do backend"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-700", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: candText,
		Metadata: map[string]string{"card_id": "CD-700", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: cand, Score: 0.6}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	if got[0].AcaoSugerida != ActionKeep {
		t.Fatalf("acao_sugerida = %q, want %q (same card/class but content does not overlap)", got[0].AcaoSugerida, ActionKeep)
	}
	if got[0].NeedsJudgment {
		t.Fatalf("needs_judgment = true, want false")
	}
}

func TestEngine_DifferentCards_ContentOverlapAboveThreshold_ProposesMerge(t *testing.T) {
	// Two non-trivial (>= minSubstantiveContentTokens each) matched
	// sections, both containment in [threshold, nearDuplicate) — meets both
	// the ratio and the absolute-minimum-2 requirement (CT-DEDUPFIX-3).
	seed0Text := "um dois tres quatro cinco seis sete oito nove dez onze doze treze quatorze quinze dezesseis"
	cand0Text := "um dois tres quatro cinco seis sete oito nove dez onze doze treze quatorze quinze dezessete"
	seed1Text := "alfa beta gama delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi"
	cand1Text := "alfa beta gama delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron rho"

	seed0 := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seed0Text,
		Metadata: map[string]string{"card_id": "CD-200", "doc_class": "scope-doc"}}
	seed1 := domrag.Chunk{ID: "docA#1", DocID: "docA", Text: seed1Text,
		Metadata: map[string]string{"card_id": "CD-200", "doc_class": "scope-doc"}}
	cand0 := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: cand0Text,
		Metadata: map[string]string{"card_id": "CD-300", "doc_class": "scope-doc"}}
	cand1 := domrag.Chunk{ID: "docB#1", DocID: "docB", Text: cand1Text,
		Metadata: map[string]string{"card_id": "CD-300", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seed0Text: {{Chunk: cand0, Score: 0.88}},
		seed1Text: {{Chunk: cand1, Score: 0.88}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed0, seed1, cand0, cand1})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	if got[0].AcaoSugerida != ActionMerge {
		t.Fatalf("acao_sugerida = %q, want %q", got[0].AcaoSugerida, ActionMerge)
	}
}

// TestEngine_SiblingCardsSameEpic_SimilarStructureDistinctContent_NotProposed
// is the dedicated fixture the card mandates (AT3): two scope docs of
// different sibling cards under the same epic, similar heading structure,
// but genuinely distinct content, must NOT be proposed at all — neither as a
// decided proposal nor as needs_judgment. This is the antithesis the whole
// package exists to guard against: embedding similarity (here deliberately
// below the noise floor, as real distinct content would score) never turns
// two sibling docs into a dedup candidate on its own.
func TestEngine_SiblingCardsSameEpic_SimilarStructureDistinctContent_NotProposed(t *testing.T) {
	seedText := "objetivo entregar funcionalidade de login para o card quatrocentos e um"
	candText := "objetivo entregar funcionalidade de pagamento para o card quatrocentos e dois"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-401", "epic_id": "EP-050", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: candText,
		Metadata: map[string]string{"card_id": "CD-402", "epic_id": "EP-050", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		// score kept below minEmbeddingScoreForJudgment: distinct content
		// between sibling cards does not clear the ANN candidate floor.
		seedText: {{Chunk: cand, Score: 0.5}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("sibling-card pair must not be proposed, got %+v", got)
	}
}

func TestEngine_HighEmbeddingScoreNoStructuralConfirmation_NeedsJudgment(t *testing.T) {
	seedText := "conteudo totalmente distinto do lado do seed sem sobreposicao"
	candText := "outro conteudo qualquer sem nenhuma relacao aparente com o anterior"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-500", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: candText,
		Metadata: map[string]string{"card_id": "CD-600", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: cand, Score: 0.9}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	p := got[0]
	if !p.NeedsJudgment {
		t.Fatalf("needs_judgment = false, want true (high score, no structural confirmation)")
	}
	if p.AcaoSugerida != "" {
		t.Fatalf("acao_sugerida = %q, want empty — this engine must not decide needs-judgment pairs", p.AcaoSugerida)
	}
	if p.SinalEstrutural != "" {
		t.Fatalf("sinal_estrutural = %q, want empty — no structural signal was confirmed", p.SinalEstrutural)
	}
	if p.ScoreEmbedding != 0.9 {
		t.Fatalf("score_embedding = %v, want 0.9", p.ScoreEmbedding)
	}
}

func TestEngine_SameDocID_SelfMatchExcluded(t *testing.T) {
	seedText := "secao zero do documento A"
	// Another chunk of the SAME physical document (same DocID, different
	// chunk ID) returned by the ANN search — must never become a pair with
	// itself, however high the score.
	sameDocChunk := domrag.Chunk{ID: "docA#1", DocID: "docA", Text: "secao um do documento A",
		Metadata: map[string]string{"card_id": "CD-800", "doc_class": "scope-doc"}}

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-800", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: sameDocChunk, Score: 0.99}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("same-DocID match must be excluded entirely, got %+v", got)
	}
}

func TestEngine_DocClassMismatch_CandidateExcludedFromPool(t *testing.T) {
	seedText := "texto identico para forcar containment alto"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-900", "doc_class": "scope-doc"}}
	// Same card_id, IDENTICAL text, but a different doc_class (e.g. the
	// card's architecture note, not its scope-doc) — must be filtered out of
	// the candidate pool before any structural check runs.
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-900", "doc_class": "architecture"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: cand, Score: 0.99}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("doc_class mismatch must exclude the candidate, got %+v", got)
	}
}

func TestEngine_MultipleSeedsSameDocPair_AggregatesSectionMatches(t *testing.T) {
	seed0Text := "secao zero do card mil e um"
	seed1Text := "secao um do card mil e um"
	cand0 := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: "secao zero espelhada do card mil e um",
		Metadata: map[string]string{"card_id": "CD-1001", "doc_class": "scope-doc"}}
	cand1 := domrag.Chunk{ID: "docB#1", DocID: "docB", Text: "secao um espelhada do card mil e um",
		Metadata: map[string]string{"card_id": "CD-1001", "doc_class": "scope-doc"}}

	seed0 := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seed0Text,
		Metadata: map[string]string{"card_id": "CD-1001", "doc_class": "scope-doc"}}
	seed1 := domrag.Chunk{ID: "docA#1", DocID: "docA", Text: seed1Text,
		Metadata: map[string]string{"card_id": "CD-1001", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seed0Text: {{Chunk: cand0, Score: 0.9}},
		seed1Text: {{Chunk: cand1, Score: 0.9}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed0, seed1})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1 (both seeds belong to the same doc pair): %+v", len(got), got)
	}
	if len(got[0].SecoesCoincidentes) != 2 {
		t.Fatalf("len(secoes_coincidentes) = %d, want 2", len(got[0].SecoesCoincidentes))
	}
}

func TestEngine_SearchError_Propagated(t *testing.T) {
	boom := errors.New("boom")
	fs := &fakeSearcher{err: boom}
	e := NewEngine(fs, 0.85)
	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: "algo", Metadata: map[string]string{}}

	_, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err == nil || !errors.Is(err, boom) {
		t.Fatalf("Propose() error = %v, want wrapped %v", err, boom)
	}
}

func TestEngine_EmptySeedText_Skipped(t *testing.T) {
	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{}}
	e := NewEngine(fs, 0.85)
	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: "", Metadata: map[string]string{}}

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("empty-text seed must be skipped without querying, got %+v", got)
	}
	if fs.lastK != 0 {
		t.Fatalf("searcher must not be called for an empty-text seed, lastK = %d", fs.lastK)
	}
}

// TestEngine_SingleHighContainmentSectionAmongManyLowOnes_NotConfirmed
// reproduces the production bug reported for
// 01-Architecture/01-Kanban-Domain.md <-> 02-Context-Domain.md (job
// bf0dad79-1b20-4000-908f-77f48e99f856, CT-DEDUP-2 reopened): two distinct
// architecture docs (no card_id — architecture docs aren't card-scoped)
// whose sections mostly do NOT overlap (six matched sections at containment
// well below the 0.85 threshold, mirroring the reported
// 0.45/0.38/0.56/0.32/0.16/0.09) happen to ALSO share exactly one
// boilerplate/template section (e.g. a common "Ver também" footer, plausible
// across many docs of the same doc_class) that IS near-identical. The old
// single-max rule (a.bestContainment >= threshold, full stop) let that one
// outlier section promote the ENTIRE document pair to a decided drop; a
// genuine whole-document duplication signal requires a MAJORITY of the
// evaluated section pairs to agree, not one fluke.
func TestEngine_SingleHighContainmentSectionAmongManyLowOnes_NotConfirmed(t *testing.T) {
	seedDocID := "01-Architecture/01-Kanban-Domain.md"
	candDocID := "01-Architecture/02-Context-Domain.md"
	meta := map[string]string{"doc_class": "architecture"} // no card_id on either side

	lowPairs := []struct{ seedText, candText string }{
		{"agregados de dominio para o board kanban colunas e cartoes", "workflow especifico de estados do cartao no board"},
		{"politicas de wip limit por coluna do board", "eventos de dominio quando um cartao muda de coluna"},
		{"invariantes do agregado card sobre posicao na coluna", "servico de aplicacao que orquestra o board"},
		{"repositorio de cards por workspace isolado", "value object que representa o status do card"},
		{"entidade board com colunas ordenadas", "bounded context kanban isolado de outros contextos"},
		{"comando de mover card entre colunas", "consulta somente leitura do board para a ui"},
	}

	byQuery := map[string][]domrag.Result{}
	var seeds []domrag.Chunk
	for i, p := range lowPairs {
		seed := domrag.Chunk{ID: fmt.Sprintf("%s#%d", seedDocID, i), DocID: seedDocID, Text: p.seedText, Metadata: meta}
		cand := domrag.Chunk{ID: fmt.Sprintf("%s#%d", candDocID, i), DocID: candDocID, Text: p.candText, Metadata: meta}
		seeds = append(seeds, seed)
		byQuery[p.seedText] = []domrag.Result{{Chunk: cand, Score: 0.8}}
	}

	// The one shared boilerplate/template section — byte-identical after
	// normalization, containment == 1.0.
	boilerplate := "ver tambem: os demais documentos de arquitetura deste vault para contexto adicional."
	boilerSeed := domrag.Chunk{ID: seedDocID + "#boiler", DocID: seedDocID, Text: boilerplate, Metadata: meta}
	boilerCand := domrag.Chunk{ID: candDocID + "#boiler", DocID: candDocID, Text: boilerplate, Metadata: meta}
	seeds = append(seeds, boilerSeed)
	byQuery[boilerplate] = []domrag.Result{{Chunk: boilerCand, Score: 0.95}}

	e := NewEngine(&fakeSearcher{byQuery: byQuery}, 0.85)
	got, err := e.Propose(context.Background(), workspaceID, seeds)
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	p := got[0]

	// Fixture invariant: exactly one of seven evaluated section pairs must
	// clear the 0.85 threshold — if this isn't true the test below isn't
	// actually exercising the "one outlier" scenario.
	highCount := 0
	for _, s := range p.SecoesCoincidentes {
		if s.Containment >= 0.85 {
			highCount++
		}
	}
	if highCount != 1 || len(p.SecoesCoincidentes) != 7 {
		t.Fatalf("fixture invariant broken: want exactly 1 of 7 sections >= 0.85, got %d of %d: %+v",
			highCount, len(p.SecoesCoincidentes), p.SecoesCoincidentes)
	}

	if p.AcaoSugerida == ActionDrop || p.AcaoSugerida == ActionMerge {
		t.Fatalf("acao_sugerida = %q, want neither drop nor merge — a single boilerplate section "+
			"must not confirm whole-document duplication when the other 6 evaluated sections don't corroborate it "+
			"(bug reproduction for job bf0dad79-1b20-4000-908f-77f48e99f856)", p.AcaoSugerida)
	}
}

// TestEngine_TrivialHeadingOnlySections_DoNotConfirmDrop reproduces the
// production false-positive reported for
// 11-Scope-Docs/CD-2129-pipeline-finalizer-go.md <->
// 12-Scope-Docs/CD-172-kanban-intelligence.md (job a63dab6a, CT-DEDUPFIX-3):
// two UNRELATED cards' scope docs each have an empty "## Scope" section
// (heading with no body) — a boilerplate pattern repeated across thousands
// of scope docs in this vault. The old code counted BOTH matched section
// pairs (both trivial, containment=1.0 since the text is byte-identical)
// as "2/2 seções >= 0.85" and confirmed a drop. A heading-only section must
// never count as duplicate-detection evidence, regardless of the ratio.
func TestEngine_TrivialHeadingOnlySections_DoNotConfirmDrop(t *testing.T) {
	seedDocID := "11-Scope-Docs/CD-2129-pipeline-finalizer-go.md"
	candDocID := "12-Scope-Docs/CD-172-kanban-intelligence.md"
	trivialText := "## Scope"

	seed1 := domrag.Chunk{ID: seedDocID + "#3", DocID: seedDocID, Text: trivialText,
		Metadata: map[string]string{"card_id": "CD-2129", "doc_class": "scope-doc"}}
	seed2 := domrag.Chunk{ID: seedDocID + "#7", DocID: seedDocID, Text: trivialText,
		Metadata: map[string]string{"card_id": "CD-2129", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: candDocID + "#s1#0", DocID: candDocID, Text: trivialText,
		Metadata: map[string]string{"card_id": "CD-172", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		trivialText: {{Chunk: cand, Score: 0.9}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed1, seed2, cand})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	p := got[0]

	// Fixture invariant: exactly 2 matched section pairs, both at
	// containment 1.0 (byte-identical trivial text) — this must be the
	// "2/2 seções >= 0.85" scenario from the production report, not an
	// accident of the fixture.
	if len(p.SecoesCoincidentes) != 2 {
		t.Fatalf("fixture invariant broken: want 2 matched sections, got %d: %+v", len(p.SecoesCoincidentes), p.SecoesCoincidentes)
	}
	for _, s := range p.SecoesCoincidentes {
		if s.Containment < 0.85 {
			t.Fatalf("fixture invariant broken: want every section >= 0.85 containment, got %+v", s)
		}
	}

	if p.AcaoSugerida == ActionDrop || p.AcaoSugerida == ActionMerge {
		t.Fatalf("acao_sugerida = %q, want neither drop nor merge — a heading-only section "+
			"(\"## Scope\" with no body) must never confirm whole-document duplication between "+
			"unrelated cards (bug reproduction for job a63dab6a)", p.AcaoSugerida)
	}
}

// TestEngine_SingleNonTrivialSectionMatch_BelowAbsoluteMinimum_NotConfirmed
// covers CT-DEDUPFIX-3's second mechanical requirement: even one genuine
// (non-trivial, high-containment) matched section is not enough on its own
// to confirm a mechanical drop/merge between unrelated cards — at least
// minAbsoluteConfirmedSections (2) are required, independent of what the
// ratio alone would suggest.
func TestEngine_SingleNonTrivialSectionMatch_BelowAbsoluteMinimum_NotConfirmed(t *testing.T) {
	seedText := "esta secao tem bastante conteudo substantivo sobre um assunto especifico do card original"
	candText := "esta secao tem bastante conteudo substantivo sobre um assunto especifico do card copiado"

	seed := domrag.Chunk{ID: "docA#0", DocID: "docA", Text: seedText,
		Metadata: map[string]string{"card_id": "CD-400", "doc_class": "scope-doc"}}
	cand := domrag.Chunk{ID: "docB#0", DocID: "docB", Text: candText,
		Metadata: map[string]string{"card_id": "CD-500", "doc_class": "scope-doc"}}

	fs := &fakeSearcher{byQuery: map[string][]domrag.Result{
		seedText: {{Chunk: cand, Score: 0.9}},
	}}
	e := NewEngine(fs, 0.85)

	got, err := e.Propose(context.Background(), workspaceID, []domrag.Chunk{seed, cand})
	if err != nil {
		t.Fatalf("Propose() error = %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len(proposals) = %d, want 1: %+v", len(got), got)
	}
	if got[0].AcaoSugerida == ActionDrop || got[0].AcaoSugerida == ActionMerge {
		t.Fatalf("acao_sugerida = %q, want neither drop nor merge — a single confirmed section "+
			"is below the absolute minimum of %d, even though it is non-trivial and high-containment",
			got[0].AcaoSugerida, minAbsoluteConfirmedSections)
	}
	if !got[0].NeedsJudgment {
		t.Fatalf("needs_judgment = false, want true (one good match still deserves LLM review, just not a mechanical decision)")
	}
}
