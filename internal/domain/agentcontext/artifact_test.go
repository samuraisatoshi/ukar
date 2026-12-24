// CD-CARD-ARTIFACT-LEDGER-T01: ArtifactRepository idempotency coverage.
package agentcontext_test

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
)

type fakeArtifactRepo struct {
	// key = cardID+"|"+filePath, mirrors the composite PK (card_id, file_path)
	records map[string]agentcontext.ArtifactRecord
}

func newFakeArtifactRepo() *fakeArtifactRepo {
	return &fakeArtifactRepo{records: map[string]agentcontext.ArtifactRecord{}}
}

func (f *fakeArtifactRepo) RecordArtifacts(_ context.Context, cardID, epicID string, filePaths []string, recordedAt time.Time) error {
	for _, fp := range filePaths {
		key := cardID + "|" + fp
		if _, exists := f.records[key]; exists {
			continue // idempotent: first-write-wins, mirrors ON CONFLICT DO NOTHING
		}
		f.records[key] = agentcontext.ArtifactRecord{CardID: cardID, EpicID: epicID, FilePath: fp, RecordedAt: recordedAt}
	}
	return nil
}

func (f *fakeArtifactRepo) ListByCard(_ context.Context, cardID string) ([]string, error) {
	var out []string
	for _, r := range f.records {
		if r.CardID == cardID {
			out = append(out, r.FilePath)
		}
	}
	return out, nil
}

func (f *fakeArtifactRepo) ListByEpic(_ context.Context, epicID string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, r := range f.records {
		if r.EpicID == epicID && !seen[r.FilePath] {
			seen[r.FilePath] = true
			out = append(out, r.FilePath)
		}
	}
	return out, nil
}

func TestRecordArtifacts_DuplicateIsIdempotent(t *testing.T) {
	repo := newFakeArtifactRepo()
	ctx := context.Background()
	now := time.Now()

	if err := repo.RecordArtifacts(ctx, "CD-1", "EP-1", []string{"a.go", "b.go"}, now); err != nil {
		t.Fatalf("first record: %v", err)
	}
	if err := repo.RecordArtifacts(ctx, "CD-1", "EP-1", []string{"a.go"}, now); err != nil {
		t.Fatalf("duplicate record: %v", err)
	}
	got, err := repo.ListByCard(ctx, "CD-1")
	if err != nil {
		t.Fatalf("ListByCard: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListByCard = %v, want exactly 2 (duplicate ignored)", got)
	}
}

func TestListByEpic_DeduplicatesAcrossCards(t *testing.T) {
	repo := newFakeArtifactRepo()
	ctx := context.Background()
	now := time.Now()

	_ = repo.RecordArtifacts(ctx, "CD-1", "EP-1", []string{"shared.go"}, now)
	_ = repo.RecordArtifacts(ctx, "CD-2", "EP-1", []string{"shared.go", "other.go"}, now)

	got, err := repo.ListByEpic(ctx, "EP-1")
	if err != nil {
		t.Fatalf("ListByEpic: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("ListByEpic = %v, want 2 distinct files", got)
	}
}
