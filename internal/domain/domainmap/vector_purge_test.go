package domainmap

import "testing"

func TestEntityVectorID_IsPrefixPlusName(t *testing.T) {
	if got := EntityVectorIDPrefix("ws"); got != "emb:ws:" {
		t.Errorf("prefix = %q, want emb:ws:", got)
	}
	if got := EntityVectorID("ws", "pkg.Fn"); got != "emb:ws:pkg.Fn" {
		t.Errorf("id = %q, want emb:ws:pkg.Fn", got)
	}
}

func TestVectorPurgeReport_TotalSumsBothPopulations(t *testing.T) {
	r := VectorPurgeReport{EntityVectors: 3, CorpusVectors: 4}
	if r.Total() != 7 {
		t.Errorf("total = %d, want 7", r.Total())
	}
}
