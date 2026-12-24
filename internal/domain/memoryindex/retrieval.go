package memoryindex

import (
	"context"
	"fmt"
	"math"
)

// EntrySource gives the entries of the topic files.
type EntrySource interface {
	Entries(ctx context.Context) ([]Entry, error)
}

// IndexReader gives the index file as it is now. A missing file is a snapshot with Exists false, and not an error.
type IndexReader interface {
	Index(ctx context.Context) (Snapshot, error)
}

// Embedder turns texts into vectors. It gives one vector for each text, in the same order.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float64, error)
}

// Receipt proves a replacement of the index: the backup and the checksums.
type Receipt struct {
	BackupPath   string
	BackupSHA256 string
	NewSHA256    string
	Bytes        int
}

// IndexSink replaces the index and keeps a backup of the old one.
// It refuses with ErrConflict when the index on disk is not the version that the caller planned on.
type IndexSink interface {
	Replace(ctx context.Context, text, expectedSHA256 string) (Receipt, error)
}

// Cosine is the cosine similarity of two vectors. It is 0 for vectors of different length or with a zero norm.
func Cosine(a, b []float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, x, y float64
	for i := range a {
		dot += a[i] * b[i]
		x += a[i] * a[i]
		y += b[i] * b[i]
	}
	if x == 0 || y == 0 {
		return 0
	}
	return dot / math.Sqrt(x*y)
}

// Top3Hits counts the queries whose own line is among the 3 best lines. Query i belongs to line i.
// A line that ties with the own line does not push it down.
func Top3Hits(queries, lines [][]float64) (int, error) {
	if len(queries) != len(lines) || len(lines) == 0 {
		return 0, fmt.Errorf("%w: %d queries and %d lines: want the same number, and at least one", ErrInvalid, len(queries), len(lines))
	}
	hits := 0
	for i, q := range queries {
		own := Cosine(q, lines[i])
		better := 0
		for j, l := range lines {
			if j != i && Cosine(q, l) > own {
				better++
			}
		}
		if better < 3 {
			hits++
		}
	}
	return hits, nil
}

// Top3Rate is the share of queries whose own line is among the 3 best lines.
func Top3Rate(queries, lines [][]float64) (float64, error) {
	hits, err := Top3Hits(queries, lines)
	if err != nil {
		return 0, err
	}
	return float64(hits) / float64(len(queries)), nil
}
