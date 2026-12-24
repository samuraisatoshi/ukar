package oraclemiss

import "testing"

func TestCosineSimilarity(t *testing.T) {
	cases := []struct {
		name string
		a, b []float32
		want float64
	}{
		{"identical", []float32{1, 0}, []float32{1, 0}, 1},
		{"orthogonal", []float32{1, 0}, []float32{0, 1}, 0},
		{"opposite", []float32{1, 0}, []float32{-1, 0}, -1},
		{"length mismatch", []float32{1, 0}, []float32{1, 0, 0}, 0},
		{"empty", nil, nil, 0},
		{"zero vector", []float32{0, 0}, []float32{1, 1}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := cosineSimilarity(tc.a, tc.b)
			if got != tc.want {
				t.Errorf("cosineSimilarity(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestGreedyCluster_GroupsSimilarSeparatesDissimilar(t *testing.T) {
	items := []clusterItem{
		{query: "como acompanhar reindex do vault", count: 3, scoreSum: 0.9, vector: []float32{1, 0, 0}},
		{query: "como ver status do reindex do vault", count: 2, scoreSum: 0.6, vector: []float32{0.99, 0.01, 0}},
		{query: "como criar um epic no kanban", count: 5, scoreSum: 1.0, vector: []float32{0, 1, 0}},
	}

	clusters := greedyCluster(items, 0.9)
	if len(clusters) != 2 {
		t.Fatalf("len(clusters) = %d, want 2 (got %+v)", len(clusters), clusters)
	}

	// Sorted by Count descending: the kanban cluster (5) beats the merged
	// vault-reindex cluster (3+2=5)? Tie is fine either order since both are 5 —
	// assert by content instead of position.
	var vaultCluster, kanbanCluster *MissCluster
	for i := range clusters {
		if clusters[i].RepresentativeQuery == "como acompanhar reindex do vault" {
			vaultCluster = &clusters[i]
		}
		if clusters[i].RepresentativeQuery == "como criar um epic no kanban" {
			kanbanCluster = &clusters[i]
		}
	}
	if vaultCluster == nil || kanbanCluster == nil {
		t.Fatalf("expected clusters not found: %+v", clusters)
	}
	if vaultCluster.Count != 5 || len(vaultCluster.Queries) != 2 {
		t.Errorf("vaultCluster = %+v, want Count=5 len(Queries)=2", vaultCluster)
	}
	if got, want := vaultCluster.AvgBestScore, (0.9+0.6)/5; got != want {
		t.Errorf("vaultCluster.AvgBestScore = %v, want %v", got, want)
	}
	if kanbanCluster.Count != 5 || len(kanbanCluster.Queries) != 1 {
		t.Errorf("kanbanCluster = %+v, want Count=5 len(Queries)=1", kanbanCluster)
	}
}

func TestGreedyCluster_SortedByCountDescending(t *testing.T) {
	items := []clusterItem{
		{query: "a", count: 1, vector: []float32{1, 0}},
		{query: "b", count: 9, vector: []float32{0, 1}},
		{query: "c", count: 4, vector: []float32{-1, 0}},
	}
	clusters := greedyCluster(items, 0.9)
	if len(clusters) != 3 {
		t.Fatalf("len(clusters) = %d, want 3", len(clusters))
	}
	for i := 1; i < len(clusters); i++ {
		if clusters[i-1].Count < clusters[i].Count {
			t.Errorf("clusters not sorted descending: %+v", clusters)
		}
	}
}

func TestGreedyCluster_Empty(t *testing.T) {
	if clusters := greedyCluster(nil, 0.9); len(clusters) != 0 {
		t.Errorf("greedyCluster(nil) = %+v, want empty", clusters)
	}
}
