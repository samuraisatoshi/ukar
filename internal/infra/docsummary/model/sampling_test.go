package model_test

import (
	"context"
	"testing"

	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
)

// The sampling of the request (top_p and top_k) reaches the inference port as set values.
func TestGenerate_ForwardsTheSampling(t *testing.T) {
	f := &fakeInference{answer: "the summary"}
	req, err := ds.NewModelRequest(localName, "be brief", "summarize this", 256, 1.0, 7)
	if err != nil {
		t.Fatal(err)
	}
	req, err = req.WithSampling(0.95, 64)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newModel(t, f, false).Generate(context.Background(), req); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	got := f.last(t)
	if got.TopP == nil || *got.TopP != 0.95 || got.TopK == nil || *got.TopK != 64 {
		t.Fatalf("top_p = %v and top_k = %v, want 0.95 and 64", got.TopP, got.TopK)
	}
	if got.Temperature == nil || *got.Temperature != 1.0 || got.Seed == nil || *got.Seed != 7 {
		t.Fatalf("temperature = %v and seed = %v, want 1 and 7 as before", got.Temperature, got.Seed)
	}
}

// A request with no sampling sends none, so the backend keeps its own choice.
func TestGenerate_SendsNoSamplingWhenTheRequestHasNone(t *testing.T) {
	f := &fakeInference{answer: "the summary"}
	if _, err := newModel(t, f, false).Generate(context.Background(), mustRequest(t, localName)); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if got := f.last(t); got.TopP != nil || got.TopK != nil {
		t.Fatalf("top_p = %v and top_k = %v, want both unset", got.TopP, got.TopK)
	}
}
