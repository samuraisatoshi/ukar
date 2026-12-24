package raghttp

import (
	"testing"

	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

func resultWithChunkType(chunkType string, score float32) domrag.Result {
	var meta map[string]string
	if chunkType != "" {
		meta = map[string]string{"chunk_type": chunkType}
	}
	return domrag.Result{Chunk: domrag.Chunk{Metadata: meta}, Score: score}
}

func TestSynthesizeOracleResults_BucketsByChunkType(t *testing.T) {
	overview := resultWithChunkType("overview", 0.9)
	parameters := resultWithChunkType("parameters", 0.8)
	example := resultWithChunkType("example", 0.7)
	errorsChunk := resultWithChunkType("errors", 0.6)
	antipatterns := resultWithChunkType("antipatterns", 0.5)

	s := synthesizeOracleResults([]domrag.Result{overview, parameters, example, errorsChunk, antipatterns})

	if len(s.OQueEParaQueServe) != 1 || s.OQueEParaQueServe[0].Score != 0.9 {
		t.Errorf("OQueEParaQueServe = %+v, want [overview]", s.OQueEParaQueServe)
	}
	if len(s.ComoUsar) != 2 || s.ComoUsar[0].Score != 0.8 || s.ComoUsar[1].Score != 0.7 {
		t.Errorf("ComoUsar = %+v, want [parameters, example] in that order", s.ComoUsar)
	}
	if len(s.BoasPraticas) != 2 || s.BoasPraticas[0].Score != 0.6 || s.BoasPraticas[1].Score != 0.5 {
		t.Errorf("BoasPraticas = %+v, want [errors, antipatterns] in that order", s.BoasPraticas)
	}
	if len(s.Outros) != 0 {
		t.Errorf("Outros = %+v, want empty", s.Outros)
	}
}

func TestSynthesizeOracleResults_UnknownOrMissingChunkTypeFallsToOutros(t *testing.T) {
	missing := resultWithChunkType("", 0.9)
	unknown := resultWithChunkType("some-future-type", 0.8)

	s := synthesizeOracleResults([]domrag.Result{missing, unknown})

	if len(s.Outros) != 2 || s.Outros[0].Score != 0.9 || s.Outros[1].Score != 0.8 {
		t.Errorf("Outros = %+v, want [missing, unknown] in that order, nothing silently dropped", s.Outros)
	}
	if len(s.OQueEParaQueServe) != 0 || len(s.ComoUsar) != 0 || len(s.BoasPraticas) != 0 {
		t.Errorf("expected no hits in typed buckets, got %+v", s)
	}
}

func TestSynthesizeOracleResults_PreservesScoreDescendingOrderWithinBucket(t *testing.T) {
	// SearchOracle already ranks by score descending; grouping must not re-sort.
	first := resultWithChunkType("parameters", 0.95)
	second := resultWithChunkType("example", 0.42)

	s := synthesizeOracleResults([]domrag.Result{first, second})

	if len(s.ComoUsar) != 2 {
		t.Fatalf("ComoUsar = %+v, want 2 entries", s.ComoUsar)
	}
	if s.ComoUsar[0].Score != 0.95 || s.ComoUsar[1].Score != 0.42 {
		t.Errorf("ComoUsar order = [%v, %v], want [0.95, 0.42] — grouping must preserve input order", s.ComoUsar[0].Score, s.ComoUsar[1].Score)
	}
}

func TestSynthesizeOracleResults_EmptyInput(t *testing.T) {
	s := synthesizeOracleResults(nil)
	if len(s.OQueEParaQueServe) != 0 || len(s.ComoUsar) != 0 || len(s.BoasPraticas) != 0 || len(s.Outros) != 0 {
		t.Errorf("expected all-empty synthesis for nil input, got %+v", s)
	}
}
