package oracle_test

import (
	"context"
	"testing"
	"time"

	"github.com/samuraisatoshi/ukar/internal/app/oracle"
)

// fakeOracleIndex is a test double for OracleIndexReader.
type fakeOracleIndex struct {
	guides map[string]time.Time
	err    error
}

func (f *fakeOracleIndex) ListOracleGuides(_ context.Context) (map[string]time.Time, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.guides, nil
}

// farFuture is used as indexed_at when the file should not be considered stale.
// farPast is used when the file IS newer than the index (stale scenario).
var farFuture = time.Now().Add(365 * 24 * time.Hour)
var farPast = time.Now().Add(-365 * 24 * time.Hour)

func TestHealthService_AllHealthy(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)
	if _, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "my-tool", Domain: "tools"}); err != nil {
		t.Fatal(err)
	}

	idx := &fakeOracleIndex{guides: map[string]time.Time{"my-tool": farFuture}}
	hsvc := oracle.NewHealthService(dir, idx)
	report, err := hsvc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if !report.Healthy {
		t.Errorf("expected healthy=true, got issues: %+v", report.Issues)
	}
	if report.Coverage.TotalFiles != 1 {
		t.Errorf("expected total_files=1, got %d", report.Coverage.TotalFiles)
	}
	if report.Coverage.TotalDocs != 1 {
		t.Errorf("expected total_docs=1, got %d", report.Coverage.TotalDocs)
	}
}

func TestHealthService_MissingInRAG(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)
	if _, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "missing-tool", Domain: "tools"}); err != nil {
		t.Fatal(err)
	}

	idx := &fakeOracleIndex{guides: map[string]time.Time{}} // nothing indexed
	hsvc := oracle.NewHealthService(dir, idx)
	report, err := hsvc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if report.Healthy {
		t.Error("expected healthy=false when file not indexed")
	}
	found := false
	for _, iss := range report.Issues {
		if iss.Type == oracle.IssueMissing && iss.Path == "missing-tool.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected missing issue for missing-tool.md, got: %+v", report.Issues)
	}
}

func TestHealthService_OrphanInRAG(t *testing.T) {
	dir := t.TempDir() // empty — no files on disk

	idx := &fakeOracleIndex{guides: map[string]time.Time{"ghost-tool": farFuture}}
	hsvc := oracle.NewHealthService(dir, idx)
	report, err := hsvc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if report.Healthy {
		t.Error("expected healthy=false for orphan in RAG")
	}
	found := false
	for _, iss := range report.Issues {
		if iss.Type == oracle.IssueOrphan && iss.Path == "ghost-tool.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected orphan issue for ghost-tool.md, got: %+v", report.Issues)
	}
}

func TestHealthService_StaleFile(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)
	if _, err := svc.Scaffold(oracle.ScaffoldRequest{Name: "stale-tool", Domain: "tools"}); err != nil {
		t.Fatal(err)
	}

	// Indexed timestamp is far in the past — file is newer.
	idx := &fakeOracleIndex{guides: map[string]time.Time{"stale-tool": farPast}}
	hsvc := oracle.NewHealthService(dir, idx)
	report, err := hsvc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if report.Healthy {
		t.Error("expected healthy=false when file is stale")
	}
	found := false
	for _, iss := range report.Issues {
		if iss.Type == oracle.IssueStale && iss.Path == "stale-tool.md" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected stale issue for stale-tool.md, got: %+v", report.Issues)
	}
}

func TestHealthService_EmptyDirHealthy(t *testing.T) {
	dir := t.TempDir()
	idx := &fakeOracleIndex{guides: map[string]time.Time{}}
	hsvc := oracle.NewHealthService(dir, idx)
	report, err := hsvc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if !report.Healthy {
		t.Error("empty dir + empty index should be healthy")
	}
	if report.Coverage.TotalFiles != 0 {
		t.Errorf("expected total_files=0, got %d", report.Coverage.TotalFiles)
	}
}

func TestHealthService_CoverageByDomain(t *testing.T) {
	dir := t.TempDir()
	svc := oracle.NewScaffoldService(dir)
	svc.Scaffold(oracle.ScaffoldRequest{Name: "tool-a", Domain: "tools"})          //nolint
	svc.Scaffold(oracle.ScaffoldRequest{Name: "gov-rule", Domain: "governance"})   //nolint

	idx := &fakeOracleIndex{guides: map[string]time.Time{
		"tool-a":   farFuture,
		"gov-rule": farFuture,
	}}
	hsvc := oracle.NewHealthService(dir, idx)
	report, err := hsvc.Check(context.Background())
	if err != nil {
		t.Fatalf("Check() error: %v", err)
	}
	if report.Coverage.ByDomain["tools"] != 1 {
		t.Errorf("expected by_domain[tools]=1, got %d", report.Coverage.ByDomain["tools"])
	}
	if report.Coverage.ByDomain["governance"] != 1 {
		t.Errorf("expected by_domain[governance]=1, got %d", report.Coverage.ByDomain["governance"])
	}
}
