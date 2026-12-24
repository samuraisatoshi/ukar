package docsummary

import (
	"context"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// The guard builds a new request to mask the text. It must keep the sampling of the caller.
func TestGuardWrapModelKeepsTheSampling(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "local-m"}
	wrapped := f.guard.WrapModel(inner)
	req, err := ds.NewModelRequest("local-m", "sys", "prompt", 512, 1.0, 42)
	if err != nil {
		t.Fatal(err)
	}
	req, err = req.WithSampling(0.95, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrapped.Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := inner.got[0]; got.TopP() != 0.95 || got.TopK() != 64 {
		t.Errorf("top_p = %v and top_k = %d, want 0.95 and 64", got.TopP(), got.TopK())
	}
}

// A request with no sampling stays with no sampling.
func TestGuardWrapModelAddsNoSampling(t *testing.T) {
	f := guardNewFixture(t)
	inner := &guardModel{name: "local-m"}
	req, err := ds.NewModelRequest("local-m", "sys", "prompt", 512, 0.7, 42)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.guard.WrapModel(inner).Generate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if got := inner.got[0]; got.TopP() != 0 || got.TopK() != 0 {
		t.Errorf("top_p = %v and top_k = %d, want 0 and 0", got.TopP(), got.TopK())
	}
}
