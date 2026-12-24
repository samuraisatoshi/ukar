package oraclemiss

import (
	"context"
	"errors"
	"testing"
)

type fakeMissLister struct {
	misses []Miss
	err    error
}

func (f fakeMissLister) ListMisses(ctx context.Context) ([]Miss, error) { return f.misses, f.err }

type fakeBatchEmbedder struct {
	// vectors maps query text -> embedding, so the test fixture controls
	// clustering deterministically without a real model.
	vectors map[string][]float32
	err     error
}

func (f fakeBatchEmbedder) Embed(ctx context.Context, text string) ([]float32, error) {
	return f.vectors[text], f.err
}

func (f fakeBatchEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = f.vectors[t]
	}
	return out, nil
}

func (f fakeBatchEmbedder) Dimensions() int { return 2 }

func TestGapsReportService_AggregatesAndClusters(t *testing.T) {
	misses := []Miss{
		{Query: "como acompanhar reindex do vault", BestScore: 0.3},
		{Query: "como acompanhar reindex do vault", BestScore: 0.2},
		{Query: "status do reindex do vault", BestScore: 0.4},
		{Query: "como criar epic", BestScore: 0.1},
	}
	embedder := fakeBatchEmbedder{vectors: map[string][]float32{
		"como acompanhar reindex do vault": {1, 0},
		"status do reindex do vault":       {0.99, 0.01},
		"como criar epic":                  {0, 1},
	}}

	svc := NewGapsReportService(fakeMissLister{misses: misses}, embedder, 0.9)
	report, err := svc.Report(context.Background())
	if err != nil {
		t.Fatalf("Report() error = %v", err)
	}

	if report.TotalMisses != 4 {
		t.Errorf("TotalMisses = %d, want 4", report.TotalMisses)
	}
	if report.TotalClusters != 2 {
		t.Fatalf("TotalClusters = %d, want 2 (got %+v)", report.TotalClusters, report.Clusters)
	}

	// The vault-reindex cluster has 3 raw miss rows (2 + 1 collapsed queries),
	// beating the single-row epic cluster — must sort first.
	if report.Clusters[0].Count != 3 {
		t.Errorf("top cluster Count = %d, want 3 (%+v)", report.Clusters[0].Count, report.Clusters[0])
	}
}

func TestGapsReportService_EmptyMissesShortCircuits(t *testing.T) {
	svc := NewGapsReportService(fakeMissLister{}, fakeBatchEmbedder{}, 0.9)
	report, err := svc.Report(context.Background())
	if err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if report.TotalMisses != 0 || report.TotalClusters != 0 || report.Clusters == nil {
		t.Errorf("got %+v, want zeroed report with non-nil empty Clusters", report)
	}
}

func TestGapsReportService_ListErrorPropagates(t *testing.T) {
	svc := NewGapsReportService(fakeMissLister{err: errors.New("db down")}, fakeBatchEmbedder{}, 0.9)
	if _, err := svc.Report(context.Background()); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestGapsReportService_EmbedErrorPropagates(t *testing.T) {
	misses := []Miss{{Query: "q", BestScore: 0.1}}
	svc := NewGapsReportService(fakeMissLister{misses: misses}, fakeBatchEmbedder{err: errors.New("embed down")}, 0.9)
	if _, err := svc.Report(context.Background()); err == nil {
		t.Fatal("expected error, got nil")
	}
}
