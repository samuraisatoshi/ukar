// CD-CARD-ARTIFACT-LEDGER-T02: LedgerService.Record epic-resolution + list coverage.
package agentcontext

import (
	"context"
	"testing"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/agentcontext"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
)

type fakeArtifactRepo struct {
	records map[string]domain.ArtifactRecord
}

func newFakeArtifactRepoForService() *fakeArtifactRepo {
	return &fakeArtifactRepo{records: map[string]domain.ArtifactRecord{}}
}
func (f *fakeArtifactRepo) RecordArtifacts(_ context.Context, cardID, epicID string, filePaths []string, recordedAt time.Time) error {
	for _, fp := range filePaths {
		key := cardID + "|" + fp
		f.records[key] = domain.ArtifactRecord{CardID: cardID, EpicID: epicID, FilePath: fp, RecordedAt: recordedAt}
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
	var out []string
	for _, r := range f.records {
		if r.EpicID == epicID {
			out = append(out, r.FilePath)
		}
	}
	return out, nil
}

func TestLedgerRecord_ResolvesEpicIDLive(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	repo := newFakeArtifactRepoForService()
	svc := NewLedgerService(repo, cards, fixedClock{t: time.Now()})

	if err := svc.Record(context.Background(), "CD-1", []string{"a.go", "b.go"}); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if got := repo.records["CD-1|a.go"]; got.EpicID != "EP-1" {
		t.Fatalf("EpicID = %q, want EP-1 (resolved live from Card)", got.EpicID)
	}
}

func TestLedgerRecord_CardNotFound_Errors(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{}}
	repo := newFakeArtifactRepoForService()
	svc := NewLedgerService(repo, cards, fixedClock{t: time.Now()})

	if err := svc.Record(context.Background(), "CD-MISSING", []string{"a.go"}); err == nil {
		t.Fatal("want error for nonexistent card, got nil")
	}
}

func TestLedgerListByCard(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1"}}}
	repo := newFakeArtifactRepoForService()
	svc := NewLedgerService(repo, cards, fixedClock{t: time.Now()})
	_ = svc.Record(context.Background(), "CD-1", []string{"x.go"})

	got, err := svc.ListByCard(context.Background(), "CD-1")
	if err != nil {
		t.Fatalf("ListByCard: %v", err)
	}
	if len(got) != 1 || got[0] != "x.go" {
		t.Fatalf("ListByCard = %v, want [x.go]", got)
	}
}

func TestLedgerListByEpic(t *testing.T) {
	cards := &fakeCards{cards: map[string]kanban.Card{"CD-1": {ID: "CD-1", EpicID: "EP-1"}}}
	repo := newFakeArtifactRepoForService()
	svc := NewLedgerService(repo, cards, fixedClock{t: time.Now()})
	_ = svc.Record(context.Background(), "CD-1", []string{"y.go"})

	got, err := svc.ListByEpic(context.Background(), "EP-1")
	if err != nil {
		t.Fatalf("ListByEpic: %v", err)
	}
	if len(got) != 1 || got[0] != "y.go" {
		t.Fatalf("ListByEpic = %v, want [y.go]", got)
	}
}
