package oraclemiss

import (
	"math"
	"sort"
)

// MissCluster groups miss queries judged similar enough to represent the
// same underlying documentation gap. scoreSum is accumulation-only state,
// deliberately unexported so it never leaks into the JSON response.
type MissCluster struct {
	RepresentativeQuery string   `json:"representative_query"`
	Queries             []string `json:"queries"`
	Count               int      `json:"count"`
	AvgBestScore        float64  `json:"avg_best_score"`

	scoreSum float64
}

// clusterItem is one distinct miss query pending assignment to a cluster,
// carrying its embedding and how many raw miss rows collapsed into it.
type clusterItem struct {
	query    string
	count    int
	scoreSum float64
	vector   []float32
}

// cosineSimilarity returns the cosine similarity between a and b, or 0 when
// the vectors differ in length or either has zero norm (guards div-by-zero
// on a query the embedder returned as all-zeros).
func cosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

// greedyCluster groups items whose embedding is at least similarityThreshold
// cosine-similar to an existing cluster's representative (first-seen)
// member. Single-pass, no centroid recomputation, no iterative refinement —
// deliberately simple per the card's "sem clustering pesado" ask. Clusters
// are returned sorted by total frequency (Count) descending.
func greedyCluster(items []clusterItem, similarityThreshold float64) []MissCluster {
	var clusters []MissCluster
	var reps [][]float32

	for _, it := range items {
		assigned := -1
		for i, rep := range reps {
			if cosineSimilarity(it.vector, rep) >= similarityThreshold {
				assigned = i
				break
			}
		}
		if assigned == -1 {
			clusters = append(clusters, MissCluster{
				RepresentativeQuery: it.query,
				Queries:             []string{it.query},
				Count:               it.count,
				scoreSum:            it.scoreSum,
			})
			reps = append(reps, it.vector)
			continue
		}
		c := &clusters[assigned]
		c.Queries = append(c.Queries, it.query)
		c.Count += it.count
		c.scoreSum += it.scoreSum
	}

	for i := range clusters {
		if clusters[i].Count > 0 {
			clusters[i].AvgBestScore = clusters[i].scoreSum / float64(clusters[i].Count)
		}
	}
	sort.SliceStable(clusters, func(i, j int) bool { return clusters[i].Count > clusters[j].Count })
	return clusters
}
