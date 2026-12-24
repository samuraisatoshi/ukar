package oracle_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/oracle"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
)

// fakeReindexStore is a minimal in-memory OracleReindexStore for reindex tests.
type fakeReindexStore struct {
	indexed map[string]time.Time
	deleted []string
}

func (f *fakeReindexStore) ListOracleGuides(ctx context.Context) (map[string]time.Time, error) {
	return f.indexed, nil
}

func (f *fakeReindexStore) DeleteOracleBySourceGuide(ctx context.Context, sourceGuides ...string) (int, error) {
	f.deleted = append(f.deleted, sourceGuides...)
	return len(sourceGuides), nil
}

// fakeIndexer is a minimal in-memory OracleDocIndexer for reindex tests.
type fakeIndexer struct {
	docs []domrag.Document
}

func (f *fakeIndexer) IndexOracle(ctx context.Context, docs ...domrag.Document) error {
	f.docs = append(f.docs, docs...)
	return nil
}

const validReindexGuide = `title: Valid Guide
domain: governance
search_phrases:
  - alpha phrase
  - beta phrase
  - gamma phrase

## valid-guide

Body.
`

const brokenReindexGuide = `## broken-guide

Body without any frontmatter at all.
`

// TestReindexService_SkippedGuidesSurfaceInResultAndLog is the CT-ORACONF-1
// regression for the silent-skip defect: a guide that fails the schema audit
// must show up in ReindexResult.ViolationsSkipped AND trigger a WARN log —
// never disappear without a trace.
func TestReindexService_SkippedGuidesSurfaceInResultAndLog(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "valid.md", validReindexGuide)
	writeGuide(t, dir, "broken.md", brokenReindexGuide)

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(prevLogger)

	store := &fakeReindexStore{indexed: map[string]time.Time{}}
	indexer := &fakeIndexer{}
	svc := oracle.NewReindexService(dir, store, indexer)

	res, err := svc.Reindex(context.Background())
	if err != nil {
		t.Fatalf("Reindex: %v", err)
	}

	if len(res.ViolationsSkipped) != 1 || res.ViolationsSkipped[0].File != "broken.md" {
		t.Fatalf("expected broken.md to be reported as skipped, got %+v", res.ViolationsSkipped)
	}
	if res.IndexedFiles != 1 {
		t.Errorf("expected 1 indexed file (valid.md only), got %d", res.IndexedFiles)
	}

	logged := logBuf.String()
	if !strings.Contains(logged, "level=WARN") {
		t.Errorf("expected a WARN log line when violations_skipped > 0, got: %s", logged)
	}
	if !strings.Contains(logged, "broken.md") {
		t.Errorf("expected WARN log to name the skipped guide, got: %s", logged)
	}
}

// TestReindexService_NoSkips_NoWarnLog asserts the WARN is conditional: a
// clean run must stay silent, so the new log line doesn't turn into noise on
// every reindex.
func TestReindexService_NoSkips_NoWarnLog(t *testing.T) {
	dir := t.TempDir()
	writeGuide(t, dir, "valid.md", validReindexGuide)

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(prevLogger)

	store := &fakeReindexStore{indexed: map[string]time.Time{}}
	indexer := &fakeIndexer{}
	svc := oracle.NewReindexService(dir, store, indexer)

	res, err := svc.Reindex(context.Background())
	if err != nil {
		t.Fatalf("Reindex: %v", err)
	}
	if len(res.ViolationsSkipped) != 0 {
		t.Fatalf("expected no skips, got %+v", res.ViolationsSkipped)
	}
	if logBuf.Len() != 0 {
		t.Errorf("expected no WARN log when nothing was skipped, got: %s", logBuf.String())
	}
}
