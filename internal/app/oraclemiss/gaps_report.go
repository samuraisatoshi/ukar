package oraclemiss

import (
	"context"
	"fmt"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// DefaultClusterSimilarity is the cosine-similarity floor for grouping two
// distinct miss queries into the same gap cluster.
const DefaultClusterSimilarity = 0.85

// GapsReport is the JSON output of oracle.gaps-report.
type GapsReport struct {
	TotalMisses   int           `json:"total_misses"`
	TotalClusters int           `json:"total_clusters"`
	Clusters      []MissCluster `json:"clusters"`
}

// GapsReportService aggregates recorded oracle misses into similarity
// clusters — the priority queue of documentation gaps oracle guides should
// fill next.
type GapsReportService struct {
	misses     MissLister
	embedder   inference.Embedder
	similarity float64
}

// NewGapsReportService wires a GapsReportService. similarity <= 0 falls back
// to DefaultClusterSimilarity (0.85).
func NewGapsReportService(misses MissLister, embedder inference.Embedder, similarity float64) *GapsReportService {
	if similarity <= 0 {
		similarity = DefaultClusterSimilarity
	}
	return &GapsReportService{misses: misses, embedder: embedder, similarity: similarity}
}

// Report fetches every recorded miss, collapses identical query strings
// (tracking frequency and summed score), embeds each distinct query in one
// batch call, and greedily clusters them by cosine similarity.
func (s *GapsReportService) Report(ctx context.Context) (GapsReport, error) {
	misses, err := s.misses.ListMisses(ctx)
	if err != nil {
		return GapsReport{}, fmt.Errorf("oraclemiss: list misses: %w", err)
	}
	if len(misses) == 0 {
		return GapsReport{Clusters: []MissCluster{}}, nil
	}

	order := make([]string, 0, len(misses))
	agg := make(map[string]*clusterItem, len(misses))
	for _, m := range misses {
		it, ok := agg[m.Query]
		if !ok {
			it = &clusterItem{query: m.Query}
			agg[m.Query] = it
			order = append(order, m.Query)
		}
		it.count++
		it.scoreSum += m.BestScore
	}

	vectors, err := s.embedder.EmbedBatch(ctx, order)
	if err != nil {
		return GapsReport{}, fmt.Errorf("oraclemiss: embed miss queries: %w", err)
	}

	items := make([]clusterItem, len(order))
	for i, q := range order {
		it := *agg[q]
		it.vector = vectors[i]
		items[i] = it
	}

	clusters := greedyCluster(items, s.similarity)
	return GapsReport{
		TotalMisses:   len(misses),
		TotalClusters: len(clusters),
		Clusters:      clusters,
	}, nil
}
