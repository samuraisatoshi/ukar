package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/vector"
)

// CD-087: dimension validation happens at the boundary BEFORE any DB access,
// so a wrong-width vector (e.g. a misconfigured embedding model) fails fast with
// a clear error instead of an opaque pgx "expected 768 dimensions". These run
// without a container (nil pool is never reached).

func TestVectorStore_Upsert_DimMismatch(t *testing.T) {
	s := NewVectorStore(nil)
	err := s.Upsert(context.Background(), vector.Embedding{
		ID:     "x",
		Vector: make([]float32, 512), // wrong width
	})
	if !errors.Is(err, vector.ErrDimensionMismatch) {
		t.Fatalf("Upsert wrong-dim: want ErrDimensionMismatch, got %v", err)
	}
}

func TestVectorStore_Search_DimMismatch(t *testing.T) {
	s := NewVectorStore(nil)
	_, err := s.Search(context.Background(), "ws", make([]float32, 512), 3)
	if !errors.Is(err, vector.ErrDimensionMismatch) {
		t.Fatalf("Search wrong-dim: want ErrDimensionMismatch, got %v", err)
	}
}

func TestVectorStore_Search_EmptyAndKBeforeDim(t *testing.T) {
	s := NewVectorStore(nil)
	// Empty query and k<=0 are checked before the dim check (order preserved).
	if _, err := s.Search(context.Background(), "ws", nil, 3); !errors.Is(err, vector.ErrEmptyQuery) {
		t.Errorf("empty query: want ErrEmptyQuery, got %v", err)
	}
	if _, err := s.Search(context.Background(), "ws", []float32{1}, 0); !errors.Is(err, vector.ErrInvalidK) {
		t.Errorf("k=0: want ErrInvalidK, got %v", err)
	}
}
