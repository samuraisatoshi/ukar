package raghttp

import (
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

func chunkResult(text string, meta map[string]string, score float32) domrag.Result {
	return domrag.Result{Chunk: domrag.Chunk{Text: text, Metadata: meta}, Score: score}
}

func TestCanonicalToolNames_PrefersRelatedTools(t *testing.T) {
	meta := map[string]string{
		"related_tools": `["cardtask_move","cardtask_create"]`,
		"tool_name":     "errors-cardtask",
	}
	got := canonicalToolNames(meta)
	want := []string{"cardtask_move", "cardtask_create"}
	if len(got) != len(want) {
		t.Fatalf("canonicalToolNames = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("canonicalToolNames[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestCanonicalToolNames_FallsBackToToolName(t *testing.T) {
	meta := map[string]string{"tool_name": "antagonist-gate"}
	got := canonicalToolNames(meta)
	if len(got) != 1 || got[0] != "antagonist-gate" {
		t.Errorf("canonicalToolNames = %v, want [antagonist-gate]", got)
	}
}

func TestCanonicalToolNames_MalformedRelatedTools_FallsBack(t *testing.T) {
	meta := map[string]string{"related_tools": "not json", "tool_name": "fallback-name"}
	got := canonicalToolNames(meta)
	if len(got) != 1 || got[0] != "fallback-name" {
		t.Errorf("canonicalToolNames = %v, want [fallback-name] on malformed related_tools", got)
	}
}

func TestFirstSentence_SkipsPreambleAndHeading(t *testing.T) {
	text := "antagonist gate cardtask move digest preamble\n\n## diagnose-antagonist-gate\n\nPara entender por que uma cardtask foi bloqueada, busque o trace. Mais detalhe aqui."
	got := firstSentence(text)
	if got != "Para entender por que uma cardtask foi bloqueada, busque o trace." {
		t.Errorf("firstSentence = %q", got)
	}
}

func TestFirstSentence_NoHeading_UsesWholeText(t *testing.T) {
	got := firstSentence("Frase unica sem heading.")
	if got != "Frase unica sem heading." {
		t.Errorf("firstSentence = %q", got)
	}
}

func TestDedupeTools_DedupesAcrossChunksOfSameTool(t *testing.T) {
	results := []domrag.Result{
		chunkResult("x\n\n## overview\n\nResumo overview.", map[string]string{"tool_name": "antagonist-gate"}, 0.9),
		chunkResult("x\n\n## overview-errors\n\nResumo errors.", map[string]string{"tool_name": "antagonist-gate"}, 0.8),
		chunkResult("x\n\n## skillforge-candidate-list\n\nOutro resumo.", map[string]string{"related_tools": `["skillforge.candidate-list"]`}, 0.7),
	}
	got := dedupeTools(results, "name", 10)
	if len(got) != 2 {
		t.Fatalf("dedupeTools = %+v, want 2 unique tools (antagonist-gate deduped across 2 chunks)", got)
	}
	if got[0].Name != "antagonist-gate" {
		t.Errorf("dedupeTools[0] = %+v, want highest-score antagonist-gate first", got[0])
	}
	if got[0].Description != "" {
		t.Errorf("dedupeTools with detail=name must not include a description; got %+v", got[0])
	}
}

func TestDedupeTools_NameDescription_IncludesDescription(t *testing.T) {
	results := []domrag.Result{
		chunkResult("x\n\n## overview\n\nUma frase descritiva. Mais texto.", map[string]string{"tool_name": "antagonist-gate"}, 0.9),
	}
	got := dedupeTools(results, "name_description", 10)
	if len(got) != 1 || got[0].Description != "Uma frase descritiva." {
		t.Fatalf("dedupeTools = %+v, want description = 'Uma frase descritiva.'", got)
	}
}

func TestDedupeTools_RespectsLimit(t *testing.T) {
	results := []domrag.Result{
		chunkResult("a", map[string]string{"tool_name": "tool-a"}, 0.9),
		chunkResult("b", map[string]string{"tool_name": "tool-b"}, 0.8),
		chunkResult("c", map[string]string{"tool_name": "tool-c"}, 0.7),
	}
	got := dedupeTools(results, "name", 2)
	if len(got) != 2 {
		t.Fatalf("dedupeTools with limit=2 returned %d entries, want 2", len(got))
	}
}
