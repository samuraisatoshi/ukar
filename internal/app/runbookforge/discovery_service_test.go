package runbookforgeapp

import (
	"context"
	"testing"
)

type fakeIndex struct {
	lastQuery string
	lastK     int
	hits      []RunbookHit
}

func (f *fakeIndex) Search(_ context.Context, _, query string, k int) ([]RunbookHit, error) {
	f.lastQuery = query
	f.lastK = k
	return f.hits, nil
}

func TestDiscover_NormalizesAndReturnsHits(t *testing.T) {
	idx := &fakeIndex{hits: []RunbookHit{{RunbookID: "rb-1", Title: "port scan", Score: 0.91}}}
	svc := NewDiscoveryService(idx)

	hits, err := svc.Discover(context.Background(), "WS", "python3 - <<'EOF'\nHOST='10.0.0.1'\nscan(HOST)\nprobe(HOST)\nEOF", 3)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(hits) != 1 || hits[0].RunbookID != "rb-1" {
		t.Fatalf("expected the index's hit back, got %v", hits)
	}
	// The intended op is searched by its NORMALIZED skeleton, not raw — the host
	// must be collapsed so the query matches a runbook captured for another host.
	if idx.lastQuery == "" || contains(idx.lastQuery, "10.0.0.1") {
		t.Errorf("query must be the normalized skeleton (host collapsed), got %q", idx.lastQuery)
	}
	if idx.lastK != 3 {
		t.Errorf("k = %d, want 3", idx.lastK)
	}
}

func TestDiscover_DefaultK(t *testing.T) {
	idx := &fakeIndex{}
	svc := NewDiscoveryService(idx)
	if _, err := svc.Discover(context.Background(), "WS", "python3 -c 'a; b; c'", 0); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if idx.lastK != defaultDiscoverK {
		t.Errorf("k<=0 must fall back to %d, got %d", defaultDiscoverK, idx.lastK)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
